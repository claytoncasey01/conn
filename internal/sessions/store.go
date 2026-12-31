package sessions

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/transcript"
)

const (
	sessionIDShown = 8
	maxBMP         = 0xffff

	procsEveryMs    = 3000
	registryEveryMs = 2000
	// Claude Code registers itself a moment after its process starts.
	rescanMs       = 3000
	prTTLMs        = 5 * 60_000
	cacheMs        = 5000
	agentToolCalls = 400

	defaultWaiting    = "input needed"
	waitingPermission = "permission prompt"
	nul               = "\x00"
)

// prHead is a head gh would read as a PR number, not a branch.
var prHead = regexp.MustCompile(`^#?[0-9]+$`)

func noPRBranches() []string { return []string{"main", "master", "development", "staging"} }

func shells() []string { return []string{"zsh", "bash", "sh", "fish", "dash"} }

// PR is a session's pull request.
type PR = snapshot.PR

// Deps are what the store reads the machine with, and what the rest of the server supplies.
type Deps struct {
	Home      string
	DataDir   string
	Kinds     KindRules
	Procs     func() (string, error)
	Env       func(pid float64) ([]string, error)
	PRView    func(ctx context.Context, cwd string, args []string) ([]byte, error)
	RepoOf    func(folder string) string
	Upstream  func(cwd, branch string) string
	Terminals termapp.Apps
	Stat      func(ctx context.Context, pid float64) run.Result
	Kill      func(pid float64) error
	Archive   Archive
	Hooks     Hooks
	Now       func() time.Time
	Host      *pty.Host
	// Nil when no terminal app has an event stream to follow.
	Follow termapp.Follow
}

// Hooks are what other parts of the server put in the snapshot and decide about sessions.
type Hooks struct {
	Runs        func() []Run
	History     func() any
	Reviews     func() any
	MyPrs       func() any
	Setup       func() bool
	OpenWork    func() bool
	RepoVisible func(repo string) bool
	GithubOn    func() bool
	Resumed     func() any
	Where       func() string
}

// Run is the part of an Open work run the session list reads.
type Run interface {
	Key() string
	Worktree() string
	Worktrees() []string
	Facts() *RunFacts
}

// Snapshot is everything the page shows, as one value.
type Snapshot struct {
	At         float64            `json:"at"`
	Sessions   []snapshot.Detail  `json:"sessions"`
	OtherTools []snapshot.ToolRow `json:"otherTools"`
	Runs       []Run              `json:"runs"`
	History    any                `json:"history"`
	Reviews    any                `json:"reviews"`
	Setup      bool               `json:"setup"`
	OpenWork   bool               `json:"openWork"`
	MyPrs      any                `json:"myPrs,omitempty"`
	Resumed    any                `json:"resumed,omitempty"`
	Where      string             `json:"where,omitempty"`
}

// LiveSession is a live session as plain fields, for modules that must not reach into the store.
type LiveSession struct {
	Name      string
	Cwd       string
	Status    string
	Shown     string
	SessionID string
	PID       float64
	HostedID  string
}

type prEntry struct {
	at    float64
	value *PR
}

type prResult struct {
	key   string
	value *PR
}

type cached struct {
	version int64
	at      float64
	bytes   []byte
}

type store struct {
	deps     Deps
	version  int64
	order    []string
	sessions map[string]*Session
	procs    map[float64]Proc
	pr       map[string]prEntry
	prBusy   map[string]bool
	prDone   chan prResult
	stopped  <-chan struct{}
	cache    *cached
	sending  map[string]bool
	closing  map[string]bool
	reading  map[string]bool
	// Only the parsed ask is kept, never the screen.
	asks     map[string]seen
	answered map[string]answeredPrompt
	askDone  chan askRead
	statuses statusReads
	stream   rexStream
	// The terminals running another coding tool, by Rex block.
	tools    map[string]toolTerminal
	leads    *Leads
	lastProc float64
	lastReg  float64
	// Until then every tick reads the process table and the registry.
	rescanUntil float64
	projects    string
	registry    string
	bumpCount   func() int64
	hosts       hostedState
}

func newStore(deps Deps, bumps func() int64, stopped <-chan struct{}) *store {
	claudeDir := filepath.Join(deps.Home, ".claude")

	return &store{
		deps: deps, version: 0, order: nil, sessions: map[string]*Session{},
		procs: map[float64]Proc{}, pr: map[string]prEntry{}, prBusy: map[string]bool{},
		prDone: make(chan prResult, prQueue), stopped: stopped, cache: nil,
		sending: map[string]bool{}, closing: map[string]bool{}, reading: map[string]bool{},
		asks: map[string]seen{}, answered: map[string]answeredPrompt{},
		askDone: make(chan askRead, maxReads), statuses: newStatusReads(), stream: newRexStream(),
		tools: map[string]toolTerminal{}, leads: NewLeads(), lastProc: 0, lastReg: 0,
		rescanUntil: 0,
		projects:    filepath.Join(claudeDir, "projects"),
		registry:    filepath.Join(claudeDir, "sessions"), bumpCount: bumps,
		hosts: newHostedState(),
	}
}

const prQueue = 64

func (s *store) now() float64 { return float64(s.deps.Now().UnixMilli()) }

func (s *store) ops(app termapp.App) termapp.Ops { return s.deps.Terminals.Of(app) }

func (s *store) currentVersion() int64 { return s.version + s.bumpCount() }

func (s *store) tick(ctx context.Context) {
	now := s.now()
	s.refreshProcs(now)

	// The host is read before the registry, so a hosted session is known before a terminal lookup.
	changed := s.refreshHosted()

	if s.refreshRegistry(ctx, now) {
		changed = true
	}

	s.markHosted()

	for _, key := range s.order {
		if s.sessions[key].poll(s.projects, now, s.leads) {
			changed = true
		}
	}

	s.checkpoint(ctx, now)

	if changed {
		s.version++
	}
}

func (s *store) checkpoint(ctx context.Context, now float64) {
	archive := s.deps.Archive
	if archive == nil {
		return
	}

	if len(s.order) == 0 {
		return
	}

	known := s.knownRuns()

	for _, key := range s.order {
		session := s.sessions[key]
		if session.leadPath == "" {
			continue
		}

		if session.team(now, s.leads, false) != nil {
			archive.Claimed(session.reg.SessionID)

			continue
		}

		archive.Checkpoint(s.sourceOf(ctx, session, known, true), now)
	}
}

func (s *store) archiveEnded(ctx context.Context, session *Session) {
	archive := s.deps.Archive
	if archive == nil {
		return
	}

	if session.team(s.now(), s.leads, true) != nil {
		archive.Claimed(session.reg.SessionID)

		return
	}

	known := s.knownRuns()
	archive.Ended(s.sourceOf(ctx, session, known, false))
}

// A dead session never starts a gh lookup.
func (s *store) sourceOf(
	ctx context.Context, session *Session, known knownRuns, alive bool,
) ArchiveSource {
	reg := session.reg
	name := reg.name()

	var run *RunFacts

	for _, candidate := range known.runs {
		if candidate.Key() == name {
			run = candidate.Facts()

			break
		}
	}

	prNow := s.cachedPR(reg.Cwd, session.lead.Branch)
	if alive {
		prNow = s.prFor(ctx, reg.Cwd, session.lead.Branch)
	}

	registryName := ""
	if reg.Name != nil {
		registryName = *reg.Name
	}

	cwd := reg.Cwd
	rules := s.deps.Kinds
	rules.ReviewsRoot = filepath.Join(s.deps.DataDir, "reviews")

	return ArchiveSource{
		SessionID: reg.SessionID, PID: reg.PID, Name: registryName, Cwd: reg.Cwd,
		TranscriptPath: session.leadPath, StartedAt: valueOr(reg.StartedAt, session.firstAt),
		Parts: session.parts(), PR: prNow, Kind: KindOf(name, &cwd, known.keys, rules), Run: run,
	}
}

func (s *store) cachedPR(cwd, branch string) *PR {
	if branch == "" {
		return nil
	}

	if slices.Contains(noPRBranches(), branch) {
		return nil
	}

	return s.pr[cwd+nul+branch].value
}

func (s *store) due(now, last, every float64) bool {
	return now-last >= every || now < s.rescanUntil
}

func (s *store) refreshProcs(now float64) {
	if !s.due(now, s.lastProc, procsEveryMs) {
		return
	}

	s.lastProc = now

	out, err := s.deps.Procs()
	if err != nil {
		return
	}

	s.procs = parseProcs(out)
	s.forgetQuitTools()
}

func (s *store) shellsOf(pid float64) float64 {
	count := 0.0

	for _, proc := range s.procs {
		if proc.PPID != pid {
			continue
		}

		if slices.Contains(shells(), strings.TrimPrefix(proc.Comm, "-")) {
			count++
		}
	}

	return count
}

func (s *store) refreshRegistry(ctx context.Context, now float64) bool {
	if !s.due(now, s.lastReg, registryEveryMs) {
		return false
	}

	s.lastReg = now
	changed := false
	live := map[string]bool{}

	for _, file := range listDir(s.registry) {
		if !strings.HasSuffix(file, ".json") {
			continue
		}

		reg, ok := s.readReg(file)
		if !ok {
			continue
		}

		live[reg.key()] = true

		if s.admit(ctx, reg) {
			changed = true
		}
	}

	for _, key := range slices.Clone(s.order) {
		if live[key] {
			continue
		}

		s.archiveEnded(ctx, s.sessions[key])
		s.order = slices.DeleteFunc(s.order, func(other string) bool { return other == key })
		delete(s.sessions, key)

		changed = true
	}

	return changed
}

func (s *store) readReg(file string) (Reg, bool) {
	data, err := readFile(filepath.Join(s.registry, file))
	if err != nil {
		return Reg{}, false
	}

	reg, valid := parseReg(data)
	if !valid {
		return Reg{}, false
	}

	if reg.Name != nil {
		if strings.HasPrefix(*reg.Name, claude.HelperPrefix) {
			return Reg{}, false
		}
	}

	proc, alive := s.procs[reg.PID]
	if !alive {
		return Reg{}, false
	}

	// The host's own record says this process is the hosted program, whatever it is named.
	if _, hosted := s.hosts.byPID[reg.PID]; hosted {
		return reg, true
	}

	return reg, strings.Contains(strings.ToLower(proc.Comm), "claude")
}

func (s *store) admit(ctx context.Context, reg Reg) bool {
	key := reg.key()

	had, found := s.sessions[key]
	if !found {
		s.order = append(s.order, key)
		s.sessions[key] = newSession(reg)

		return true
	}

	// A /clear moves a process to another session, ending the one it left.
	if had.file.SessionID != reg.SessionID {
		s.archiveEnded(ctx, had)
		s.sessions[key] = newSession(reg)

		return true
	}

	if had.file.changed(reg) {
		had.file = reg
		had.reg = withRex(reg, had.rex)

		return true
	}

	return false
}

func (s *store) liveSessions() []LiveSession {
	out := make([]LiveSession, 0, len(s.order))
	now := s.now()

	for _, key := range s.order {
		session := s.sessions[key]
		reg := session.reg
		name := ""

		if reg.Name != nil {
			name = *reg.Name
		}

		out = append(out, LiveSession{
			Name: name, Cwd: reg.Cwd, Status: reg.status(),
			Shown:     snapshot.ShownStatus(reg.status(), session.parts(), now),
			SessionID: reg.SessionID, PID: reg.PID, HostedID: string(session.hosted),
		})
	}

	return out
}

// A folder since deleted would otherwise take the repo of whatever encloses it.
func (s *store) folderRepo(folder string) string {
	if !isDir(folder) {
		return ""
	}

	return s.deps.RepoOf(folder)
}

// The lookup outlives the request that started it, so it is never on the request path.
func (s *store) prFor(ctx context.Context, cwd, branch string) *PR {
	if branch == "" {
		return nil
	}

	if slices.Contains(noPRBranches(), branch) {
		return nil
	}

	if !s.deps.Hooks.GithubOn() {
		return nil
	}

	key := cwd + nul + branch
	hit, cachedHit := s.pr[key]
	now := s.now()

	if s.lookupDue(key, cwd, hit, cachedHit, now) {
		s.lookup(ctx, key, cwd, branch, now)
	}

	return hit.value
}

// gh is run only for a folder in an allowed repo.
func (s *store) lookupDue(key, cwd string, hit prEntry, cachedHit bool, now float64) bool {
	repo := s.folderRepo(cwd)
	if repo == "" {
		return false
	}

	if !s.deps.Hooks.RepoVisible(repo) {
		return false
	}

	if s.prBusy[key] {
		return false
	}

	if !cachedHit {
		return true
	}

	return now-hit.at > prTTLMs
}

// gh reads a head of digits as a PR number, and `--` stops a branch being read as an option.
func (s *store) lookup(ctx context.Context, key, cwd, branch string, now float64) {
	head := s.deps.Upstream(cwd, branch)
	if head == "" {
		head = branch
	}

	if prHead.MatchString(head) {
		s.pr[key] = prEntry{at: now, value: nil}

		return
	}

	repo := s.folderRepo(cwd)
	s.prBusy[key] = true
	args := []string{"pr", "view", "--repo", repo, "--json", "number,url", "--", head}

	detached := context.WithoutCancel(ctx)

	go func() {
		limited, cancel := context.WithTimeout(detached, prTimeout)
		defer cancel()

		out, err := s.deps.PRView(limited, cwd, args)

		select {
		case s.prDone <- prResult{key: key, value: parsePR(out, err)}:
		case <-s.stopped:
		}
	}()
}

const prTimeout = 10 * time.Second

func parsePR(out []byte, err error) *PR {
	if err != nil {
		return nil
	}

	parsed, parseErr := js.Parse([]byte(js.DecodeUTF8(out, false)))
	if parseErr != nil {
		return nil
	}

	object, _ := parsed.(*js.Object)
	number, _ := object.Get("number")

	if !js.Truthy(number) {
		return nil
	}

	value, _ := number.(float64)
	url, _ := object.Get("url")
	text, _ := url.(string)

	return &PR{Number: value, URL: text}
}

func (s *store) settlePR(result prResult) {
	delete(s.prBusy, result.key)

	was := s.pr[result.key].value
	s.pr[result.key] = prEntry{at: s.now(), value: result.value}

	if prNumber(was) != prNumber(result.value) {
		s.version++
	}
}

func prNumber(pr *PR) float64 {
	if pr == nil {
		return -1
	}

	return pr.Number
}

// knownRuns are the hooks' runs, with their keys for lookup.
type knownRuns struct {
	runs []Run
	keys map[string]bool
}

func (s *store) knownRuns() knownRuns {
	runs := s.deps.Hooks.Runs()
	keys := map[string]bool{}

	for _, run := range runs {
		keys[run.Key()] = true
	}

	return knownRuns{runs: runs, keys: keys}
}

// repoHidden says the allowlist leaves out repo; a folder in no repository is never hidden.
func (s *store) repoHidden(repo string) bool {
	return repo != "" && !s.deps.Hooks.RepoVisible(repo)
}

// A session conn started stays shown while alive, and one in no repo always shows.
func (s *store) hidden(session *Session, known knownRuns) bool {
	repo := s.folderRepo(session.reg.Cwd)
	if !s.repoHidden(repo) {
		return false
	}

	name := session.reg.name()
	worktrees := []string{}

	for _, run := range known.runs {
		if run.Key() == name {
			worktrees = run.Worktrees()

			break
		}
	}

	rules := s.deps.Kinds
	rules.ReviewsRoot = filepath.Join(s.deps.DataDir, "reviews")
	cwd := session.reg.Cwd
	kind := KindOf(name, &cwd, known.keys, rules)

	if kind == KindBuild {
		return !slices.ContainsFunc(worktrees, func(worktree string) bool {
			return StartedByConn(kind, cwd, s.deps.DataDir, worktree)
		})
	}

	return !StartedByConn(kind, cwd, s.deps.DataDir, "")
}

// A hosted session is named by the id its host issued, never by its pid.
func (s *store) shown(pid string) (*Session, bool) {
	session, found := s.sessions[pid]
	if !found {
		return nil, false
	}

	if session.hosted != "" {
		return nil, false
	}

	known := s.knownRuns()

	return session, !s.hidden(session, known)
}

func (s *store) snapshotBytes(ctx context.Context) []byte {
	now := s.now()
	version := s.currentVersion()

	if s.cache != nil {
		if s.cache.version == version {
			if now-s.cache.at < cacheMs {
				return s.cache.bytes
			}
		}
	}

	snap := s.build(ctx, now)
	s.cache = &cached{version: version, at: now, bytes: marshal(snap)}

	return s.cache.bytes
}

func (s *store) build(ctx context.Context, now float64) Snapshot {
	known := s.knownRuns()
	details := []snapshot.Detail{}

	for _, key := range s.order {
		session := s.sessions[key]
		if session.hosted != "" {
			continue
		}

		if s.hidden(session, known) {
			continue
		}

		details = append(details, s.detail(ctx, session, now, known.keys, rowFacts{
			id: key, canReply: s.terminalOf(session) != nil,
			ask: s.askOf(key, session), hosted: false, exitCode: nil,
		}))
	}

	for _, info := range s.hosts.live {
		details = append(details, s.hostedDetail(ctx, info, now, known.keys))
	}

	js.Sort(details, func(left, right snapshot.Detail) float64 {
		return float64(right.UpdatedAt) - float64(left.UpdatedAt)
	})

	hooks := s.deps.Hooks
	snap := Snapshot{
		At: now, Sessions: details, OtherTools: s.toolRows(), Runs: known.runs,
		History: hooks.History(), Reviews: hooks.Reviews(), Setup: hooks.Setup(),
		OpenWork: hooks.OpenWork(), MyPrs: nil, Resumed: nil, Where: "",
	}

	if hooks.MyPrs != nil {
		snap.MyPrs = hooks.MyPrs()
	}

	if hooks.Resumed != nil {
		snap.Resumed = hooks.Resumed()
	}

	if hooks.Where != nil {
		snap.Where = hooks.Where()
	}

	return snap
}

type rowFacts struct {
	id       string
	canReply bool
	ask      *ask.Ask
	hosted   bool
	exitCode *int
}

func (s *store) detail(
	ctx context.Context, session *Session, now float64, runKeys map[string]bool, row rowFacts,
) snapshot.Detail {
	reg := session.reg
	name := reg.name()
	status := reg.status()

	var repo *string
	if found := s.folderRepo(reg.Cwd); found != "" {
		repo = &found
	}

	var waitingFor *string

	if status == regWaiting {
		value := defaultWaiting
		if reg.WaitingFor != nil {
			value = *reg.WaitingFor
		}

		waitingFor = &value
	}

	live := snapshot.Live{
		ID: row.id, PID: reg.PID, SessionID: reg.SessionID, Name: name, Cwd: reg.Cwd,
		Repo: repo, Status: status, WaitingFor: waitingFor, CanReply: row.canReply, Ask: row.ask,
		Shells: s.shellsOf(reg.PID), PR: s.prFor(ctx, reg.Cwd, session.lead.Branch),
		StartedAt: valueOr(reg.StartedAt, session.firstAt), UpdatedAt: valueOr(reg.UpdatedAt, 0),
		Team: s.teamOf(session, now), Hosted: row.hosted, ExitCode: row.exitCode,
	}

	cwd := reg.Cwd
	rules := s.deps.Kinds
	rules.ReviewsRoot = filepath.Join(s.deps.DataDir, "reviews")

	built := snapshot.Build(session.parts(), live, now, snapshot.Opts{
		Trim: true, Kind: KindOf(name, &cwd, runKeys, rules),
		Ended: false, EndedAt: nil,
	})

	if session.rex != nil && session.rex.message != "" {
		built.Activity = js.Clip(session.rex.message, transcript.ActivityUnits)
	}

	built.Servers = s.serversOf(session)

	return built
}

func (s *store) teamOf(session *Session, now float64) *snapshot.Team {
	team := session.team(now, s.leads, false)
	if team == nil {
		return nil
	}

	linked := *team

	for _, key := range s.order {
		if s.sessions[key].reg.SessionID == team.LeadSessionID {
			id := s.rowID(key)
			linked.LeadID = &id

			break
		}
	}

	return &linked
}

func valueOr(value *float64, fallback float64) float64 {
	if value == nil {
		return fallback
	}

	return *value
}

func (s *store) agentPage(session *Session, agentID string) ([]byte, bool) {
	name := session.reg.name()
	status := session.reg.status()

	page, found := snapshot.BuildAgent(session.parts(), agentID, s.now(), snapshot.AgentOpts{
		ToolCallLimit: agentToolCalls, Ended: false, EndedAt: nil, Name: &name, Status: &status,
	})
	if !found {
		return nil, false
	}

	return marshal(page), true
}

// marshal writes a value as JSON.stringify would.
func marshal(value any) []byte { return js.Marshal(value) }
