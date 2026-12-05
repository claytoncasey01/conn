package reviews_test

import (
	"fmt"
	"strings"
	"testing"

	recorded "github.com/claytoncasey01/conn/internal/answers"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
)

func aPinAndEnd(t *testing.T, tab *reviews.Reviews, fakes *world, seenAt, goneAt float64) {
	t.Helper()

	fakes.with(func(fakes *world) {
		fakes.now = seenAt
		fakes.sessions = []sessions.LiveSession{
			aSession(aName7, worktreeOf(fakes.dir, worldRepo, 7), "idle", "s-1", 501),
		}
	})
	aOnce(tab)
	aEqual(t, "pinned", aText(aLaunches(t, fakes)[0].SessionID), "s-1")

	fakes.with(func(fakes *world) {
		fakes.sessions = nil
		fakes.now = goneAt
	})
	aOnce(tab)

	if aLaunches(t, fakes)[0].ClosedAt == nil {
		t.Error("the launch is not closed")
	}
}

func TestEndedPinnedLaunchNoLongerBlocks(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	aStart(t, tab, worldRepo, "7", aSonnet)
	aPinAndEnd(t, tab, fakes, worldT0+60_000, worldT0+61_000)
	aEqual(t, "start", aBody(aStart(t, tab, worldRepo, "7", aSonnet)), aOKName2)
}

func TestPinnedLaunchEndedEarlyBlocksForThirtySeconds(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	aStart(t, tab, worldRepo, "7", aSonnet)
	aPinAndEnd(t, tab, fakes, worldT0+10_000, worldT0+11_000)

	fakes.with(func(fakes *world) { fakes.now = worldT0 + 29_000 })

	early := aStart(t, tab, worldRepo, "7", aOpus)
	aEqual(t, "early", early.Code, 409)

	if !strings.Contains(aField(early, "error"), "just started") {
		t.Errorf("error %q", aField(early, "error"))
	}

	aEqual(t, "launches", aLaunchCount(fakes), 1)

	fakes.with(func(fakes *world) { fakes.now = worldT0 + 31_000 })
	aEqual(t, "later", aBody(aStart(t, tab, worldRepo, "7", aOpus)), aOKName2)
	aEqual(t, "launches after", aLaunchCount(fakes), 2)
}

type aStarted struct {
	reply reviews.Reply
	err   error
}

func TestTwoClicksAtOnceLaunchOnce(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	held := newGate()

	fakes.with(func(fakes *world) {
		fakes.launchResult = func(opts reviews.LaunchOpts) reviews.LaunchResult {
			held.pass()

			return reviews.LaunchResult{
				OK: true, Worktree: worktreeOf(fakes.dir, opts.Repo, opts.Number), Error: "",
				ManualCommand: "",
			}
		}
	})

	first := make(chan aStarted, 1)

	go func() {
		reply, err := tab.Start(t.Context(), worldRepo, "7", aSonnet, nil)
		first <- aStarted{reply: reply, err: err}
	}()

	held.reached(t)
	aEqual(t, "second", aStart(t, tab, worldRepo, "7", aSonnet).Code, 409)
	held.open()

	answer := <-first
	if answer.err != nil {
		t.Fatal(answer.err)
	}

	aEqual(t, "first", answer.reply.Code, 200)
	aEqual(t, "launches", aLaunchCount(fakes), 1)
}

func TestSuccessfulStartLaunchesAndSaves(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{open: []*reviews.PR{prOf(func(pr *reviews.PR) {
		pr.Requested, pr.BaseRef, pr.HeadSha = []string{worldMe}, "staging", "c0ffee1"
	})}})
	bumps := fakes.snapshotCalls().bump
	reply := aStart(t, tab, worldRepo, "7", aOpus)

	aEqual(t, "code", reply.Code, 200)
	aEqual(t, "body", aBody(reply), aOKName)
	fakes.with(func(fakes *world) {
		aEqual(t, "launches", fakes.launches, []reviews.LaunchOpts{{
			Repo: worldRepo, Number: 7, BaseRef: "staging", Model: aOpus,
			Advisor: "claude-code", Name: aName7, RepoPath: aClone, DataDir: "",
			ReReviewSha: nil,
		}})
	})
	aEqual(t, "saved", aLaunches(t, fakes), []*reviews.Launch{{
		At: worldT0, Model: aOpus, Name: aName7, HeadSha: "c0ffee1",
		Worktree: worktreeOf(fakes.dir, worldRepo, 7), SessionID: nil, ClosedAt: nil, Clone: aClone,
	}})

	if fakes.snapshotCalls().bump <= bumps {
		t.Error("no bump")
	}

	aEqual(t, "row launches", view(t, tab).Rows[0].Launches, 1)
}

func aLaunchOK(fakes *world) func(opts reviews.LaunchOpts) reviews.LaunchResult {
	return func(opts reviews.LaunchOpts) reviews.LaunchResult {
		return reviews.LaunchResult{
			OK: true, Worktree: worktreeOf(fakes.dir, opts.Repo, opts.Number), Error: "",
			ManualCommand: "",
		}
	}
}

func TestAReviewAnswersTheNoteOfWhereItOpened(t *testing.T) {
	t.Parallel()

	for _, each := range recorded.Load(t, "sessions/startnote.json", "reviews") {
		note := recorded.String(t, each, 0)

		t.Run(note, func(t *testing.T) {
			t.Parallel()

			tab, fakes := aReady(t, setupOpts{})

			fakes.with(func(fakes *world) {
				fakes.launchResult = func(opts reviews.LaunchOpts) reviews.LaunchResult {
					return reviews.LaunchResult{
						OK: true, Worktree: worktreeOf(fakes.dir, opts.Repo, opts.Number),
						Error: "", ManualCommand: "", Note: note,
					}
				}
			})

			recorded.Check(t, each, aStart(t, tab, worldRepo, "7", aSonnet).Body)
		})
	}
}

func aLaunchFails(why, manual string) func(reviews.LaunchOpts) reviews.LaunchResult {
	return func(reviews.LaunchOpts) reviews.LaunchResult {
		return reviews.LaunchResult{OK: false, Worktree: "", Error: why, ManualCommand: manual}
	}
}

func TestCmuxFailureAnswersTheCommandToPaste(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	manual := "cd /w && claude --name pr-7"

	fakes.with(func(fakes *world) {
		fakes.launchResult = aLaunchFails("cmux is not running", manual)
	})

	reply := aStart(t, tab, worldRepo, "7", aSonnet)
	aEqual(t, "code", reply.Code, 200)
	aEqual(t, "body", aBody(reply),
		`{"ok":false,"error":"cmux is not running","manualCommand":"`+manual+`"}`)
	aEqual(t, "saved", len(aLaunches(t, fakes)), 0)
	aEqual(t, "row launches", view(t, tab).Rows[0].Launches, 0)

	fakes.with(func(fakes *world) { fakes.launchResult = aLaunchOK(fakes) })
	aEqual(t, "again", aStart(t, tab, worldRepo, "7", aSonnet).Code, 200)
	aEqual(t, "launches", aLaunchCount(fakes), 2)
}

func TestAReviewOpenedAsACommandIsRecorded(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	manual := "cd /w && claude --name pr-7"

	fakes.with(func(fakes *world) {
		fakes.launchResult = func(opts reviews.LaunchOpts) reviews.LaunchResult {
			return reviews.LaunchResult{
				OK: false, Worktree: worktreeOf(fakes.dir, opts.Repo, opts.Number),
				Error: "sessions open as a command", ManualCommand: manual,
			}
		}
	})

	reply := aStart(t, tab, worldRepo, "7", aSonnet)
	aEqual(t, "code", reply.Code, 200)
	aEqual(t, "body", aBody(reply),
		`{"ok":false,"error":"sessions open as a command","manualCommand":"`+manual+`"}`)
	saved := aLaunches(t, fakes)
	aEqual(t, "saved", len(saved), 1)

	if len(saved) == 1 {
		aEqual(t, "worktree", saved[0].Worktree, worktreeOf(fakes.dir, worldRepo, 7))
		aEqual(t, "name", saved[0].Name, aName7)
	}

	aEqual(t, "row launches", view(t, tab).Rows[0].Launches, 1)

	fakes.with(func(fakes *world) { fakes.now = worldT0 + 31_000 })
	aEqual(t, "while it may appear", aStart(t, tab, worldRepo, "7", aSonnet).Code, 409)

	fakes.with(func(fakes *world) {
		fakes.now = worldT0 + 6*60_000
		fakes.launchResult = aLaunchOK(fakes)
	})
	aEqual(t, "the next round", aBody(aStart(t, tab, worldRepo, "7", aSonnet)), aOKName2)
}

func TestAReviewLaunchedByHandRetiresNoEarlierLaunch(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	fakes.with(func(fakes *world) { fakes.launchResult = aLaunchOK(fakes) })
	aEqual(t, "first", aStart(t, tab, worldRepo, "7", aSonnet).Code, 200)

	fakes.with(func(fakes *world) {
		fakes.now = worldT0 + 6*60_000
		fakes.launchResult = func(opts reviews.LaunchOpts) reviews.LaunchResult {
			return reviews.LaunchResult{
				OK: false, Worktree: worktreeOf(fakes.dir, opts.Repo, opts.Number),
				Error: "sessions open as a command", ManualCommand: "cd /w && claude",
			}
		}
	})
	aEqual(t, "by hand", aStart(t, tab, worldRepo, "7", aSonnet).Code, 200)

	saved := aLaunches(t, fakes)
	aEqual(t, "launches", len(saved), 2)

	if saved[0].ClosedAt != nil {
		t.Error("the earlier launch was retired by a launch nothing started")
	}
}

func aPanicked(call func()) string {
	found := ""

	func() {
		defer func() {
			if value := recover(); value != nil {
				found = fmt.Sprint(value)
			}
		}()

		call()
	}()

	return found
}

func TestFailedOrThrowingLaunchLeavesStartFree(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})

	fakes.with(func(fakes *world) {
		fakes.launchResult = aLaunchFails("fatal: could not read from remote", "")
	})
	aEqual(t, "git failure", aBody(aStart(t, tab, worldRepo, "7", aSonnet)),
		`{"ok":false,"error":"fatal: could not read from remote"}`)

	fakes.with(func(fakes *world) {
		fakes.launchResult = func(reviews.LaunchOpts) reviews.LaunchResult { panic("boom") }
	})

	thrown := aPanicked(func() {
		_, _ = tab.Start(t.Context(), worldRepo, "7", aSonnet, nil)
	})
	aEqual(t, "thrown", thrown, "boom")
	aEqual(t, "saved", len(aLaunches(t, fakes)), 0)

	fakes.with(func(fakes *world) { fakes.launchResult = aLaunchOK(fakes) })

	again := aStart(t, tab, worldRepo, "7", aSonnet)
	aEqual(t, "start after a throw", again.Code, 200)
	aEqual(t, "start after a throw (body)", aBody(again), aOKName)
}

func TestReviewClosesOutAnEarlierOpenLaunch(t *testing.T) {
	t.Parallel()

	tab, fakes := aReady(t, setupOpts{})
	aStart(t, tab, worldRepo, "7", aSonnet)
	fakes.advance(5 * minuteMs)
	aStart(t, tab, worldRepo, "7", aSonnet)

	saved := aLaunches(t, fakes)
	aEqual(t, "launches", len(saved), 2)

	if saved[0].ClosedAt == nil {
		t.Fatal("the first launch is open")
	}

	aEqual(t, "first closed", *saved[0].ClosedAt, fakes.clock())
	aEqual(t, "second open", saved[1].ClosedAt, (*float64)(nil))
	fakes.with(func(fakes *world) { aEqual(t, "closes", len(fakes.closeCalls), 0) })
}
