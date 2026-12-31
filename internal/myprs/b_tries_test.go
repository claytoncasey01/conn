package myprs_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/myprs"
)

func bMine(at float64, by string) myprs.Comment {
	return myprs.Comment{By: by, At: at, EditedAt: nil, Body: defaults().GreptileTrigger}
}

func bComments(comments ...myprs.Comment) func(p *myprs.PR) {
	return func(p *myprs.PR) { p.Comments = comments }
}

func bReviewed(at float64) func(p *myprs.PR) {
	return func(p *myprs.PR) {
		p.Reviews = []myprs.Review{{By: greptileBot, Sha: "new", At: at}}
	}
}

func (r *bRun) now() float64 {
	at := 0.0

	r.world.Change(func(w *World) { at = w.Now })

	return at
}

func (r *bRun) lostOnce() float64 {
	r.failAsks(errBLost)
	r.world.Advance(6 * bMin)
	r.poll(0)

	return r.now()
}

func (r *bRun) restart(advance float64) *myprs.MyPrs {
	again := bNew(r.world.Deps(r.file))
	r.world.Advance(advance)
	again.Refresh()
	tick(again)

	return again
}

type bWrites struct {
	mu     sync.Mutex
	file   string
	during *myprs.AskTry
	called bool
}

func (x *bWrites) TriggerReview(context.Context, string, float64) error {
	launches := bLaunches(x.file, bRepo, 7)

	x.mu.Lock()
	defer x.mu.Unlock()

	x.called = true
	if len(launches) > 0 {
		x.during = launches[0].AskTry
	}

	return errBLost
}

func (x *bWrites) ReplyToThread(context.Context, string, string) error { return nil }

func (x *bWrites) ResolveThread(context.Context, string) error { return nil }

func TestBTryIsSavedBeforeTheCall(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	writes := &bWrites{mu: sync.Mutex{}, file: run.file, during: nil, called: false}
	run.tab.SetDeps(func(deps *myprs.Deps) { deps.Writes = writes })
	run.world.Advance(6 * bMin)
	run.poll(0)

	now := run.now()
	want := `{"sha":"new","at":` + js.Number(now) + `,"firstAt":` + js.Number(now) + `,"tries":1}`

	writes.mu.Lock()
	bEqual(t, "called", writes.called, true)
	bEqual(t, "during", string(js.Marshal(writes.during)), want)
	writes.mu.Unlock()
	bEqual(t, "after", string(js.Marshal(run.saved()[0].AskTry)), want)
	bEqual(t, "armed", run.saved()[0].Armed, true)
}

func TestBLostAskIsNotPostedAgainWhenMyCommentShows(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	tried := run.lostOnce()
	bEqual(t, "asks", len(run.asks()), 1)
	run.list(bComments(bMine(tried+5000, "Jane")))
	run.failAsks(nil)
	run.poll(2 * bMin)
	run.poll(2 * bMin)
	bEqual(t, "asks after", len(run.asks()), 1)

	launch := run.saved()[0]
	bEqual(t, "launch", []any{bOpt(launch.AskedSha), *launch.AskedAt, launch.Armed},
		[]any{"new", tried, false})
	bEqual(t, "error", bOpt(run.row().Error), nil)
	bEqual(t, "status", run.status(), "waiting")
}

func TestBMyCommentAroundTheTry(t *testing.T) {
	t.Parallel()

	t.Run("a little before", func(t *testing.T) {
		t.Parallel()

		run := bRound(t, bRoundOpts{})
		tried := run.lostOnce()
		run.list(bComments(bMine(tried-bMin, "Jane")))
		run.poll(2 * bMin)
		bEqual(t, "asks", len(run.asks()), 1)
		bEqual(t, "askedSha", bOpt(run.saved()[0].AskedSha), "new")
	})

	t.Run("older, or someone else's", func(t *testing.T) {
		t.Parallel()

		run := bRound(t, bRoundOpts{})
		tried := run.lostOnce()
		run.list(bComments(bMine(tried-3*bMin, "Jane"), bMine(tried+bSecond, "sam")))
		run.poll(2 * bMin)
		bEqual(t, "asks", len(run.asks()), 2)
		bEqual(t, "tries", bTries(run.saved()[0]), 2)
	})
}

func TestBOnlyMyGreptileAskCountsAsLanded(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	tried := run.lostOnce()
	thanks := bMine(tried+30*bSecond, "Jane")
	thanks.Body = "thanks, fixed"
	run.list(bComments(thanks))
	run.failAsks(nil)
	run.poll(2 * bMin)
	bEqual(t, "asks", len(run.asks()), 2)

	launch := run.saved()[0]
	bEqual(t, "launch", []any{bOpt(launch.AskedSha), bTries(launch)}, []any{"new", 2})
}

func TestBRestartKeepsTheMinuteBetweenTries(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	run.lostOnce()
	bEqual(t, "asks", len(run.asks()), 1)

	again := run.restart(30 * bSecond)
	bEqual(t, "30 s", len(run.asks()), 1)
	run.world.Advance(31 * bSecond)
	again.Refresh()
	tick(again)
	bEqual(t, "61 s", len(run.asks()), 2)
	bEqual(t, "tries", bTries(run.saved()[0]), 2)
}

const bStopped = "Could not ask Greptile for a review: the ask could not be confirmed after 3 " +
	"tries, so conn has stopped. Look at the PR's comments, and ask by hand if none is there. " +
	"(gh: timed out after 30000 ms)"

func TestBAtMostThreeTriesPerHead(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	run.lostOnce()

	for range 6 {
		run.poll(2 * bMin)
	}

	bEqual(t, "asks", len(run.asks()), 3)

	launch := run.saved()[0]
	bEqual(t, "launch", []any{bOpt(launch.AskedSha), launch.Armed, bTries(launch)},
		[]any{nil, true, 3})
	bEqual(t, "error", bOpt(run.row().Error), bStopped)
	again := run.restart(2 * bMin)
	bEqual(t, "after restart", len(run.asks()), 3)

	shown, _ := bOpt(bRow(t, again).Error).(string)
	bContains(t, "restart error", shown, "could not be confirmed")
	run.list(func(p *myprs.PR) { p.HeadSha = "newer" })
	run.failAsks(nil)
	run.poll(2 * bMin)
	bEqual(t, "new head", len(run.asks()), 4)

	launch = run.saved()[0]
	bEqual(t, "new launch", []any{bOpt(launch.AskedSha), bTries(launch)}, []any{"newer", 1})
}

func TestBRetryRecordsTheFirstTrysTime(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	first := run.lostOnce()
	run.list(bComments(myprs.Comment{
		By: greptileBot, At: first + 30*bSecond, EditedAt: nil, Body: "",
	}))
	run.failAsks(nil)
	run.poll(2 * bMin)
	bEqual(t, "asks", len(run.asks()), 2)

	launch := run.saved()[0]
	bEqual(t, "launch", []any{bOpt(launch.AskedSha), *launch.AskedAt}, []any{"new", first})
	bEqual(t, "status", run.status(), "ready")
}

func TestBMyLateCommentSettlesTheRound(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{})
	first := run.lostOnce()

	for range 3 {
		run.poll(2 * bMin)
	}

	bEqual(t, "asks", len(run.asks()), 3)

	try := run.saved()[0].AskTry
	if try == nil {
		t.Fatal("no try saved")
	}

	bEqual(t, "try", []any{try.FirstAt, try.At}, []any{first, first + 4*bMin})
	run.list(bComments(bMine(first+bSecond, "Jane")))
	run.poll(2 * bMin)
	bEqual(t, "asks after", len(run.asks()), 3)

	launch := run.saved()[0]
	bEqual(t, "launch", []any{bOpt(launch.AskedSha), *launch.AskedAt, launch.Armed},
		[]any{"new", first, false})
	bEqual(t, "error", bOpt(run.row().Error), nil)
}

func bAskedNew(l *myprs.Launch) {
	l.Armed, l.AskedSha, l.AskedAt = false, new("new"), new(float64(worldT0))
}

func TestBRowGoesWaitingFindingsReady(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{launch: bAskedNew})
	run.poll(0)
	bEqual(t, "asked", run.status(), "waiting")
	run.list(bReviewed(worldT0+bMin), func(p *myprs.PR) {
		p.Threads = []myprs.Thread{thread(func(one *myprs.Thread) { one.By = greptileBot })}
	})
	run.poll(0)
	bEqual(t, "bot thread", run.status(), "findings")
	run.list(bReviewed(worldT0+bMin), func(p *myprs.PR) {
		p.Threads = []myprs.Thread{thread(func(one *myprs.Thread) { one.By = "sam" })}
	})
	run.poll(0)

	row := run.row()
	bEqual(t, "clear", []any{row.Status, row.CanStart, row.Label},
		[]any{"ready", true, "Re-review"})
	bEqual(t, "asks", run.asks(), []Ask{})
}

func bState(row *myprs.Row) []any { return []any{row.Status, row.CanStart, bOpt(row.Reason)} }

func TestBHeadMovedOnAfterTheAskIsIdle(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{launch: func(l *myprs.Launch) {
		l.Armed, l.AskedSha, l.AskedAt = false, new("older"), new(float64(worldT0))
	}})
	run.poll(0)
	bEqual(t, "status", run.status(), "idle")
	run.sessions("idle")
	bEqual(t, "idle session", bState(run.row()),
		[]any{"idle", false, "its session (self-repo-7-2) is still open: close it to start " +
			"the next round"})

	for _, status := range []string{"busy", "waiting"} {
		run.sessions(status)
		bEqual(t, status, bState(run.row()),
			[]any{"running", false, "a session named self-repo-7-2 is running"})
	}
}

func TestBLiveSessionOfAnOpenRoundIsRunning(t *testing.T) {
	t.Parallel()

	t.Run("armed round at work", func(t *testing.T) {
		t.Parallel()

		run := bRound(t, bRoundOpts{session: "busy"})
		run.poll(0)
		bEqual(t, "state", bState(run.row()),
			[]any{"running", false, "a session named self-repo-7-2 is running"})
	})

	t.Run("a session with no record", func(t *testing.T) {
		t.Parallel()

		run := bRound(t, bRoundOpts{launch: func(l *myprs.Launch) {
			bAskedNew(l)
			l.Name = "self-repo-7-9"
		}})

		folder, err := myprs.Folder("/data", bRepo, 7)
		if err != nil {
			t.Fatal(err)
		}

		bSessions(run.world, bLive("self-repo-7-3", filepath.Join(folder, "repo"), "idle"))
		run.poll(0)
		bEqual(t, "status", run.status(), "running")
	})
}

func TestBFinishedRoundThatPushedNothingIsDisarmed(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{
		pull: func(p *myprs.PR) { p.HeadSha = "old" }, session: "idle",
		replies: new(float64(worldT0)),
	})
	run.world.Change(func(w *World) { w.Scope.CloseFinished = false })
	run.poll(0)
	run.world.Advance(bMin)
	run.tab.Tick()
	run.poll(0)
	bEqual(t, "armed", run.saved()[0].Armed, false)
	bEqual(t, "row", []any{run.status(), run.row().CanStart}, []any{"idle", false})
	run.list(func(p *myprs.PR) { p.HeadSha = "pushed-later" })
	run.poll(2 * bMin)
	run.poll(10 * bMin)
	bEqual(t, "asks", run.asks(), []Ask{})
}

func TestBOpenFinishedSessionWaitsAMinuteAfterItsReplies(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{
		pull: func(p *myprs.PR) { p.HeadSha = "old" }, session: "idle",
		replies: new(float64(worldT0 + 30*bSecond)),
	})
	run.poll(0)
	run.world.Advance(bMin)
	run.tab.Tick()
	run.poll(0)
	bEqual(t, "armed", run.saved()[0].Armed, true)
	run.list()
	run.poll(30 * bSecond)
	bEqual(t, "asks", len(run.asks()), 1)
	bEqual(t, "askedSha", bOpt(run.saved()[0].AskedSha), "new")
}

func TestBRoundOverWithItsSessionOpenShowsItsRealStatus(t *testing.T) {
	t.Parallel()

	run := bRound(t, bRoundOpts{session: "idle", replies: new(float64(worldT0))})
	run.world.Change(func(w *World) { w.Scope.CloseFinished = false })
	run.poll(0)
	run.world.Advance(bMin)
	run.tab.Tick()
	run.poll(0)
	bEqual(t, "asks", len(run.asks()), 1)
	bEqual(t, "waiting", bState(run.row()), []any{
		"waiting", false,
		"its session (self-repo-7-2) is still open: close it to start the next round",
	})
	run.list(bReviewed(run.now() + bMin))
	run.poll(2 * bMin)

	row := run.row()
	state := ""

	if row.SlackDraft != nil {
		state = row.SlackDraft.State
	}

	bEqual(t, "ready", []any{row.Status, state, row.CanStart}, []any{"ready", "saved", false})
}
