package reviews

import (
	"context"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/nodepath"

	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

// Timings and limits, in milliseconds where they are times.
const (
	restartMs       = 30_000
	appearMs        = 5 * 60_000
	gitClean        = 30 * time.Second
	lookAgainMs     = 30_000
	scanOverlapMs   = 15 * 60_000
	dmOverlapMs     = 15 * 60_000
	refreshGiveUpMs = 150_000
	requestedLimit  = 100
	// OpenLimit is how many PRs the every-open-PR search reads per pattern.
	OpenLimit = 200
	// FetchPerScan is the most PRs a scan named that are read from GitHub per scan.
	FetchPerScan        = 30
	maxUnmatched        = 40
	cloneTTLMs          = 10_000
	signedOutDelayMaxMs = 3_600_000
	signedOutBackoff    = 2
	dayMs               = 86_400_000
	tickEvery           = 600 * time.Millisecond
	budgetName          = "reviews"
)

const (
	rateDetail      = "Reviews is paused: GitHub's rate limit is used up"
	signedOutDetail = "Slack is signed out: sign in to the claude.ai Slack connector"
	moduleGitHub    = "github"
	moduleSlack     = "slack"
)

const (
	slackUnused    = "unused"
	slackOK        = "ok"
	slackNeedsAuth = "needs-auth"
	slackError     = "error"
)

// GitHub is where the poll reads from (Gh, or a fake).
type GitHub interface {
	Login(ctx context.Context) (string, error)
	Search(ctx context.Context, queries []Query) ([]SearchResult, *ghbudget.RateInfo, error)
	Fetch(ctx context.Context, prs []KeyParts, onRate func(*ghbudget.RateInfo)) (
		*js.Map[*PR], error)
	Diff(ctx context.Context, repo, baseRef, commit string) (string, error)
	PostReview(ctx context.Context, repo string, number int64, post ReviewPost) (string, error)
	MyReviews(ctx context.Context, repo string, number int64, login string) (
		[]PostedReview, error)
}

// SettingsSource is the settings holder: read again on every tick.
type SettingsSource interface {
	Current() (settings.Settings, uint64)
	Setup() bool
}

// Config is Reviews' fixed tuning.
type Config struct {
	PollMs          float64
	FirstWindowDays float64
	DMScanMs        float64
	ChannelScanMs   float64
	CloseAfterMs    float64
	CloseCapMs      float64
	Me              string
	Dry             bool
	NamePattern     *regexp.Regexp
}

// Deps are what Reviews reads and calls.
type Deps struct {
	Gh         GitHub
	Scan       func(ctx context.Context, input ScanInput) (ScanResult, error)
	DMScan     func(ctx context.Context, allow []string, sinceTS string) ([]DMFind, error)
	File       string
	Settings   SettingsSource
	CloneFor   func(repo string) string
	OriginOf   func(folder string) string
	SeenRepos  func() []string
	HasClients func() bool
	Sessions   func() []sessions.LiveSession
	Settled    func() (float64, bool)
	Bump       func()
	Now        func() float64
	Launch     func(ctx context.Context, opts LaunchOpts) LaunchResult
	Git        func(
		ctx context.Context, args []string, dir string, timeout time.Duration,
	) (string, error)
	InputState     func(ctx context.Context, pid string) string
	CloseWorkspace func(ctx context.Context, pid string) (int, string)
	Exists         func(path string) bool
	WorktreeClone  func(worktree string) string
	DraftAt        func(worktree string) *float64
	ReadDraft      func(path string) (string, bool)
	Record         func(name string, ok bool, detail string)
	Budget         *ghbudget.Budget
	Logger         *log.Logger
	Config         Config
}

type failedPattern struct {
	Pattern string `json:"pattern"`
	Error   string `json:"error"`
}

type cloneHit struct {
	path string
	at   float64
}

// Reviews is the Reviews tab's state. Safe for use from several goroutines.
type Reviews struct {
	state

	deps  Deps
	names Names
	ctx   context.Context
	// The mutex is held between calls to gh, claude, git and cmux, never across one.
	mu   sync.Mutex
	work sync.WaitGroup
}

type state struct {
	file            *File
	writable        bool
	me              *string
	prs             *js.Map[*PR]
	readAt          map[string]float64
	endedPrs        *js.Map[*PR]
	addedDuringPoll *js.Map[bool]
	reading         map[string]bool
	capped          []string
	failed          []failedPattern
	rate            *ghbudget.RateInfo
	storeError      *string
	pausedUntil     *float64
	seenKey         *string
	bootRead        bool
	polling         bool
	scanning        bool
	dmScanning      bool
	dmForce         bool
	forcePoll       bool
	refreshSeq      int
	refreshDone     int
	runSeq          int
	refreshAt       float64
	lastPollStart   *float64
	lastPollAt      *float64
	lastScanAt      *float64
	nextScanAt      float64
	nextDiscovery   float64
	nextDMScanAt    float64
	signedOutDelay  float64
	err             *string
	slack           string
	slackError      *string
	dmError         *string
	starting        map[string]bool
	closing         bool
	sweeping        bool
	sweepFailed     map[string]string
	finishing       map[string]bool
	idleSince       map[string]float64
	nextLook        map[string]float64
	seenPid         map[*Launch]float64
	clones          map[string]cloneHit
	drafting        map[*Launch]bool
	draftLooked     map[*Launch]bool
	diffTriedAt     map[*Launch]float64
	posting         map[launchID]bool
	unsure          map[launchID]unsurePost
}

// New is Reviews over deps; nothing runs until Run (or Tick) is called.
func New(ctx context.Context, deps Deps) *Reviews {
	if deps.Budget == nil {
		deps.Budget = ghbudget.New()
	}

	return &Reviews{
		deps: deps, names: Names{Pattern: deps.Config.NamePattern},
		ctx: ctx, mu: sync.Mutex{}, work: sync.WaitGroup{},
		file: nil, writable: true, me: nil, prs: js.NewMap[*PR](), readAt: map[string]float64{},
		endedPrs: js.NewMap[*PR](), addedDuringPoll: js.NewMap[bool](),
		reading: map[string]bool{}, capped: []string{}, failed: []failedPattern{},
		rate: nil, storeError: nil, pausedUntil: nil, seenKey: nil, bootRead: false,
		polling: false, scanning: false, dmScanning: false, dmForce: false,
		forcePoll: false, refreshSeq: 0, refreshDone: 0, runSeq: 0, refreshAt: 0,
		lastPollStart: nil, lastPollAt: nil, lastScanAt: nil, nextScanAt: 0,
		nextDiscovery: 0, nextDMScanAt: 0, signedOutDelay: deps.Config.PollMs, err: nil,
		slack: slackUnused, slackError: nil, dmError: nil, starting: map[string]bool{},
		closing: false, sweeping: false, sweepFailed: map[string]string{},
		finishing: map[string]bool{}, idleSince: map[string]float64{},
		nextLook: map[string]float64{}, seenPid: map[*Launch]float64{},
		clones: map[string]cloneHit{}, drafting: map[*Launch]bool{},
		draftLooked: map[*Launch]bool{}, diffTriedAt: map[*Launch]float64{},
		posting: map[launchID]bool{},
		unsure:  map[launchID]unsurePost{},
	}
}

// Run ticks every 600 ms until ctx ends, then waits for the work in flight.
func (r *Reviews) Run(ctx context.Context) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			r.work.Wait()

			return
		case <-ticker.C:
			r.safeTick()
		}
	}
}

// Tick is called every 600 ms.
func (r *Reviews) Tick() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.deps.Config.Dry {
		return
	}

	now := r.now()

	if r.refreshSeq > r.refreshDone {
		if now-r.refreshAt >= refreshGiveUpMs {
			r.refreshDone = r.refreshSeq
			r.bump()
		}
	}

	current, version := r.settings()

	r.readAtBoot()

	if r.takeDrafts(r.entries()) {
		r.bump()
	}

	r.startAutoClose()

	if r.seenKey == nil {
		key := scanKey(&current)
		r.seenKey = &key
	}

	if !r.githubOn(&current) {
		r.deps.Budget.Leave(budgetName)

		if r.refreshSeq > r.refreshDone {
			if !r.polling {
				r.refreshDone = r.refreshSeq
				r.bump()
			}
		}

		return
	}

	r.tickPoll(now, current, version)
	r.tickScans(now, &current)
}

// Refresh polls on the next tick.
func (r *Reviews) Refresh() (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.refreshSeq++
	seq := r.refreshSeq

	if r.deps.Config.Dry {
		r.refreshDone = seq

		return seq, nil
	}

	r.refreshAt = r.now()
	r.forcePoll = true
	r.signedOutDelay = r.deps.Config.PollMs
	r.nextScanAt = 0
	r.nextDiscovery = 0
	r.nextDMScanAt = 0
	current, _ := r.settings()

	err := r.reopen(&current)
	if err != nil {
		return 0, err
	}

	r.dmForce = r.dmsOn(&current)

	if !r.githubOn(&current) {
		r.refreshDone = seq
	}

	r.bump()

	return seq, nil
}

// SettingsChanged makes the next poll and the scans run at once.
func (r *Reviews) SettingsChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.deps.Config.Dry {
		return
	}

	current, _ := r.settings()
	clear(r.clones)

	err := r.reopen(&current)
	if err != nil {
		r.logf("reviews: settings change failed %v", err)

		return
	}

	key := scanKey(&current)
	if r.seenKey != nil {
		if key == *r.seenKey {
			r.bump()

			return
		}
	}

	r.seenKey = &key
	r.forcePoll = true
	r.nextScanAt = 0
	r.nextDiscovery = 0
	r.nextDMScanAt = 0
	r.bump()
}

func (r *Reviews) safeTick() {
	defer r.recovered("reviews tick failed")

	r.Tick()
}

func (r *Reviews) recovered(what string) {
	failure := recover()
	if failure != nil {
		r.logf("%s %v", what, failure)
	}
}

func (r *Reviews) spawn(task func()) {
	r.work.Go(func() {
		defer r.recovered("reviews: background work failed")

		r.mu.Lock()
		defer r.mu.Unlock()

		task()
	})
}

func (r *Reviews) outside(call func()) {
	r.mu.Unlock()
	defer r.mu.Lock()

	call()
}

func (r *Reviews) settings() (settings.Settings, uint64) {
	return r.deps.Settings.Current()
}

func (r *Reviews) now() float64 { return r.deps.Now() }

func (r *Reviews) logf(format string, args ...any) {
	if r.deps.Logger != nil {
		r.deps.Logger.Printf(format, args...)
	}
}

func (r *Reviews) record(name string, ok bool, detail string) {
	if r.deps.Record != nil {
		r.deps.Record(name, ok, detail)
	}
}

func (r *Reviews) bump() {
	if r.deps.Bump != nil {
		r.deps.Bump()
	}
}

func (r *Reviews) dataDir() string { return nodepath.Dir(r.deps.File) }

func (r *Reviews) exists(path string) bool {
	if r.deps.Exists != nil {
		return r.deps.Exists(path)
	}

	return exists(path)
}

func (r *Reviews) githubOn(current *settings.Settings) bool {
	if r.deps.Settings.Setup() {
		return false
	}

	return current.GitHub.Enabled
}

func (r *Reviews) channelsOn(current *settings.Settings) bool {
	if !r.githubOn(current) {
		return false
	}

	if !current.Slack.Enabled {
		return false
	}

	return len(current.Slack.Channels) > 0
}

func (r *Reviews) dmsOn(current *settings.Settings) bool {
	if !r.githubOn(current) {
		return false
	}

	if !current.Slack.Enabled {
		return false
	}

	return current.Slack.DMs
}

func (r *Reviews) cloneOf(repo string) string {
	key := strings.ToLower(repo)
	now := r.now()

	if hit, found := r.clones[key]; found {
		if now-hit.at < cloneTTLMs {
			return hit.path
		}
	}

	path := r.deps.CloneFor(key)
	r.clones[key] = cloneHit{path: path, at: now}

	return path
}

func (r *Reviews) noClone(repo string) *string {
	if r.cloneOf(repo) != "" {
		return nil
	}

	why := "No local clone of " + repo + ": set a folder in Settings"

	return &why
}

func scanKey(current *settings.Settings) string {
	return string(js.Marshal([]any{
		current.Repos.Allow, current.GitHub.Enabled, current.Slack.Enabled,
		current.Slack.Channels, current.Slack.DMs, current.Reviews.Requested,
		current.Reviews.AllOpen,
	}))
}

// SourcesOf are the review sources the settings turn on.
func SourcesOf(current *settings.Settings) Sources {
	sources := Sources{
		Requested: current.Reviews.Requested, Channels: nil, DMs: false,
		AllOpen: current.Reviews.AllOpen,
	}

	if !current.Slack.Enabled {
		return sources
	}

	if len(current.Slack.Channels) > 0 {
		sources.Channels = current.Slack.Channels
	}

	sources.DMs = current.Slack.DMs

	return sources
}

// SearchPatterns are the patterns that need a search of their own.
func SearchPatterns(allow []string) []string {
	owners := map[string]bool{}

	for _, pattern := range allow {
		if strings.HasSuffix(pattern, "/*") {
			owners[pattern] = true
		}
	}

	out := []string{}

	for _, pattern := range allow {
		if strings.HasSuffix(pattern, "/*") {
			out = append(out, pattern)

			continue
		}

		owner := pattern[:max(0, strings.Index(pattern, "/"))]
		if !owners[owner+"/*"] {
			out = append(out, pattern)
		}
	}

	return out
}

// PollEvery is how long Reviews waits between polls.
func PollEvery(rate *ghbudget.RateInfo, now, base float64) float64 {
	return ghbudget.PollInterval(rate, now, base, 1)
}

func (r *Reviews) readAtBoot() {
	if r.bootRead {
		return
	}

	if r.file != nil {
		return
	}

	if r.deps.Settings.Setup() {
		return
	}

	r.bootRead = true

	read := ReadFile(r.deps.File)
	if read.Kind == ReadV2 {
		r.file = read.V2
	}
}

func (r *Reviews) startAutoClose() {
	if r.closing {
		return
	}

	if r.file == nil {
		return
	}

	if !r.anyOpenLaunch() {
		return
	}

	r.closing = true
	r.autoClose(r.entries(), 0, 0, true)
}

func (r *Reviews) anyOpenLaunch() bool {
	for _, key := range r.file.PRs.Keys() {
		entry, _ := r.file.PRs.Get(key)
		for _, launch := range entry.Launches {
			if launch.ClosedAt == nil {
				return true
			}
		}
	}

	return false
}

func (r *Reviews) tickPoll(now float64, current settings.Settings, version uint64) {
	r.updatePause(now)

	if r.pausedUntil != nil {
		if r.refreshSeq > r.refreshDone {
			if !r.polling {
				r.forcePoll = false
				r.refreshDone = r.refreshSeq
				r.bump()
			}
		}

		return
	}

	if r.polling {
		return
	}

	if !r.pollDue(now) {
		return
	}

	r.forcePoll = false
	r.runSeq = r.refreshSeq
	started := now
	r.lastPollStart = &started
	r.polling = true
	r.startPoll(current, version)
}

func (r *Reviews) updatePause(now float64) {
	if r.pausedUntil != nil {
		if now >= *r.pausedUntil {
			r.pausedUntil = nil
			r.forcePoll = true
			r.bump()
		}
	}

	if shared := r.deps.Budget.PausedUntil(now); shared != nil {
		if r.pausedUntil == nil {
			r.pausedUntil = shared
			r.bump()
		} else if *shared > *r.pausedUntil {
			r.pausedUntil = shared
			r.bump()
		}
	}
}

func (r *Reviews) pollDue(now float64) bool {
	if r.forcePoll {
		return true
	}

	if r.lastPollStart == nil {
		return true
	}

	every := r.deps.Budget.Every(budgetName, r.rate, now, r.deps.Config.PollMs)

	return now-*r.lastPollStart >= every
}

func (r *Reviews) tickScans(now float64, current *settings.Settings) {
	r.tickChannelScan(now, current)

	if !r.dmScanning {
		if r.dmDue(now, current) {
			r.dmScanning = true
			r.dmForce = false
			r.nextDMScanAt = now + r.deps.Config.DMScanMs
			r.startDMScan(now, *current)

			return
		}
	}

	r.dropDMPress()
}

func (r *Reviews) tickChannelScan(now float64, current *settings.Settings) {
	if r.scanning {
		return
	}

	if now >= r.nextScanAt {
		if !r.channelsOn(current) {
			return
		}

		if r.deps.HasClients() {
			r.startScan(now, current)
		}
	}
}

func (r *Reviews) dropDMPress() {
	if !r.dmForce {
		return
	}

	if r.dmScanning {
		return
	}

	if r.polling {
		return
	}

	if r.forcePoll {
		return
	}

	r.dmForce = false
	done := r.refreshDone

	r.settle()

	if r.refreshDone != done {
		r.bump()
	}
}

func (r *Reviews) startScan(now float64, current *settings.Settings) {
	plan := r.plan(now, *current)
	if plan == nil {
		return
	}

	r.scanning = true
	input := r.scanInput(plan)

	r.spawn(func() { r.scanOnce(plan, input) })
}

func (r *Reviews) settle() {
	if r.polling {
		return
	}

	if r.scanning {
		return
	}

	if r.dmScanning {
		return
	}

	if r.forcePoll {
		return
	}

	if r.dmForce {
		current, _ := r.settings()
		if r.dmReady(&current) {
			return
		}
	}

	r.refreshDone = max(r.refreshDone, r.runSeq)
}

func (r *Reviews) save() {
	if r.file == nil {
		return
	}

	if !r.writable {
		return
	}

	err := SaveFile(r.deps.File, r.file, nil)
	if err != nil {
		r.logf("reviews: could not save %s", message(nodeError(err)))
	}
}

func (r *Reviews) reopen(current *settings.Settings) error {
	if r.deps.Settings.Setup() {
		return nil
	}

	if r.file != nil {
		if r.writable {
			return nil
		}
	}

	file, err := r.open(current)
	if err != nil {
		return err
	}

	r.file = file

	return nil
}

func (r *Reviews) notSaving() string {
	why := "it could not be opened"
	if r.storeError != nil {
		why = *r.storeError
	}

	return "reviews.json cannot be saved, so this would be lost at the next restart: " + why
}

func (r *Reviews) open(current *settings.Settings) (*File, error) {
	seen := r.deps.SeenRepos()
	allow := current.Repos.Allow

	if allow == nil {
		allow = []string{}
	}

	opened, err := OpenFile(r.deps.File, MigrateContext{
		Allow: allow, Seen: seen, OriginOf: r.deps.OriginOf, Exists: r.deps.Exists,
	})
	if err != nil {
		return nil, err
	}

	clear(r.seenPid)

	r.writable = opened.Writable
	r.storeError = nil

	switch {
	case !opened.Writable:
		why := opened.Error
		r.storeError = &why
		r.logf("reviews: %s", opened.Error)
	case opened.Migrated != nil:
		r.logf("reviews: reviews.json moved to version 2 (%d records; the old file is %s)",
			*opened.Migrated, opened.KeptAs)
	case opened.KeptAs != "":
		r.logf("reviews: reviews.json could not be used; it was kept as %s and a new one is "+
			"started", opened.KeptAs)
	}

	return opened.File, nil
}

func message(err error) string { return js.Slice(err.Error(), failureUnits) }
