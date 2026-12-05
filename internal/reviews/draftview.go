package reviews

import "slices"

// FindingView is a finding with where it lands on the diff.
type FindingView struct {
	Finding

	Inline *bool `json:"inline"`
}

// DraftView is a launch's draft as the row shows it.
type DraftView struct {
	LaunchAt  float64       `json:"launchAt"`
	FileAt    float64       `json:"fileAt"`
	Commit    string        `json:"commit"`
	HeadMoved bool          `json:"headMoved"`
	Summary   string        `json:"summary"`
	Verdict   Verdict       `json:"verdict"`
	Findings  []FindingView `json:"findings"`
	Dropped   int           `json:"dropped"`
	PostedAt  *float64      `json:"postedAt"`
	URL       *string       `json:"url"`
	Problems  []string      `json:"problems"`
}

func draftLaunch(tracking *Entry) *Launch {
	for _, launch := range slices.Backward(tracking.Launches) {
		if launch.Draft != nil || len(launch.DraftProblem) > 0 {
			return launch
		}
	}

	return nil
}

func waitsForPost(tracking *Entry) bool {
	launch := draftLaunch(tracking)
	if launch == nil {
		return false
	}

	if !liveDraft(launch) {
		return false
	}

	return !posted(launch)
}

func draftViewOf(tracking *Entry, pull *PR) *DraftView {
	launch := draftLaunch(tracking)
	if launch == nil {
		return nil
	}

	view := &DraftView{
		LaunchAt: launch.At, FileAt: 0, Commit: "", HeadMoved: false, Summary: "", Verdict: "",
		Findings: []FindingView{}, Dropped: 0, PostedAt: nil, URL: nil,
		Problems: append([]string{}, launch.DraftProblem...),
	}

	if liveDraft(launch) {
		fillDraft(view, launch.Draft, pull)

		return view
	}

	if len(view.Problems) == 0 {
		return nil
	}

	return view
}

func fillDraft(view *DraftView, stored *StoredDraft, pull *PR) {
	view.FileAt = stored.FileAt
	view.Commit, view.Summary, view.Verdict = stored.Commit, stored.Summary, stored.Verdict
	view.Dropped, view.PostedAt, view.URL = stored.Dropped, stored.PostedAt, stored.URL
	view.HeadMoved = stored.Commit != "" && pull.Ended == nil && stored.Commit != pull.HeadSha

	for index, finding := range stored.Findings {
		var inline *bool

		if index < len(stored.Inline) {
			placed := stored.Inline[index]
			inline = &placed
		}

		view.Findings = append(view.Findings, FindingView{Finding: finding, Inline: inline})
	}
}
