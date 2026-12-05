package app

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/modules"
	"github.com/claytoncasey01/conn/internal/openwork"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

type workParts struct {
	cfg       config.Config
	store     *settings.Store
	reader    *origin.Reader
	runner    claude.Runner
	statuses  *modules.Statuses
	logger    *log.Logger
	myPrRepos func() []string
	open      launch.Opener
	host      *pty.Host
}

const maxCloneFolders = 500

func newWork(ctx context.Context, parts workParts, live *sessions.Loop) *openwork.Work {
	cfg, store, runner := parts.cfg, parts.store, parts.runner

	return openwork.New(ctx, openwork.Deps{
		DataDir: cfg.DataDir, Dry: cfg.Dry.Work, Settings: store.Get,
		CloneFor: func(repo string, current settings.Settings) (string, bool) {
			clone, found := parts.reader.CloneFor(repo, current, cfg.Home)

			return clone.Path, found
		},
		SeenRepos: seenWorkRepos(parts, func() []string { return seenRepos(live, parts.reader) }),
		OriginOf:  parts.reader.Of, Sh: shIn, ShInput: shWithInput, Helper: runner.Run,
		FetchSprint: func(ctx context.Context, hooks openwork.Hooks) (jira.Sprint, error) {
			return jira.FetchSprint(ctx, jira.SprintDeps{
				Settings: store.Get(), DataDir: cfg.DataDir, Run: runner.Run, Save: nil,
				OnProgress: hooks.OnProgress, OnAuth: hooks.OnAuth,
			})
		},
		Transition: func(ctx context.Context, key string, move jira.Move) (jira.Moved, error) {
			return jira.Transition(ctx, jira.MoveDeps{
				Settings: store.Get(), DataDir: cfg.DataDir, Run: runner.Run,
			}, key, move)
		},
		Open: parts.open, Claude: cfg.ClaudeBin, HostedRunning: hostedRunning(parts.host),
		Record:      parts.statuses.Record,
		FindSession: findSession(live),
		Reply: func(ctx context.Context, sessionID, text string) openwork.Reply {
			reply := live.Reply(ctx, sessionID, text)

			return openwork.Reply{Code: reply.Code, Body: reply.Body}
		},
		Bump: live.Bump, Now: nowMs, Sleep: sleepFor, Logger: parts.logger,
	})
}

func hostedRunning(host *pty.Host) func(hostedID string) bool {
	return func(hostedID string) bool {
		for _, info := range host.Live() {
			if string(info.ID) != hostedID {
				continue
			}

			return info.ExitCode == nil
		}

		return false
	}
}

func findSession(live *sessions.Loop) func(name, cwd string) *openwork.Found {
	return func(name, cwd string) *openwork.Found { return foundIn(live.Live(), name, cwd) }
}

func foundIn(live []sessions.LiveSession, name, cwd string) *openwork.Found {
	for _, session := range live {
		if !sessionIs(session, name, cwd) {
			continue
		}

		rowID := js.Number(session.PID)
		if session.HostedID != "" {
			rowID = session.HostedID
		}

		return &openwork.Found{
			ID: rowID, PID: session.PID, Status: session.Shown, SessionID: session.SessionID,
		}
	}

	return nil
}

func sessionIs(session sessions.LiveSession, name, cwd string) bool {
	if session.Cwd == cwd {
		return true
	}

	if name == "" {
		return false
	}

	return session.Name == name
}

func sleepFor(ctx context.Context, wait time.Duration) {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func seenWorkRepos(parts workParts, sessionRepos func() []string) func() []string {
	return func() []string {
		parents := []string{}
		if root := parts.store.Get().Repos.CloneRoot; root != nil {
			parents = append(parents, *root)
		}

		parents = append(parents, filepath.Join(parts.cfg.Home, "projects"))

		found := parts.reader.ClonesIn(parents, maxCloneFolders)
		found = append(found, sessionRepos()...)

		if parts.myPrRepos != nil {
			found = append(found, parts.myPrRepos()...)
		}

		return found
	}
}
