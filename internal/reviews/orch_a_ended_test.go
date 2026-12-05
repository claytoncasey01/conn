package reviews_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/reviews"
)

func aPoll(tab *reviews.Reviews, fakes *world) {
	fakes.advance(pollMs)
	tickAndSettle(tab)
}

func TestPRLeavingSearchesIsReadByNumber(t *testing.T) {
	t.Parallel()

	t.Run("not tracked", func(t *testing.T) {
		t.Parallel()

		tab, fakes := setup(t, setupOpts{noClient: true})

		tickAndSettle(tab)
		fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{} })
		aPoll(tab, fakes)
		aEqual(t, "reads of ended PRs", fakes.snapshotCalls().ended, []int64{7})
		aEqual(t, "a PR nothing tracked beyond a GitHub request is not kept",
			len(view(t, tab).Rows), 0)
	})

	t.Run("reviewed", func(t *testing.T) {
		t.Parallel()

		tab, fakes := setup(t, setupOpts{noClient: true, open: []*reviews.PR{aReviewedPR()}})

		tickAndSettle(tab)
		fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{} })
		aPoll(tab, fakes)
		aPoll(tab, fakes)
		aEqual(t, "reads of ended PRs", fakes.snapshotCalls().ended, []int64{7})
		aEqual(t, "rows", aStates(view(t, tab).Rows), []string{"7 done merged"})

		fakes.advance(25 * hourMs)
		aEqual(t, "rows a day on", len(view(t, tab).Rows), 0)
		aEqual(t, "reads a day on", fakes.snapshotCalls().ended, []int64{7})
	})
}

func TestFailedReadByNumberIsTriedAgain(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true, open: []*reviews.PR{aReviewedPR()}})

	tickAndSettle(tab)
	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{}
		fakes.endedFailures = 1
	})
	aPoll(tab, fakes)
	aEqual(t, "rows", aStates(view(t, tab).Rows), []string{"7 rereview <nil>"})

	if !strings.Contains(aText(view(t, tab).Error), "hiccup") {
		t.Errorf("error %q", aText(view(t, tab).Error))
	}

	aPoll(tab, fakes)
	aEqual(t, "rows after", aStates(view(t, tab).Rows), []string{"7 done merged"})
	aEqual(t, "reads", fakes.snapshotCalls().ended, []int64{7, 7})
	aPoll(tab, fakes)
	aEqual(t, "not looked up again once it answered", fakes.snapshotCalls().ended, []int64{7, 7})
}

func TestPRBackOnOpenListIsOpenAgain(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true, open: []*reviews.PR{aReviewedPR()}})

	tickAndSettle(tab)
	fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{} })
	aPoll(tab, fakes)
	fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{aReviewedPR()} })
	aPoll(tab, fakes)
	aEqual(t, "rows", aStates(view(t, tab).Rows), []string{"7 rereview <nil>"})
}

func TestPRNoLongerRequestingMeIsReadByNumber(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true})

	tickAndSettle(tab)
	aEqual(t, "state", view(t, tab).Rows[0].State, "new")

	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{prOf(func(pr *reviews.PR) {
			pr.Reviews = []reviews.Review{myReview(func(review *reviews.Review) {
				review.SubmittedAt = worldT0
			})}
		})}
	})
	aPoll(tab, fakes)
	aEqual(t, "reads", fakes.snapshotCalls().fetch, [][]string{{keyOf(7)}})
	aEqual(t, "rows", aStates(view(t, tab).Rows), []string{"7 waiting <nil>"})

	fakes.with(func(fakes *world) { fakes.open = []*reviews.PR{} })
	aPoll(tab, fakes)
	aEqual(t, "rows merged", aStates(view(t, tab).Rows), []string{"7 done merged"})

	reads := len(fakes.snapshotCalls().fetch)
	aPoll(tab, fakes)
	aEqual(t, "reads after", len(fakes.snapshotCalls().fetch), reads)
}

func TestPRGitHubNoLongerHasIsGone(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true})

	tickAndSettle(tab)
	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{}
		fakes.gone[keyOf(7)] = true
	})
	aPoll(tab, fakes)
	aEqual(t, "rows", len(view(t, tab).Rows), 0)

	ended := aEntry(t, fakes, keyOf(7)).Ended
	if ended == nil {
		t.Fatal("not ended")
	}

	aEqual(t, "how", ended.How, "gone")

	reads := len(fakes.snapshotCalls().fetch)
	aPoll(tab, fakes)
	aEqual(t, "reads after", len(fakes.snapshotCalls().fetch), reads)
}

func TestFailedReadByNumberKeepsWhatWasKnown(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true})

	tickAndSettle(tab)
	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{aNumbered(7)}
		fakes.readFails[keyOf(7)] = true
	})
	aPoll(tab, fakes)
	aEqual(t, "rows", aNumbers(view(t, tab).Rows), []int64{7})
	aEqual(t, "error", aText(view(t, tab).Error), "<nil>")

	fakes.with(func(fakes *world) {
		clear(fakes.readFails)
		fakes.endedFailures = 1
	})
	aPoll(tab, fakes)
	aEqual(t, "rows after", aNumbers(view(t, tab).Rows), []int64{7})

	if !strings.Contains(aText(view(t, tab).Error), "hiccup") {
		t.Errorf("error %q", aText(view(t, tab).Error))
	}

	aPoll(tab, fakes)
	aEqual(t, "error after", aText(view(t, tab).Error), "<nil>")
}

func TestEveryOpenPRSearchesPerPattern(t *testing.T) {
	t.Parallel()

	allow := []string{"acme/*", aTools}
	tab, fakes := setup(t, setupOpts{
		noClient: true,
		open: []*reviews.PR{
			aNumbered(7), prOf(func(pr *reviews.PR) { pr.Number, pr.IsDraft = 8, true }),
			prOf(func(pr *reviews.PR) { pr.Number, pr.Author = 9, worldMe }), aNumbered(3, aTools),
		},
		settings: aSettingsOf(settingsOpts{
			allow: allow, allOpen: true, requested: new(false),
		}),
	})

	fakes.with(func(fakes *world) { fakes.openCapped = true })
	tickAndSettle(tab)
	aEqual(t, "searches", fakes.snapshotCalls().search, [][]string{{
		"is:pr is:open draft:false archived:false -author:@me user:acme",
		"is:pr is:open draft:false archived:false -author:@me repo:jane/tools",
	}})

	shown := view(t, tab)
	tagged := aRowsBy(shown.Rows, func(row *reviews.Row) string {
		return fmt.Sprintf("%s %v", row.Key, row.InChannel)
	})

	aEqual(t, "rows", aSortedStrings(tagged),
		[]string{keyOf(7) + " false", keyOf(3, aTools) + " false"})
	aEqual(t, "capped", shown.Capped, allow)

	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{aNumbered(3, aTools)}
		fakes.endedAs = nil
	})
	aPoll(tab, fakes)
	aEqual(t, "rows after", aSortedKeys(view(t, tab).Rows), []string{keyOf(7), keyOf(3, aTools)})

	fakes.setSettings(settingsOf(settingsOpts{allow: allow}))
	aEqual(t, "capped off", view(t, tab).Capped, []string{})
}

func TestFinishedPRStaysWhileItsLookupIsOut(t *testing.T) {
	t.Parallel()

	tab, fakes := setup(t, setupOpts{noClient: true, open: []*reviews.PR{aReviewedPR()}})

	tickAndSettle(tab)
	aEqual(t, "rows", len(view(t, tab).Rows), 1)

	held := newGate()

	fakes.with(func(fakes *world) {
		fakes.open = []*reviews.PR{}
		fakes.endedGate = held
		fakes.now += pollMs
	})
	tab.Tick()
	held.reached(t)
	aEqual(t, "the lookup is in flight", fakes.snapshotCalls().ended, []int64{7})
	aEqual(t, "still the open row", aStates(view(t, tab).Rows), []string{"7 rereview <nil>"})

	held.open()
	tab.Settle()
	aEqual(t, "rows after", aStates(view(t, tab).Rows), []string{"7 done merged"})
}
