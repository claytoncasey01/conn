package archive

import (
	"errors"
	"math"
	"strings"

	"github.com/claytoncasey01/conn/internal/history"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/snapshot"
)

const (
	nameSnippet = 60
	idShown     = 8

	outcomeEnded    = "ended"
	outcomePROpened = "PR opened"
	outcomeMerged   = "merged"
)

// Outcome is what came of a session: merged, PR opened or ended.
func Outcome(kind string, run *sessions.RunFacts) string {
	if kind != sessions.KindBuild {
		return outcomeEnded
	}

	if run == nil {
		return outcomeEnded
	}

	if run.PRState == outcomeMerged {
		return outcomeMerged
	}

	if run.State == "pr_open" {
		return outcomePROpened
	}

	return outcomeEnded
}

// NameFor is the name of an entry: registry name, transcript title, first prompt or session id.
func NameFor(registryName, title, firstPrompt, sessionID string) string {
	if registryName != "" {
		return registryName
	}

	if title != "" {
		return title
	}

	prompt := js.Trim(js.CollapseSpace(firstPrompt))
	if prompt == "" {
		return js.Cut(sessionID, idShown)
	}

	if js.Len(prompt) > nameSnippet {
		return js.Cut(prompt, nameSnippet-1) + "…"
	}

	return prompt
}

type facts struct {
	sessionID, path, source, kind string
	pr                            *snapshot.PR
	run                           *sessions.RunFacts
	name                          string
	pid, startedAt                float64
	cwd                           string
	final                         bool
	transcriptSize                *float64
	transcriptCwd                 string
	firstAt                       float64
}

// Env is what building an entry reads besides the session.
type Env struct {
	RepoOf    func(folder string) string
	TicketKey func(name string) string
}

func lastActivity(parts snapshot.Parts) float64 {
	last := parts.Lead.LastAt
	for _, agent := range parts.Agents {
		last = math.Max(last, agent.LastAt)
	}

	return last
}

func firstTruthy(values ...float64) float64 {
	for _, value := range values {
		if js.Truthy(value) {
			return value
		}
	}

	return 0
}

func firstText(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

func build(parts snapshot.Parts, fact facts, env Env) history.Entry {
	lead := parts.Lead
	name := NameFor(fact.name, lead.Title, lead.Task, fact.sessionID)
	cwd := firstText(fact.cwd, fact.transcriptCwd)
	// A resumed session's registry start is the resume, so the transcript's first line is used.
	startedAt := firstTruthy(lead.StartedAt, fact.firstAt, fact.startedAt)
	endedAt := math.Max(lastActivity(parts), startedAt)
	repo := folderRepo(cwd, env)

	var repoField *string
	if repo != "" {
		repoField = &repo
	}

	live := snapshot.Live{
		ID: fact.sessionID, PID: fact.pid, SessionID: fact.sessionID, Name: name, Cwd: cwd,
		Repo: repoField, Status: snapshot.StatusIdle, WaitingFor: nil, CanReply: false, Ask: nil,
		Shells: 0, PR: fact.pr, StartedAt: startedAt, UpdatedAt: lead.LastAt, Team: nil,
		Hosted: false, ExitCode: nil,
	}

	detail := snapshot.Build(parts, live, endedAt, snapshot.Opts{
		Trim: false, Kind: fact.kind, Ended: true, EndedAt: &endedAt,
	})
	detail.Archived = &snapshot.Archived{
		EndedAt: endedAt, Source: fact.source, TranscriptAvailable: true, ResumedFrom: nil,
	}

	entry := history.Entry{
		SessionID: fact.sessionID, Name: name, Cwd: cwd, Project: detail.Project,
		Branch: detail.Branch, Kind: fact.kind, Model: detail.Model, StartedAt: startedAt,
		EndedAt: endedAt,
		CostUSD: detail.CostUSD, Agents: float64(detail.AgentsTotal),
		AdvisorCalls: float64(detail.AdvisorCalls), Errors: float64(detail.Errors),
		Outcome: Outcome(fact.kind, fact.run), Repo: repo, PRNumber: nil, TicketKey: nil,
		Source: fact.source, ResumedFrom: nil, TranscriptPath: fact.path, Detail: detail,
		AgentDetails: agentPages(parts, endedAt, name), FirstPrompt: lead.Task,
		FinalMessage: lead.FinalText, SearchText: searchText(parts, name), Final: fact.final,
		TranscriptSize: fact.transcriptSize, Named: fact.name != "",
	}

	if lead.Title != "" {
		entry.Named = true
	}

	if fact.pr != nil {
		number := fact.pr.Number
		entry.PRNumber = &number
	}

	if key := env.TicketKey(name); key != "" {
		entry.TicketKey = &key
	}

	return entry
}

func folderRepo(folder string, env Env) string {
	if folder == "" {
		return ""
	}

	return env.RepoOf(folder)
}

func agentPages(parts snapshot.Parts, endedAt float64, name string) *js.Object {
	pages := js.NewObject()
	ids := make([]string, 0, 1+len(parts.Agents))
	ids = append(ids, "lead")

	for _, agent := range parts.Agents {
		ids = append(ids, agent.ID)
	}

	for _, id := range ids {
		page, found := snapshot.BuildAgent(parts, id, endedAt, snapshot.AgentOpts{
			ToolCallLimit: 0, Ended: true, EndedAt: &endedAt, Name: &name, Status: nil,
		})
		if found {
			pages.Set(id, page)
		}
	}

	return pages
}

func searchText(parts snapshot.Parts, name string) string {
	lead := parts.Lead
	pieces := []string{name, lead.Task, lead.FinalText}

	for _, agent := range parts.Agents {
		description := ""
		if agent.Meta.Description != nil {
			description = *agent.Meta.Description
		}

		pieces = append(pieces, description, agent.Task, agent.Result)
	}

	for _, call := range lead.ToolCalls {
		pieces = append(pieces, call.Summary)
	}

	for _, agent := range parts.Agents {
		for _, call := range agent.ToolCalls {
			pieces = append(pieces, call.Summary)
		}
	}

	kept := pieces[:0]

	for _, piece := range pieces {
		if piece != "" {
			kept = append(kept, piece)
		}
	}

	return strings.Join(kept, "\n")
}

// ReplayOpts are the registry facts and the kind a replayed entry carries.
type ReplayOpts struct {
	Source, Kind, Name string
	PR                 *snapshot.PR
	Run                *sessions.RunFacts
	PID, StartedAt     float64
	Cwd                string
}

// FromReplay is the entry for a transcript replayed to its end.
func FromReplay(replayed Replayed, opts ReplayOpts, env Env) history.Entry {
	size := replayed.Size

	return build(replayed.Parts, facts{
		sessionID: replayed.SessionID, path: replayed.Path, source: opts.Source, kind: opts.Kind,
		pr: opts.PR, run: opts.Run, name: opts.Name, pid: opts.PID, startedAt: opts.StartedAt,
		cwd: opts.Cwd, final: true, transcriptSize: &size,
		transcriptCwd: replayed.Cwd, firstAt: replayed.FirstAt,
	}, env)
}

var errGone = errors.New("the transcript is gone or has no lines")

var (
	errNotFound = errors.New("entry not found")
	errEmpty    = errors.New("the summary came back empty")
)
