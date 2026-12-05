package openwork

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/argv"

	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/prstatus"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	stateStarting    = "starting"
	stateResearching = "researching"
	stateAsking      = "asking"
	stateBuilding    = "building"
	statePROpen      = "pr_open"
	stateFailed      = "failed"
	stateInterrupted = "interrupted"
	stateCancelled   = "cancelled"
)

const (
	stageResearch = "research"
	stageAsk      = "ask"
	stageBuild    = "build"
	stagePR       = "pr"
)

const (
	agentQueued  = "queued"
	agentRunning = "running"
	agentDone    = "done"
	agentError   = "error"
)

const (
	logStatus = "status"
	logBranch = "branch"
	logAgent  = "agent"
	logSource = "source"
	logAsk    = "ask"
	logBuild  = "build"
	logPR     = "pr"
	logError  = "error"
)

const (
	maxLogLines = 200
	agentsCount = 4
	// fileMode and folderMode leave the umask its share, as hand-made files have.
	fileMode   = 0o666
	folderMode = 0o777
)

// Agent is one of a run's four research agents.
type Agent struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Model     string   `json:"model"`
	State     string   `json:"state"`
	Finding   string   `json:"finding"`
	StartedAt *float64 `json:"startedAt"`
	EndedAt   *float64 `json:"endedAt"`
}

// Answered is a question the sources answered.
type Answered struct {
	Q     string `json:"q"`
	A     string `json:"a"`
	Src   string `json:"src"`
	Where string `json:"where"`
	Conf  string `json:"conf"`
}

// Choice is one answer offered for a question.
type Choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Question is a question the sources could not answer.
type Question struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Why     string   `json:"why"`
	Choices []Choice `json:"choices"`
	Answer  *string  `json:"answer"`

	answerFirst bool
}

type questionAnswerFirst struct {
	ID      string   `json:"id"`
	Text    string   `json:"text"`
	Why     string   `json:"why"`
	Answer  *string  `json:"answer"`
	Choices []Choice `json:"choices"`
}

// MarshalJSON writes the question with its keys in the order its object was made.
func (q *Question) MarshalJSON() ([]byte, error) {
	if q.answerFirst {
		return js.Marshal(questionAnswerFirst{
			ID: q.ID, Text: q.Text, Why: q.Why, Answer: q.Answer, Choices: q.Choices,
		}), nil
	}

	type plain Question

	return js.Marshal((*plain)(q)), nil
}

// LogLine is one line of a run's log.
type LogLine struct {
	At   float64 `json:"at"`
	Kind string  `json:"kind"`
	Text string  `json:"text"`
}

// Session is the build session, once it exists: read from the session list.
type Session struct {
	Name      string   `json:"name"`
	SessionID *string  `json:"sessionId"`
	PID       *float64 `json:"pid"`
	Status    *string  `json:"status"`
}

// PR is a run's pull request and what GitHub last said of it.
type PR struct {
	URL    string           `json:"url"`
	Number float64          `json:"number"`
	Status *prstatus.Status `json:"status,omitempty"`
}

// Leg is one repository a run builds in.
type Leg struct {
	Repo            string   `json:"repo"`
	Clone           string   `json:"clone"`
	Base            string   `json:"base"`
	PRBase          string   `json:"prBase"`
	Branch          string   `json:"branch"`
	Worktree        string   `json:"worktree"`
	WorktreeReady   bool     `json:"worktreeReady"`
	Session         *Session `json:"session"`
	ClaudeSessionID *string  `json:"claudeSessionId"`
	ManualCommand   *string  `json:"manualCommand"`
	SessionLaunched bool     `json:"sessionLaunched,omitempty"`
	Ahead           float64  `json:"ahead"`
	Dirty           float64  `json:"dirty"`
	PR              *PR      `json:"pr"`
	Cleaned         *bool    `json:"cleaned"`
}

// LegRun is a leg as the page sees it: the leg without what only the server needs.
type LegRun struct {
	Repo            string   `json:"repo"`
	Base            string   `json:"base"`
	PRBase          string   `json:"prBase"`
	Branch          string   `json:"branch"`
	Worktree        string   `json:"worktree"`
	Session         *Session `json:"session"`
	ClaudeSessionID *string  `json:"claudeSessionId"`
	ManualCommand   *string  `json:"manualCommand"`
	Ahead           float64  `json:"ahead"`
	Dirty           float64  `json:"dirty"`
	PR              *PR      `json:"pr"`
	Cleaned         *bool    `json:"cleaned"`
}

func (l *Leg) view() *LegRun {
	return &LegRun{
		Repo: l.Repo, Base: l.Base, PRBase: l.PRBase, Branch: l.Branch, Worktree: l.Worktree,
		Session: l.Session, ClaudeSessionID: l.ClaudeSessionID,
		ManualCommand: pastableOnly(l.ManualCommand),
		Ahead:         l.Ahead, Dirty: l.Dirty, PR: l.PR, Cleaned: l.Cleaned,
	}
}

func pastableOnly(line *string) *string {
	if line == nil {
		return nil
	}

	if !argv.PastableLine(*line) {
		return nil
	}

	return line
}

func (l *Leg) cleaned() bool {
	if l.Cleaned == nil {
		return false
	}

	return *l.Cleaned
}

const (
	maxLegs      = 6
	layoutShared = settings.LayoutShared
	layoutSplit  = settings.LayoutSplit
)

// Record is a run as it is kept on disk.
type Record struct {
	Key            string      `json:"key"`
	Title          string      `json:"title"`
	Model          string      `json:"model"`
	State          string      `json:"state"`
	Stage          string      `json:"stage"`
	StartedAt      float64     `json:"startedAt"`
	UpdatedAt      float64     `json:"updatedAt"`
	JiraStatus     string      `json:"jiraStatus"`
	Agents         []*Agent    `json:"agents"`
	Answered       []Answered  `json:"answered"`
	Questions      []*Question `json:"questions"`
	Log            []LogLine   `json:"log"`
	Error          *string     `json:"error"`
	Brief          string      `json:"brief"`
	Desc           string      `json:"desc"`
	TicketStatus   string      `json:"ticketStatus"`
	TicketCategory *string     `json:"ticketCategory,omitempty"`
	Repos          []*Leg      `json:"repos"`
	Layout         string      `json:"layout"`
	ReviewMoved    bool        `json:"reviewMoved,omitempty"`
	Advisor        string      `json:"advisor,omitempty"`

	read *js.Object
}

// Run is a run as the page sees it: the record without what only the server needs.
type Run struct {
	Key        string      `json:"key"`
	Title      string      `json:"title"`
	Model      string      `json:"model"`
	State      string      `json:"state"`
	Stage      string      `json:"stage"`
	StartedAt  float64     `json:"startedAt"`
	UpdatedAt  float64     `json:"updatedAt"`
	JiraStatus string      `json:"jiraStatus"`
	Agents     []*Agent    `json:"agents"`
	Answered   []Answered  `json:"answered"`
	Questions  []*Question `json:"questions"`
	Log        []LogLine   `json:"log"`
	Error      *string     `json:"error"`
	Repos      []*LegRun   `json:"repos"`
	Layout     string      `json:"layout"`
}

func (r *Record) view() Run {
	repos := make([]*LegRun, 0, len(r.Repos))
	for _, leg := range r.Repos {
		repos = append(repos, leg.view())
	}

	return Run{
		Key: r.Key, Title: r.Title, Model: r.Model, State: r.State, Stage: r.Stage,
		StartedAt: r.StartedAt, UpdatedAt: r.UpdatedAt, JiraStatus: r.JiraStatus,
		Agents: r.Agents, Answered: r.Answered, Questions: r.Questions, Log: r.Log,
		Error: r.Error, Repos: repos, Layout: r.Layout,
	}
}

func (r *Record) lead() *Leg {
	if len(r.Repos) == 0 {
		panic("openwork: the run " + r.Key + " has no repository")
	}

	return r.Repos[0]
}

func (r *Record) legFor(repo string) (*Leg, bool) {
	if repo == "" {
		return nil, false
	}

	for _, leg := range r.Repos {
		if js.Lower(leg.Repo) == js.Lower(repo) {
			return leg, true
		}
	}

	return nil, false
}

func newAgents() []*Agent {
	agents := make([]*Agent, 0, agentsCount)

	for _, agent := range []struct{ id, name string }{
		{"jira", "Jira reader"},
		{"confluence", "Confluence reader"},
		{"slack", "Slack reader"},
		{"code", "Code mapper"},
	} {
		agents = append(agents, &Agent{
			ID: agent.id, Name: agent.name, Model: "", State: agentQueued, Finding: "",
			StartedAt: nil, EndedAt: nil,
		})
	}

	return agents
}

func readRecord(data []byte) (*Record, bool) {
	parsed, err := js.Parse(data)
	if err != nil {
		return nil, false
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return nil, false
	}

	key, _ := object.Get("key")

	text, isText := key.(string)
	if !isText {
		return nil, false
	}

	if !jira.AnyKey(text) {
		return nil, false
	}

	record, ok := decodeRecord(data, object)
	if !ok {
		return nil, false
	}

	record.read = object

	return settleRead(record), true
}

func decodeRecord(data []byte, object *js.Object) (*Record, bool) {
	record := &Record{}

	err := json.Unmarshal(data, record)
	if err != nil {
		return nil, false
	}

	if _, present := object.Get("repos"); !present {
		leg, ok := legacyLeg(data)
		if !ok {
			return nil, false
		}

		record.Repos = []*Leg{leg}
		record.Layout = layoutShared
	}

	if _, present := object.Get("layout"); !present {
		record.Layout = layoutShared
	}

	if !advisor.IsChoice(record.Advisor) {
		record.Advisor = ""

		object.Delete("advisor")
	}

	return record, usable(record)
}

func usable(record *Record) bool {
	switch record.Layout {
	case layoutShared, layoutSplit:
	default:
		return false
	}

	if slices.Contains(record.Agents, nil) {
		return false
	}

	if slices.Contains(record.Questions, nil) {
		return false
	}

	if len(record.Repos) == 0 {
		return false
	}

	if len(record.Repos) > maxLegs {
		return false
	}

	if slices.Contains(record.Repos, nil) {
		return false
	}

	return distinctLegs(record.Repos)
}

func distinctLegs(legs []*Leg) bool {
	repos := map[string]bool{}
	worktrees := map[string]bool{}

	for _, leg := range legs {
		repo := js.Lower(leg.Repo)
		if repos[repo] {
			return false
		}

		if worktrees[leg.Worktree] {
			return false
		}

		repos[repo], worktrees[leg.Worktree] = true, true

		if len(legs) == 1 {
			continue
		}

		if !filepath.IsAbs(leg.Worktree) {
			return false
		}

		if filepath.Clean(leg.Worktree) != leg.Worktree {
			return false
		}
	}

	return true
}

type legacyRecord struct {
	Base            string         `json:"base"`
	PRBase          string         `json:"prBase"`
	Branch          string         `json:"branch"`
	Worktree        string         `json:"worktree"`
	WorktreeReady   bool           `json:"worktreeReady"`
	Session         *legacySession `json:"session"`
	ClaudeSessionID *string        `json:"claudeSessionId"`
	ManualCommand   *string        `json:"manualCommand"`
	PR              *PR            `json:"pr"`
	Cleaned         *bool          `json:"cleaned"`
	Repo            *string        `json:"repo"`
	Clone           *string        `json:"clone"`
}

type legacySession struct {
	Session

	CommitsAhead float64 `json:"commitsAhead"`
	Dirty        float64 `json:"dirty"`
}

func legacyLeg(data []byte) (*Leg, bool) {
	legacy := legacyRecord{}

	err := json.Unmarshal(data, &legacy)
	if err != nil {
		return nil, false
	}

	leg := &Leg{
		Repo: textOf(legacy.Repo), Clone: textOf(legacy.Clone), Base: legacy.Base,
		PRBase: legacy.PRBase, Branch: legacy.Branch, Worktree: legacy.Worktree,
		WorktreeReady: legacy.WorktreeReady, Session: nil,
		ClaudeSessionID: legacy.ClaudeSessionID, ManualCommand: legacy.ManualCommand,
		Ahead: 0, Dirty: 0, PR: legacy.PR, Cleaned: legacy.Cleaned,
	}

	if legacy.Session != nil {
		session := legacy.Session.Session
		leg.Session = &session
		leg.Ahead, leg.Dirty = legacy.Session.CommitsAhead, legacy.Session.Dirty
	}

	return leg, true
}

func textOf(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func settleRead(record *Record) *Record {
	for _, leg := range record.Repos {
		branch, ok := settings.ParseBranch(leg.PRBase)
		if ok {
			leg.Base = branch
		}
	}

	switch record.State {
	case stateStarting, stateResearching:
		record.State = stateInterrupted
		why := "The dashboard restarted while this stage was running. Retry starts it again."
		record.Error = &why

		for _, agent := range record.Agents {
			stopAgent(agent)
		}
	}

	return record
}

func stopAgent(agent *Agent) {
	switch agent.State {
	case agentRunning, agentQueued:
		agent.State = agentError
	}
}

func writeRecord(runsDir string, record *Record) {
	path := filepath.Join(runsDir, record.Key+".json")
	_ = os.WriteFile(path, record.ordered(record, legacyKey), fileMode)
}

func (r *Record) viewJSON() []byte { return r.ordered(r.view(), hiddenKey) }

func hiddenKey(key string) bool {
	if internalKey(key) {
		return true
	}

	return legacyKey(key)
}

func internalKey(key string) bool {
	switch key {
	case "brief", "desc", "ticketStatus", "ticketCategory", "reviewMoved":
		return true
	}

	return false
}

func legacyKey(key string) bool {
	switch key {
	case "base", "prBase", "branch", "worktree", "worktreeReady", "session", "claudeSessionId",
		"manualCommand", "pr", "cleaned", "repo", "clone":
		return true
	}

	return false
}

func (r *Record) ordered(value any, skip func(key string) bool) []byte {
	data := js.Marshal(value)
	if r.read == nil {
		return data
	}

	parsed, err := js.Parse(data)
	if err != nil {
		return data
	}

	full, _ := parsed.(*js.Object)
	out := js.NewObject()

	for _, key := range r.read.Keys() {
		if skip(key) {
			continue
		}

		was, _ := r.read.Get(key)

		if current, present := full.Get(key); present {
			out.Set(key, orderLike(current, was, maxOrderDepth))

			continue
		}

		out.Set(key, was)
	}

	for _, key := range full.Keys() {
		if _, present := out.Get(key); !present {
			current, _ := full.Get(key)
			out.Set(key, current)
		}
	}

	return []byte(js.Stringify(out))
}

const maxOrderDepth = 8

func orderLike(current, was any, depth int) any {
	if depth == 0 {
		return current
	}

	switch value := current.(type) {
	case *js.Object:
		before, isObject := was.(*js.Object)
		if isObject {
			return orderObject(value, before, depth)
		}
	case []any:
		before, isList := was.([]any)
		if isList {
			return orderList(value, before, depth)
		}
	}

	return current
}

func orderObject(current, before *js.Object, depth int) *js.Object {
	out := js.NewObject()

	for _, key := range before.Keys() {
		if entry, present := current.Get(key); present {
			old, _ := before.Get(key)
			out.Set(key, orderLike(entry, old, depth-1))
		}
	}

	for _, key := range current.Keys() {
		if _, present := out.Get(key); !present {
			entry, _ := current.Get(key)
			out.Set(key, entry)
		}
	}

	return out
}

func orderList(current, before []any, depth int) []any {
	out := make([]any, len(current))

	for index, entry := range current {
		out[index] = entry
		if index < len(before) {
			out[index] = orderLike(entry, before[index], depth-1)
		}
	}

	return out
}

func loadRecords(runsDir string) []*Record {
	folder, err := os.Open(runsDir)
	if err != nil {
		return nil
	}

	names, _ := folder.Readdirnames(-1)
	_ = folder.Close()

	slices.Sort(names)

	records := []*Record{}

	for _, name := range names {
		if !strings.HasSuffix(name, ".json") {
			continue
		}

		data, readErr := os.ReadFile(filepath.Join(runsDir, name))
		if readErr != nil {
			continue
		}

		record, ok := readRecord(data)
		if ok {
			records = append(records, record)
		}
	}

	return records
}
