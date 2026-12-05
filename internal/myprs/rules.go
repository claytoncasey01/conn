package myprs

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

const (
	// MaxRowThreads is the most threads that go to the page for one PR.
	MaxRowThreads = 100
	maxErrorUnits = 300
	// AskGapMs is the least time between two asks and how long a session must be quiet.
	AskGapMs = 60_000
	// MaxAskTries is the most Greptile asks per head, the first included.
	MaxAskTries = 3
	// AskSkewMs is how far a comment's time may be off the try's.
	AskSkewMs = 2 * 60_000
	// DraftRetryMs is how soon a failed Slack draft is tried again for the same head.
	DraftRetryMs = 15 * 60_000
	// MaxDraftTries is the most draft attempts per head, the first included.
	MaxDraftTries = 3
)

// RowProposal is a thread's proposed reply as the page shows it.
type RowProposal struct {
	Text  string  `json:"text"`
	State string  `json:"state"`
	Error *string `json:"error"`
}

// RowThread is an unresolved thread as the page shows it.
type RowThread struct {
	ID       string       `json:"id"`
	By       string       `json:"by"`
	Path     *string      `json:"path"`
	Line     *float64     `json:"line"`
	Text     string       `json:"text"`
	Outdated bool         `json:"outdated"`
	Proposal *RowProposal `json:"proposal"`
}

// RowThreads are the unresolved threads of a PR with the reply proposed for each.
func RowThreads(pull *PR, proposals []*Proposal) []RowThread {
	byID := map[string]*Proposal{}
	for _, proposal := range proposals {
		byID[proposal.ThreadID] = proposal
	}

	open := []Thread{}

	for _, thread := range pull.Threads {
		if !thread.Resolved {
			open = append(open, thread)
		}
	}

	slices.SortStableFunc(open, compareThreads)

	shown := open[:min(len(open), MaxRowThreads)]
	out := make([]RowThread, 0, len(shown))

	for _, thread := range shown {
		out = append(out, rowThread(thread, byID[thread.ID]))
	}

	return out
}

func compareThreads(left, right Thread) int {
	if order := cmp.Compare(boolNumber(left.Outdated), boolNumber(right.Outdated)); order != 0 {
		return order
	}

	if order := cmp.Compare(left.At, right.At); order != 0 {
		return order
	}

	return js.CompareUTF16(left.ID, right.ID)
}

func boolNumber(value bool) int {
	if value {
		return 1
	}

	return 0
}

func rowThread(thread Thread, proposal *Proposal) RowThread {
	var path *string

	if thread.Path != nil {
		cleaned := Clean(*thread.Path, MaxTextUnits)
		path = &cleaned
	}

	row := RowThread{
		ID: thread.ID, By: Clean(thread.By, MaxTextUnits), Path: path, Line: thread.Line,
		Text: Clean(thread.Text, MaxTextUnits), Outdated: thread.Outdated, Proposal: nil,
	}

	if proposal != nil {
		var why *string

		if proposal.Error != nil {
			cleaned := Clean(*proposal.Error, maxErrorUnits)
			why = &cleaned
		}

		row.Proposal = &RowProposal{
			Text: CleanMultiline(proposal.Text, noCut), State: proposal.State, Error: why,
		}
	}

	return row
}

// Counts are a PR's unresolved threads: open ones by who started them, and outdated.
type Counts struct {
	OpenBot   int `json:"openBot"`
	OpenHuman int `json:"openHuman"`
	Outdated  int `json:"outdated"`
}

// ThreadCounts are the open threads split by who started them.
func ThreadCounts(pull *PR, bots []string) Counts {
	out := Counts{OpenBot: 0, OpenHuman: 0, Outdated: 0}

	for _, thread := range pull.Threads {
		switch {
		case thread.Resolved:
		case thread.Outdated:
			out.Outdated++
		case slices.Contains(bots, thread.By):
			out.OpenBot++
		default:
			out.OpenHuman++
		}
	}

	return out
}

// BotReviewed is whether bot reviewed the head: time counts from the ask, not the commit.
func BotReviewed(pull *PR, bot string, since float64) bool {
	for _, review := range pull.Reviews {
		if review.By == bot {
			if review.Sha == pull.HeadSha {
				return true
			}
		}
	}

	for _, comment := range pull.Comments {
		if comment.By != bot {
			continue
		}

		edited := 0.0
		if comment.EditedAt != nil {
			edited = *comment.EditedAt
		}

		if math.Max(comment.At, edited) >= since {
			return true
		}
	}

	return false
}

// ProtectedHead is why the PR's branch is protected, or "" when a round may push to it.
func ProtectedHead(pull *PR, heads []string) string {
	ref := pull.HeadRef
	why := "a self-review pushes its fixes straight onto the PR's branch, so it only runs on a " +
		"feature branch"

	if pull.DefaultBranch != nil {
		if ref == *pull.DefaultBranch {
			return "its branch " + ref + " is the repo's default branch: " + why
		}
	}

	for _, head := range heads {
		if headMatches(ref, head) {
			return "its branch " + ref + " is a long-lived branch (" + head + "): " + why
		}
	}

	return ""
}

func headMatches(ref, head string) bool {
	if prefix, wild := strings.CutSuffix(head, "*"); wild {
		return strings.HasPrefix(ref, prefix)
	}

	return ref == head
}

// RoundFacts are what the poller knows of a launch's session.
type RoundFacts struct {
	Launch         *Launch
	SessionGone    bool
	SessionIdle    bool
	SessionWaiting bool
	QuietMs        float64
	RepliesAt      *float64
}

// RoundOver is whether a launch's round is over; the replies file is the signal.
func RoundOver(facts RoundFacts) bool {
	if facts.SessionGone {
		return true
	}

	if facts.RepliesAt == nil {
		return false
	}

	for _, ok := range []bool{
		*facts.RepliesAt > facts.Launch.At, facts.SessionIdle, !facts.SessionWaiting,
		facts.QuietMs >= AskGapMs,
	} {
		if !ok {
			return false
		}
	}

	return true
}

// AskFacts are RoundFacts with the PR, the last ask and the time.
type AskFacts struct {
	RoundFacts

	PR        *PR
	LastAskAt float64
	Now       float64
}

// AskDue is whether the Greptile review is to be asked for now.
func AskDue(facts AskFacts) bool {
	launch := facts.Launch
	pull := facts.PR

	if !launch.Armed {
		return false
	}

	if pull.Draft {
		return false
	}

	if pull.HeadSha == launch.HeadSha {
		return false
	}

	if launch.AskedSha != nil {
		if pull.HeadSha == *launch.AskedSha {
			return false
		}
	}

	if facts.Now-facts.LastAskAt < AskGapMs {
		return false
	}

	return RoundOver(facts.RoundFacts)
}

// AskedLaunch is the launch whose ask decides the status and the draft for head.
func AskedLaunch(launches []*Launch, head string) *Launch {
	for index, launch := range slices.Backward(launches) {
		if launch.AskedSha != nil {
			if *launch.AskedSha == head {
				return launch
			}

			return nil
		}

		if launch.Armed {
			if index == len(launches)-1 {
				return nil
			}
		}
	}

	return nil
}

// ReadyFor is whether the PR is ready for a Slack draft.
func ReadyFor(pull *PR, launch *Launch, bots []string, greptile string) bool {
	if launch == nil {
		return false
	}

	if launch.AskedAt == nil {
		return false
	}

	if launch.AskedSha == nil {
		return false
	}

	if *launch.AskedSha != pull.HeadSha {
		return false
	}

	if pull.Draft {
		return false
	}

	if pull.Partial {
		return false
	}

	if !BotReviewed(pull, greptile, *launch.AskedAt) {
		return false
	}

	return ThreadCounts(pull, bots).OpenBot == 0
}
