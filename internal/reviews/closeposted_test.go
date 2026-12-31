package reviews_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
)

func postDraft(t *testing.T, run *bHarness) {
	t.Helper()

	launch := run.launch()

	reply := pPost(t, run.tab, pPostBodyAt(keyOf(run.number), launch.At, launch.Draft.FileAt,
		"[0]", reviews.VerdictComment))
	if reply.Code != 200 {
		t.Fatalf("the post answered %d %s", reply.Code, reply.Body)
	}
}

func setStatus(run *bHarness, status string) {
	run.fakes.with(func(fakes *world) { fakes.sessions[0].Status = status })
}

func TestPostingClosesTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		after       func(run *bHarness)
		closedAt    float64
		stillOpenAt float64
	}{
		{"idle when posted: at once", func(*bHarness) {}, 4, 3},
		{
			"text typed in the box: once it is cleared", func(run *bHarness) {
				run.fakes.with(func(fakes *world) { fakes.inputState = "draft" })
				run.at(4)
				run.fakes.with(func(fakes *world) { fakes.inputState = reviews.InputEmpty })
			}, 5, 4,
		},
		{
			"worked on after the post: after the usual wait", func(run *bHarness) {
				setStatus(run, "busy")
				run.at(4)
				setStatus(run, "idle")
				run.at(5)
			}, 5 + bAfterMin, 5 + bAfterMin - 1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
			dStore(run, 1)
			run.at(3)
			postDraft(t, run)
			test.after(run)

			if test.stillOpenAt > 3 {
				run.at(test.stillOpenAt)
			}

			bOpen(t, "before", run.launch())
			run.at(test.closedAt)
			bClosedAtMin(t, run.launch(), test.closedAt)
		})
	}
}

func TestNothingIsClosedWithClosingOff(t *testing.T) {
	t.Parallel()

	run := bLaunched(t, bLaunchOpts{number: 0, sessions: nil})
	off := settingsOf(settingsOpts{})
	off.Sessions.CloseFinished = false
	run.fakes.setSettings(off)

	dStore(run, 1)
	run.at(3)
	postDraft(t, run)
	run.at(4)
	run.at(bCapMin + 30)
	bSame(t, "closes", bCloses(run.fakes), []string{})
	bOpen(t, "off", run.launch())

	run.fakes.with(func(fakes *world) { fakes.sessions = []sessions.LiveSession{} })
	run.at(bCapMin + 31)
	bClosed(t, "a session that ended by itself", run.launch())
}
