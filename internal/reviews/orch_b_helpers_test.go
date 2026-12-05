package reviews_test

import (
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	bAfterMin = 10
	bCapMin   = 60
	bClone    = "/nowhere/clones/widgets"
	bPid      = 501
	bPidText  = "501"
	bSession  = "s-1"
	bIdle     = "idle"
	bBusy     = "busy"
	bModel    = "sonnet"
	bStatus   = "status --porcelain"
	bGitLimit = 30 * time.Second
	bWaitStep = time.Millisecond
	bPR       = 7
)

func bName(number int64) string {
	return "pr-" + strconv.FormatInt(number, 10) + "-acme--widgets"
}

func bMine(dir string, number int64, change func(session *sessions.LiveSession),
) sessions.LiveSession {
	session := sessions.LiveSession{
		Name: bName(number), Cwd: worktreeOf(dir, worldRepo, number), Status: bIdle,
		SessionID: bSession, PID: bPid,
	}

	if change != nil {
		change(&session)
	}

	return session
}

func bListed(number int64) *reviews.PR {
	return prOf(func(pr *reviews.PR) { pr.Number, pr.Requested = number, []string{worldMe} })
}

func bReady(t *testing.T, opts setupOpts) (*reviews.Reviews, *world) {
	t.Helper()

	if opts.open == nil {
		opts.open = []*reviews.PR{bListed(bPR)}
	}

	tab, fakes := setup(t, opts)
	tickAndSettle(tab)

	return tab, fakes
}

type bLaunchOpts struct {
	number   int64
	sessions func(dir string) []sessions.LiveSession
}

type bHarness struct {
	t      *testing.T
	tab    *reviews.Reviews
	fakes  *world
	number int64
}

func bLaunched(t *testing.T, opts bLaunchOpts) *bHarness {
	t.Helper()

	number := opts.number
	if number == 0 {
		number = bPR
	}

	tab, fakes := bReady(t, setupOpts{open: []*reviews.PR{bListed(number)}})
	harness := &bHarness{t: t, tab: tab, fakes: fakes, number: number}

	reply := harness.start(bModel)
	if reply.Code != 200 {
		t.Fatalf("the launch answered %d %s", reply.Code, reply.Body)
	}

	live := []sessions.LiveSession{bMine(fakes.dir, number, nil)}
	if opts.sessions != nil {
		live = opts.sessions(fakes.dir)
	}

	fakes.with(func(fakes *world) { fakes.sessions = live })

	return harness
}

func (run *bHarness) start(model string) reviews.Reply {
	run.t.Helper()

	return bStart(run.t, run.tab, strconv.FormatInt(run.number, 10), model)
}

func bStart(t *testing.T, tab *reviews.Reviews, number, model string) reviews.Reply {
	t.Helper()

	reply, err := tab.Start(t.Context(), worldRepo, number, model, nil)
	if err != nil {
		t.Fatal(err)
	}

	return reply
}

func (run *bHarness) at(minutes float64) {
	run.fakes.with(func(fakes *world) { fakes.now = worldT0 + minutes*minuteMs })
	run.tab.Tick()
	run.tab.Settle()
}

func (run *bHarness) review(minutes float64) {
	run.t.Helper()

	number := run.number

	run.fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{prOf(func(pr *reviews.PR) {
			pr.Number, pr.Requested = number, []string{worldMe}
			pr.Reviews = []reviews.Review{myReview(func(review *reviews.Review) {
				review.SubmittedAt = worldT0 + minutes*minuteMs
			})}
		})}
	})
	run.refresh()
	run.at(minutes)
}

func (run *bHarness) refresh() {
	run.t.Helper()

	_, err := run.tab.Refresh()
	if err != nil {
		run.t.Fatal(err)
	}
}

func (run *bHarness) launch() *reviews.Launch {
	run.t.Helper()

	launches := bLaunches(run.fakes.file, run.number)
	if len(launches) == 0 {
		run.t.Fatal("no launch is saved")
	}

	return launches[0]
}

func bLaunches(file string, number int64) []*reviews.Launch {
	entry, found := reviews.LoadFile(file).PRs.Get(keyOf(number))
	if !found {
		return nil
	}

	return entry.Launches
}

func bInputs(fakes *world) []string {
	fakes.mu.Lock()
	defer fakes.mu.Unlock()

	return append([]string{}, fakes.inputCalls...)
}

func bCloses(fakes *world) []string {
	fakes.mu.Lock()
	defer fakes.mu.Unlock()

	return append([]string{}, fakes.closeCalls...)
}

func bGits(fakes *world) []string {
	fakes.mu.Lock()
	defer fakes.mu.Unlock()

	out := make([]string, 0, len(fakes.git))
	for _, call := range fakes.git {
		out = append(out, bGitText(call.args, call.dir, call.timeout))
	}

	return out
}

func bGitText(args []string, dir string, timeout time.Duration) string {
	return strings.Join(args, " ") + " @" + dir + " " + timeout.String()
}

func bStatusOf(worktree string) string {
	return bGitText([]string{"status", "--porcelain"}, worktree, bGitLimit)
}

func bRemoveOf(worktree string) string {
	return bGitText([]string{"worktree", "remove", worktree}, bClone, bGitLimit)
}

func bClosedLaunch(t *testing.T) *bHarness {
	t.Helper()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	run.at(1)
	run.fakes.with(func(fakes *world) { fakes.sessions = nil })
	run.at(2)

	if run.launch().ClosedAt == nil {
		t.Fatal("the launch is not closed")
	}

	return run
}

func (run *bHarness) leaves(minutes float64) {
	run.t.Helper()

	run.fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{} })
	run.refresh()
	run.at(minutes)
	run.tab.Settle()
}

func bSeed(t *testing.T, file, worktree string) {
	t.Helper()

	loaded := reviews.LoadFile(file)
	session := "s"
	closedAt := float64(worldT0 - 1_800_000)
	loaded.PRs.Set(keyOf(bSeeded), &reviews.Entry{
		FirstSeenAt: worldT0 - hourMs, Requested: true, SeenAt: worldT0 - hourMs,
		Launches: []*reviews.Launch{{
			At: worldT0 - hourMs, Model: bModel, Name: "pr-9",
			HeadSha: "aaa", Worktree: worktree, SessionID: &session, ClosedAt: &closedAt,
		}},
		Scan: reviews.Scan{Tries: 0, LastAt: 0}, ThreadScan: reviews.ThreadScan{HeadSha: ""},
	})

	err := reviews.SaveFile(file, loaded, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func bOldWorktree(dir string, number int64) string {
	return filepath.Join(dir, "reviews", "pr-"+strconv.FormatInt(number, 10), "widgets")
}

type bLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *bLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.lines = append(l.lines, string(data))

	return len(data), nil
}

func (l *bLog) count(what string) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	found := 0

	for _, line := range l.lines {
		if strings.Contains(line, what) {
			found++
		}
	}

	return found
}

func (l *bLog) total() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	return len(l.lines)
}

func bLogTo(tab *reviews.Reviews) *bLog {
	logged := &bLog{mu: sync.Mutex{}, lines: nil}

	tab.SetDeps(func(deps *reviews.Deps) { deps.Logger = log.New(logged, "", 0) })

	return logged
}

func bWaitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(gateWait))
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}

		time.Sleep(bWaitStep)
	}
}

func bPolledAt(t *testing.T, tab *reviews.Reviews) float64 {
	t.Helper()

	at := view(t, tab).LastPollAt
	if at == nil {
		return 0
	}

	return *at
}

func bNewDry(t *testing.T, fakes *world) *reviews.Reviews {
	t.Helper()

	return reviews.New(t.Context(), reviews.Deps{
		Gh: worldGh{w: fakes}, Scan: fakes.scan, DMScan: fakes.dmScan, File: fakes.file,
		Settings: fakes.settings, CloneFor: fakes.cloneFor, OriginOf: fakes.origin,
		SeenRepos: func() []string { return nil }, HasClients: fakes.hasClients,
		Sessions: fakes.liveSessions, Settled: fakes.settled, Bump: fakes.bump, Now: fakes.clock,
		Launch: fakes.launch,
		Git:    fakes.runGit, InputState: fakes.input, CloseWorkspace: fakes.closeWorkspace,
		Exists: fakes.isThere, WorktreeClone: fakes.worktreeClone, Record: fakes.record,
		Budget: nil,
		Logger: nil,
		Config: reviews.Config{
			PollMs: pollMs, FirstWindowDays: 2, DMScanMs: 600_000, ChannelScanMs: 1e12,
			CloseAfterMs: bAfterMin * minuteMs, CloseCapMs: bCapMin * minuteMs, Me: "", Dry: true,
			NamePattern: names().Pattern,
		},
	})
}
