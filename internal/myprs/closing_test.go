package myprs_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/claytoncasey01/conn/internal/myprs"
)

const closePid = "1"

// closing is a round whose session has just gone idle, its file and saved launch read.
func closing(t *testing.T, opts cRoundOpts) *cRound {
	t.Helper()

	if opts.session == "" {
		opts.session = "idle"
	}

	run := cNewRound(t, opts)
	run.poll(0)
	run.after(0)

	return run
}

func (r *cRound) after(ms float64) {
	r.world.Advance(ms)
	r.myPrs.Tick()
	r.myPrs.Settle()
}

func (r *cRound) closes() []string {
	var out []string

	r.world.Change(func(w *World) { out = append(out, w.Closes...) })

	return out
}

func (r *cRound) setStatus(status string) {
	r.setSessions(cSession("self-repo-7-2", cCloneWorktree, status))
}

func TestARoundsSessionIsClosed(t *testing.T) {
	t.Parallel()

	written := cAt(worldT0 - cMinuteMs)

	tests := []struct {
		name    string
		replies *float64
		before  func(run *cRound)
		wait    float64
	}{
		{"a minute after the round is over", written, func(*cRound) {}, 1},
		{
			"after the usual wait, when it worked on after the round", written,
			func(run *cRound) {
				run.setStatus("busy")
				run.after(20 * cMinuteMs)
				run.setStatus("idle")
				run.after(0)
			}, 10,
		},
		{
			"after the usual wait, when it answered you within minutes of the round", written,
			func(run *cRound) {
				run.after(30_000)
				run.setStatus("busy")
				run.after(cMinuteMs)
				run.setStatus("idle")
				run.after(0)
			}, 10,
		},
		{"after an idle hour, with no replies file", nil, func(*cRound) {}, 60},
		{
			"after an idle hour, with only an earlier round's file", cAt(worldT0 - 2*hourMs),
			func(*cRound) {}, 60,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			run := closing(t, cRoundOpts{replies: test.replies})
			test.before(run)

			run.after(test.wait*cMinuteMs - 40_000)
			bEqual(t, "closes before", run.closes(), []string(nil))
			run.after(40_000)
			bEqual(t, "closes", run.closes(), []string{closePid})

			if saved := run.saved()[0]; saved.ClosedAt == nil {
				t.Error("the launch is not saved as closed")
			}
		})
	}
}

func TestARoundsSessionIsLeftOpen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		opts   cRoundOpts
		change func(w *World)
		reads  int
	}{
		{"closing is off", cRoundOpts{}, func(w *World) { w.Scope.CloseFinished = false }, 0},
		{"text is typed in its box", cRoundOpts{}, func(w *World) { w.Input = "draft" }, 1},
		{"it is busy", cRoundOpts{session: "busy"}, func(*World) {}, 0},
		{"it waits on a prompt", cRoundOpts{session: "waiting"}, func(*World) {}, 0},
		{
			"it was closed before and reopened from History",
			cRoundOpts{launch: []func(launch *myprs.Launch){
				func(launch *myprs.Launch) { launch.ClosedAt = cAt(worldT0 - cMinuteMs) },
			}},
			func(*World) {}, 0,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			test.opts.replies = cAt(worldT0 - cMinuteMs)
			run := closing(t, test.opts)
			run.world.Change(test.change)
			run.after(2 * hourMs)

			bEqual(t, "closes", run.closes(), []string(nil))

			run.world.Change(func(w *World) { bEqual(t, "reads", len(w.InputReads), test.reads) })
		})
	}
}

func TestARoundIsClosedAfterARestartWithNoDashboardOpen(t *testing.T) {
	t.Parallel()

	run := cNewRound(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs), session: "idle"})
	run.world.Change(func(w *World) { w.Clients = false })
	run.after(0)
	run.after(cMinuteMs)
	bEqual(t, "closes", run.closes(), []string{closePid})

	run.world.Change(func(w *World) { bEqual(t, "polls", w.Calls, 0) })
}

func TestARoundThatEndedWhileConnWasDownIsNotClosedOnceReopened(t *testing.T) {
	t.Parallel()

	run := cNewRound(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs)})
	run.after(0)
	run.setStatus("idle")
	run.after(0)
	run.after(2 * hourMs)
	bEqual(t, "closes", run.closes(), []string(nil))
}

func TestARoundWhoseSessionHasNotAppearedYetIsStillClosed(t *testing.T) {
	t.Parallel()

	run := cNewRound(t, cRoundOpts{
		launch: []func(launch *myprs.Launch){
			func(launch *myprs.Launch) { launch.At = worldT0 - cMinuteMs },
		},
		replies: cAt(worldT0),
	})
	run.after(0)
	run.setStatus("idle")
	run.after(0)
	run.after(cMinuteMs)
	bEqual(t, "closes", run.closes(), []string{closePid})
}

func TestASessionOutsideConnsFolderIsLeftOpen(t *testing.T) {
	t.Parallel()

	const elsewhere = "/Users/jane/work/repo"

	run := closing(t, cRoundOpts{
		launch: []func(launch *myprs.Launch){
			func(launch *myprs.Launch) { launch.Worktree = elsewhere },
		},
	})
	run.setSessions(cSession("self-repo-7-2", elsewhere, "idle"))
	run.after(0)
	run.after(2 * hourMs)
	bEqual(t, "closes", run.closes(), []string(nil))
}

func TestAQuitLeavesARunningRoundToBeResumed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		quit       bool
		wantClosed bool
	}{
		{"its session ended by itself", false, true},
		{"the quit stopped its session", true, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			ctx, quit := context.WithCancel(t.Context())
			defer quit()

			file := filepath.Join(t.TempDir(), "myprs.json")
			cSeed(t, file, cRoundOpts{})
			world := newWorld(t, pr(cHead("new")))
			bSessions(world, cSession("self-repo-7-2", cCloneWorktree, "busy"))
			tab := myprs.New(ctx, world.Deps(file))
			tick(tab)
			tab.Tick()

			if test.quit {
				quit()
			}

			bSessions(world)
			tab.Tick()
			tab.Settle()

			_, resumable := myprs.LaunchedIn(myprs.LoadFile(file), cCloneWorktree,
				"self-repo-7-2")
			bEqual(t, "resumable", resumable, !test.wantClosed)
		})
	}
}

func TestAClosedRoundThatPushedNothingNeverAsks(t *testing.T) {
	t.Parallel()

	run := closing(t, cRoundOpts{
		pull: []func(pull *myprs.PR){cHead("old")}, replies: cAt(worldT0 - cMinuteMs),
	})
	run.after(cMinuteMs)
	bEqual(t, "closes", run.closes(), []string{closePid})

	run.poll(0)
	bEqual(t, "armed", run.saved()[0].Armed, false)

	run.setPR(pr(cHead("pushed-by-hand")))
	run.poll(2 * cMinuteMs)
	bEqual(t, "asks", len(run.asks()), 0)
}

func TestAClosedRoundsPRCanBeReviewedAgain(t *testing.T) {
	t.Parallel()

	run := closing(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs)})
	bEqual(t, "before", bRow(t, run.myPrs).CanStart, false)
	run.after(cMinuteMs)
	run.poll(0)
	bEqual(t, "after", bRow(t, run.myPrs).CanStart, true)
}

func TestARefusedCloseIsTriedAgainLater(t *testing.T) {
	t.Parallel()

	run := closing(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs)})
	run.world.Change(func(w *World) { w.CloseCode = 409 })
	run.after(cMinuteMs)
	run.after(1000)
	bEqual(t, "closes at once", len(run.closes()), 1)

	run.world.Change(func(w *World) { w.CloseCode = 200 })
	run.after(30_000)
	bEqual(t, "closes later", len(run.closes()), 2)
}

func TestARoundClosedByHandIsNotClosedOnceReopened(t *testing.T) {
	t.Parallel()

	run := closing(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs), session: "busy"})
	run.setSessions()
	run.after(1000)
	run.setStatus("idle")
	run.after(1000)
	run.after(2 * hourMs)
	bEqual(t, "closes", run.closes(), []string(nil))
}

func TestAClosedRoundStillAsksAndDrafts(t *testing.T) {
	t.Parallel()

	run := closing(t, cRoundOpts{replies: cAt(worldT0 - cMinuteMs)})
	run.world.Change(func(w *World) { w.Asks = nil })
	run.after(cMinuteMs)
	bEqual(t, "closes", run.closes(), []string{closePid})

	run.poll(cMinuteMs)
	bEqual(t, "asks", len(run.asks()), 1)

	run.setPR(pr(cHead("new"), cReviewed("new")))
	run.poll(cMinuteMs)
	bEqual(t, "drafts", len(run.drafts()), 1)
}
