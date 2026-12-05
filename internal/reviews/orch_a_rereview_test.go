package reviews_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/reviews"
)

func aReviewedOn(commit, state string, requested bool) *reviews.PR {
	return prOf(func(pr *reviews.PR) {
		if requested {
			pr.Requested = []string{worldMe}
		}

		pr.Reviews = []reviews.Review{myReview(func(review *reviews.Review) {
			review.Commit = commit
			if state != "" {
				review.State = state
			}
		})}
	})
}

func aReReview(t *testing.T, fakes *world, nth int) string {
	t.Helper()

	var sha *string

	fakes.with(func(fakes *world) {
		if nth >= len(fakes.launches) {
			t.Fatalf("no launch %d", nth)
		}

		sha = fakes.launches[nth].ReReviewSha
	})

	return aText(sha)
}

type aReReviewCase struct {
	name  string
	open  *reviews.PR
	later *reviews.PR
	state string
	want  string
}

func aReReviewCases() []aReReviewCase {
	return []aReReviewCase{
		{
			name: "asked again", open: aReviewedOn("abc1234", "", true), later: nil,
			state: "rereview", want: "abc1234",
		},
		{
			name: "pending", open: aReviewedOn("abc1234", "PENDING", true), later: nil, state: "",
			want: "<nil>",
		},
		{
			name: "launched before", open: aReviewedOn("def5678", "", true),
			later: aReviewedOn("def5678", "", false), state: "", want: "def5678",
		},
		{name: "no review", open: nil, later: aRequested(7), state: "", want: "<nil>"},
		{
			name: "not a sha", open: aReviewedOn("not a sha; rm -rf", "", true), later: nil,
			state: "", want: "<nil>",
		},
	}
}

func TestReReviewPassesTheLastReviewedCommit(t *testing.T) {
	t.Parallel()

	for _, tt := range aReReviewCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			aReReviewRun(t, tt)
		})
	}
}

func aReReviewRun(t *testing.T, tt aReReviewCase) {
	t.Helper()

	opts := setupOpts{}
	if tt.open != nil {
		opts.open = []*reviews.PR{tt.open}
	}

	tab, fakes := aReady(t, opts)

	if tt.state != "" {
		aEqual(t, "state", view(t, tab).Rows[0].State, tt.state)
	}

	aStart(t, tab, worldRepo, "7", aSonnet)

	if tt.later == nil {
		aEqual(t, "re-review", aReReview(t, fakes, 0), tt.want)

		return
	}

	fakes.with(func(fakes *world) {
		fakes.now += 5 * minuteMs
		fakes.open = []*reviews.PR{tt.later}
	})
	aStart(t, tab, worldRepo, "7", aSonnet)
	aEqual(t, "re-review", aReReview(t, fakes, 1), tt.want)
	fakes.with(func(fakes *world) { aEqual(t, "name", fakes.launches[1].Name, aName7b) })
}
