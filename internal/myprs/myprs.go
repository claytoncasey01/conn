package myprs

import (
	"context"
	"log"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/sessions"
)

const (
	refreshGiveUpMs = 150_000
	seenSaveMs      = 86_400_000
	restartMs       = 30_000
	appearMs        = 5 * 60_000
	threadGapMs     = 5000
	gitClean        = 30 * time.Second
	tickEvery       = 600 * time.Millisecond
	patternsPerPoll = 2
	sessionIdle     = "idle"
	budgetName      = "myPrs"
	maxMessageUnits = 300
	maxWarningUnits = 400
)

const (
	offSetup  = "setup"
	offGitHub = "github"
)

const (
	moduleGitHub = "github"
	moduleSlack  = "slack"
)

// Scope is what the settings say, answered fresh on every call.
type Scope struct {
	Setup        bool
	Allow        []string
	GitHub       bool
	Slack        bool
	DraftChannel *string
	Advisor      string
	// CloseFinished is whether a finished round's session is closed.
	CloseFinished bool
}

func offOf(scope Scope) string {
	if scope.Setup {
		return offSetup
	}

	if len(scope.Allow) == 0 {
		return offSetup
	}

	if scope.GitHub {
		return ""
	}

	return offGitHub
}

func offWhy(off string) string {
	if off == offSetup {
		return "No repositories allowed. Add one in Settings."
	}

	return "GitHub is off. Turn it on in Settings."
}

func fingerprint(scope Scope) string {
	allow := []string{}

	for _, pattern := range scope.Allow {
		lower := strings.ToLower(pattern)
		if !slices.Contains(allow, lower) {
			allow = append(allow, lower)
		}
	}

	slices.SortFunc(allow, js.CompareUTF16)

	var draft *string
	if scope.Slack {
		draft = scope.DraftChannel
	}

	return string(js.Marshal([]any{offOf(scope), allow, scope.Slack, draft}))
}

// PollEvery is the poll interval for n searched patterns.
func PollEvery(patterns int, pollMs float64) float64 {
	return pollMs * math.Max(1, math.Ceil(float64(patterns)/patternsPerPoll))
}

func repoOfKey(key string) string { return key[:max(0, strings.LastIndex(key, "#"))] }

func noClone(repo string) string {
	return "No local clone of " + repo + ": set a folder in Settings"
}

// GitHub is what the poll and a thread click read from GitHub (Gh, or a fake).
type GitHub interface {
	Login(ctx context.Context) (string, error)
	PRs(ctx context.Context, me string, patterns []string) (Search, error)
	ThreadInfo(ctx context.Context, threadID string) (*ThreadInfo, error)
}

// GitHubWrites are the only GitHub writes My PRs makes (Writes, or a fake).
type GitHubWrites interface {
	TriggerReview(ctx context.Context, repo string, number float64) error
	ReplyToThread(ctx context.Context, threadID, body string) error
	ResolveThread(ctx context.Context, threadID string) error
}

// Config is My PRs' fixed tuning.
type Config struct {
	PollMs          float64
	Me              string
	Dry             bool
	FindingBots     []string
	GreptileBot     string
	GreptileTrigger string
	ProtectedHeads  []string
	CloseAfterMs    float64
	CloseCapMs      float64
	Self            Self
}

// Deps are what My PRs reads and calls.
type Deps struct {
	Gh          GitHub
	Scope       func() Scope
	File        string
	HasClients  func() bool
	Now         func() float64
	Bump        func()
	CloneFor    func(repo string) string
	Sessions    func() []sessions.LiveSession
	Settled     func() (float64, bool)
	Recorded    func(worktree string) bool
	RepoMatches func(ctx context.Context, repo, path string) (bool, error)
	Launch      func(ctx context.Context, opts LaunchOpts) LaunchResult
	Git         func(ctx context.Context, args []string, dir string, timeout time.Duration) (string,
		error)
	// InputState and CloseWorkspace read and close a session, as the reviews' do.
	InputState     func(ctx context.Context, pid string) string
	CloseWorkspace func(ctx context.Context, pid string) (int, string)

	DataDir   string
	Exists    func(path string) bool
	Writes    GitHubWrites
	RepliesAt func(worktree string) *float64
	ReadFile  func(path string) (string, bool)
	Draft     func(ctx context.Context, channel, body string) DraftResult
	Record    func(name string, ok bool, detail string)
	Budget    *ghbudget.Budget
	Logger    *log.Logger
	Config    Config
}

type askFailure struct {
	sha, text string
}

// MyPrs is the My PRs tab's state. Safe for use from several goroutines.
type MyPrs struct {
	state

	deps Deps
	ctx  context.Context
	mu   sync.Mutex
	work sync.WaitGroup
}

type state struct {
	file           *File
	me             *string
	prs            *js.Map[*PR]
	staleKeys      map[string]bool
	savedSeen      map[string]float64
	capped         bool
	err            *string
	failedPatterns []SearchFailure
	rate           *ghbudget.RateInfo
	pausedUntil    *float64
	fp             string
	loaded         bool
	polling        bool
	forcePoll      bool
	lastPollStart  *float64
	refreshSeq     int
	refreshDone    int
	runSeq         int
	refreshAt      float64
	starting       map[string]bool
	seen           map[*Launch]bool
	swept          map[*Launch]bool
	sweepQueue     *js.Map[*Entry]
	sweeping       bool
	sweepFailed    map[string]string
	idleSince      map[*Launch]float64
	lastWorked     map[*Launch]float64
	lastAsk        map[string]float64
	askError       map[string]askFailure
	drafting       map[string]bool
	ignored        map[string]int
	threadBusy     map[string]bool
	threadAt       map[string]float64
	closing        bool
	nextLook       map[*Launch]float64
}

// New is My PRs over deps; nothing runs until Run (or Tick) is called.
func New(ctx context.Context, deps Deps) *MyPrs {
	if deps.Budget == nil {
		deps.Budget = ghbudget.New()
	}

	tab := &MyPrs{deps: deps, ctx: ctx, mu: sync.Mutex{}, work: sync.WaitGroup{}}
	tab.state = state{
		file: nil, me: nil, prs: js.NewMap[*PR](), staleKeys: map[string]bool{},
		savedSeen: map[string]float64{}, capped: false, err: nil,
		failedPatterns: []SearchFailure{}, rate: nil, pausedUntil: nil,
		fp: fingerprint(deps.Scope()), loaded: false, polling: false, forcePoll: false,
		lastPollStart: nil, refreshSeq: 0, refreshDone: 0, runSeq: 0, refreshAt: 0,
		starting: map[string]bool{}, seen: map[*Launch]bool{}, swept: map[*Launch]bool{},
		sweepQueue: js.NewMap[*Entry](), sweeping: false, sweepFailed: map[string]string{},
		idleSince: map[*Launch]float64{}, lastWorked: map[*Launch]float64{},
		lastAsk: map[string]float64{}, askError: map[string]askFailure{},
		drafting: map[string]bool{}, ignored: map[string]int{}, threadBusy: map[string]bool{},
		threadAt: map[string]float64{}, closing: false, nextLook: map[*Launch]float64{},
	}

	return tab
}

// Run ticks every 600 ms until ctx ends, then waits for the work in flight.
func (m *MyPrs) Run(ctx context.Context) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			m.work.Wait()

			return
		case <-ticker.C:
			m.safeTick()
		}
	}
}

// Settle waits for the work in flight (a poll, a sweep, a draft).
func (m *MyPrs) Settle() { m.work.Wait() }

func seenOf(file *File) map[string]float64 {
	out := map[string]float64{}

	for _, key := range file.PRs.Keys() {
		entry, _ := file.PRs.Get(key)
		out[key] = entry.SeenAt
	}

	return out
}

func message(err error) string { return Clean(err.Error(), maxMessageUnits) }

// Refresh polls on the next tick and answers this press's number.
func (m *MyPrs) Refresh() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.refreshSeq++
	seq := m.refreshSeq

	if m.dry() {
		m.refreshDone = seq

		return seq
	}

	if offOf(m.scope()) != "" {
		m.refreshDone = seq
		m.bump()

		return seq
	}

	m.refreshAt = m.now()
	m.forcePoll = true
	m.bump()

	return seq
}

// Tick starts at most one poll, only while a dashboard is open, and never waits.
func (m *MyPrs) Tick() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.dry() {
		return
	}

	live := m.deps.Sessions()
	m.markSeen(live)
	m.startCloses(live, m.now())

	if offOf(m.scope()) != "" {
		m.idle()

		return
	}

	current := m.scope()
	now := m.now()

	m.updatePause(now)

	if m.refreshSeq > m.refreshDone {
		if now-m.refreshAt >= refreshGiveUpMs {
			m.refreshDone = m.refreshSeq
			m.bump()
		}
	}

	if !m.deps.HasClients() {
		m.noDashboard()

		return
	}

	if m.pausedUntil != nil {
		m.letPressGo()

		return
	}

	if m.pollDue(current, now) {
		m.forcePoll = false
		m.runSeq = m.refreshSeq
		started := now
		m.lastPollStart = &started
		m.polling = true

		m.spawn(m.poll)
	}
}

// SettingsChanged takes a settings save and polls on the next tick.
func (m *MyPrs) SettingsChanged() {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.recovered("myprs settings change failed")

	current := m.scope()
	mark := fingerprint(current)

	if mark == m.fp {
		return
	}

	m.fp = mark

	if offOf(current) != "" {
		m.idle()

		return
	}

	kept := js.NewMap[*PR]()

	for _, key := range m.prs.Keys() {
		pull, _ := m.prs.Get(key)
		if repos.Allowed(pull.Repo, current.Allow) {
			kept.Set(key, pull)
		}
	}

	m.prs = kept
	m.forcePoll = true
	m.bump()
}

func (m *MyPrs) safeTick() {
	defer m.recovered("myprs tick failed")

	m.Tick()
}

func (m *MyPrs) recovered(what string) {
	failure := recover()
	if failure != nil {
		m.logf("%s %v", what, failure)
	}
}

func (m *MyPrs) spawn(task func()) {
	m.work.Go(func() {
		defer m.recovered("myprs: background work failed")

		m.mu.Lock()
		defer m.mu.Unlock()

		task()
	})
}

// outside runs call without the mutex, which the caller holds again when it returns.
func (m *MyPrs) outside(call func()) {
	m.mu.Unlock()
	defer m.mu.Lock()

	call()
}

func (m *MyPrs) scope() Scope { return m.deps.Scope() }

func (m *MyPrs) now() float64 { return m.deps.Now() }

func (m *MyPrs) dry() bool { return m.deps.Config.Dry }

func (m *MyPrs) pollMs() float64 { return m.deps.Config.PollMs }

func (m *MyPrs) logf(format string, args ...any) {
	if m.deps.Logger != nil {
		m.deps.Logger.Printf(format, args...)
	}
}

func (m *MyPrs) record(name string, ok bool, detail string) {
	if m.deps.Record != nil {
		m.deps.Record(name, ok, detail)
	}
}

func (m *MyPrs) bump() {
	defer m.recovered("myprs bump failed")

	if m.deps.Bump != nil {
		m.deps.Bump()
	}
}

func (m *MyPrs) save() {
	if m.file == nil {
		return
	}

	err := SaveFile(m.deps.File, m.file, nil)
	if err != nil {
		m.logf("myprs: could not save %s", message(err))

		return
	}

	m.savedSeen = seenOf(m.file)
}

func (m *MyPrs) settle() {
	if m.polling {
		return
	}

	if m.forcePoll {
		return
	}

	m.refreshDone = max(m.refreshDone, m.runSeq)
}

func (m *MyPrs) updatePause(now float64) {
	if m.pausedUntil != nil {
		if now >= *m.pausedUntil {
			m.pausedUntil = nil
			m.forcePoll = true
			m.bump()
		}
	}

	shared := m.deps.Budget.PausedUntil(now)
	if shared == nil {
		return
	}

	if m.pausedUntil == nil {
		m.pausedUntil = shared
		m.bump()
	} else if *shared > *m.pausedUntil {
		m.pausedUntil = shared
		m.bump()
	}
}

func (m *MyPrs) noDashboard() {
	m.deps.Budget.Leave(budgetName)

	if m.refreshSeq <= m.refreshDone {
		return
	}

	if m.polling {
		return
	}

	m.forcePoll = false
	m.refreshDone = m.refreshSeq
	m.bump()
}

func (m *MyPrs) letPressGo() {
	if m.refreshSeq <= m.refreshDone {
		return
	}

	if m.polling {
		return
	}

	m.refreshDone = m.refreshSeq
	m.bump()
}

func (m *MyPrs) pollDue(current Scope, now float64) bool {
	if m.polling {
		return false
	}

	if m.forcePoll {
		return true
	}

	if m.lastPollStart == nil {
		return true
	}

	return now-*m.lastPollStart >= m.every(len(SearchPatterns(current.Allow)), now)
}

func (m *MyPrs) every(patterns int, now float64) float64 {
	byCount := PollEvery(patterns, m.pollMs())
	if m.rate == nil {
		return byCount
	}

	return math.Max(byCount, m.deps.Budget.Every(budgetName, m.rate, now, m.pollMs()))
}

func (m *MyPrs) idle() {
	changed := slices.Contains([]bool{
		m.prs.Len() > 0, m.loaded, m.err != nil, m.capped, m.forcePoll,
		m.refreshSeq > m.refreshDone, len(m.failedPatterns) > 0, m.pausedUntil != nil,
	}, true)

	m.failedPatterns = []SearchFailure{}
	m.pausedUntil = nil
	m.rate = nil
	m.deps.Budget.Leave(budgetName)
	m.staleKeys = map[string]bool{}
	m.prs = js.NewMap[*PR]()
	m.loaded = false
	m.err = nil
	m.capped = false
	m.forcePoll = false
	m.refreshDone = max(m.refreshDone, m.refreshSeq)

	if changed {
		m.bump()
	}
}

func (m *MyPrs) permitted(repo string) bool {
	current := m.scope()
	if offOf(current) != "" {
		return false
	}

	return repos.Allowed(repo, current.Allow)
}

func (m *MyPrs) gate(repo string) string {
	current := m.scope()
	if off := offOf(current); off != "" {
		return offWhy(off)
	}

	if repos.Allowed(repo, current.Allow) {
		return ""
	}

	return repo + " is not an allowed repository"
}
