package reviews_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
)

const bAppearMin = 5

func launchedInStore(run *bHarness) bool {
	launch := run.launch()
	if launch.SessionID == nil {
		return false
	}

	file := reviews.LoadFile(run.fakes.file)
	_, found := reviews.LaunchedIn(file, launch.Worktree, launch.Name, *launch.SessionID)

	return found
}

func (run *bHarness) relaunch() {
	run.fakes.with(func(fakes *world) {
		fakes.sessions = nil
		fakes.resuming = true
	})
}

func (run *bHarness) settle(minutes float64, back bool) {
	run.fakes.with(func(fakes *world) {
		fakes.resuming = false
		fakes.settledAt = worldT0 + minutes*minuteMs

		if back {
			fakes.sessions = []sessions.LiveSession{bMine(fakes.dir, bPR, nil)}
		}
	})
}

func TestBAResumedReviewStaysOpenAcrossRelaunches(t *testing.T) {
	t.Parallel()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	run.at(1)

	for relaunch, minutes := range []float64{2, 20} {
		run.relaunch()
		run.at(minutes)
		run.settle(minutes+0.1, false)
		run.at(minutes + 0.15)
		run.settle(minutes+0.1, true)
		run.at(minutes + 0.3)

		if !launchedInStore(run) {
			t.Fatalf("relaunch %d: the resumed review's launch was closed", relaunch+1)
		}
	}
}

func TestBASessionNotBackAfterTheLaunchSettledIsClosed(t *testing.T) {
	t.Parallel()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	run.at(1)
	run.relaunch()
	run.at(2)
	run.settle(2, false)
	run.at(3)
	bOpen(t, "within the time to appear", run.launch())
	run.at(2 + bAppearMin)
	bClosedAtMin(t, run.launch(), 2+bAppearMin)
}

func TestBNoSecondReviewWhileTheLaunchMayResumeOne(t *testing.T) {
	t.Parallel()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	run.at(1)
	run.relaunch()
	run.at(2)

	reply := run.start(bModel)
	if reply.Code != 409 {
		t.Errorf("REVIEW answered %d %s while the launch resumed, want 409", reply.Code,
			reply.Body)
	}

	run.settle(2.1, false)
	run.at(3)

	reply = run.start(bModel)
	if reply.Code != 409 {
		t.Errorf("REVIEW answered %d %s before the review could appear, want 409", reply.Code,
			reply.Body)
	}
}

func TestBAClosedReviewIsNotHeldWhileTheLaunchResumes(t *testing.T) {
	t.Parallel()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	run.at(1)
	run.fakes.with(func(fakes *world) { fakes.sessions = nil })
	run.at(2)
	bClosedAtMin(t, run.launch(), 2)
	run.relaunch()
	run.at(3)

	reply := run.start(bModel)
	if reply.Code != 200 {
		t.Errorf("REVIEW answered %d %s, want a new review", reply.Code, reply.Body)
	}
}
