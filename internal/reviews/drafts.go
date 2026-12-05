package reviews

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/claytoncasey01/conn/internal/js"
)

const connFolder = ".conn"

const (
	maxDiffTries = 5
	diffRetryMs  = 60_000
)

const (
	problemNotRead = "the file could not be read"
	problemNotJSON = "the file is not JSON"
)

const bytesPerKiB = 1024

func (r *Reviews) takeDrafts(refs []launchRef) bool {
	if anyOf(r.deps.DraftAt == nil, r.deps.ReadDraft == nil) {
		return false
	}

	changed := false

	for _, ref := range refs {
		if r.takeFile(ref) {
			changed = true
		}

		r.placeAgain(ref)
	}

	return changed
}

func (r *Reviews) takeFile(ref launchRef) bool {
	launch := r.draftLaunch(ref)
	if launch == nil {
		return false
	}

	changed := false

	fileAt := r.deps.DraftAt(launch.Worktree)
	if draftDue(launch, fileAt) {
		if r.draftWaits(ref) {
			return false
		}

		changed = r.takeDraft(ref.key, launch, *fileAt)
	}

	if launch.ClosedAt != nil {
		r.draftLooked[launch] = true
	}

	return changed
}

func (r *Reviews) placeAgain(ref launchRef) {
	if len(ref.entry.Launches) == 0 {
		return
	}

	launch := ref.entry.Launches[len(ref.entry.Launches)-1]
	if !unplaced(launch) {
		return
	}

	if anyOf(r.drafting[launch], r.held(ref.key, launch)) {
		return
	}

	triedAt, tried := r.diffTriedAt[launch]
	if all(tried, r.now()-triedAt < diffRetryMs) {
		return
	}

	pull, readable := r.diffReadable(ref.key)
	if !readable {
		return
	}

	r.placeDraft(ref.key, launch, *launch.Draft, pull)
}

func unplaced(launch *Launch) bool {
	if anyOf(!liveDraft(launch), posted(launch)) {
		return false
	}

	draft := launch.Draft

	return all(len(draft.Findings) > 0, draft.Inline == nil, draft.DiffTries < maxDiffTries)
}

func (r *Reviews) diffReadable(key string) (*PR, bool) {
	current, _ := r.settings()
	pull, known := r.pullOf(key)

	if !all(r.githubOn(&current), known, r.pausedUntil == nil) {
		return nil, false
	}

	return pull, IsSafeRef(pull.BaseRef)
}

func (r *Reviews) draftWaits(ref launchRef) bool {
	current, _ := r.settings()
	if !r.githubOn(&current) {
		return false
	}

	if ref.entry.Ended != nil {
		return false
	}

	_, known := r.pullOf(ref.key)

	return !known
}

func (r *Reviews) draftLaunch(ref launchRef) *Launch {
	if len(ref.entry.Launches) == 0 {
		return nil
	}

	launch := ref.entry.Launches[len(ref.entry.Launches)-1]
	if anyOf(r.draftLooked[launch], r.drafting[launch], r.held(ref.key, launch), posted(launch)) {
		return nil
	}

	if !r.ownsWorktree(ref.key, launch) {
		return nil
	}

	return launch
}

func posted(launch *Launch) bool {
	if launch.Draft == nil {
		return false
	}

	return launch.Draft.PostedAt != nil
}

func draftDue(launch *Launch, fileAt *float64) bool {
	if fileAt == nil {
		return false
	}

	if anyOf(*fileAt <= launch.At, *fileAt <= launch.DraftProblemAt) {
		return false
	}

	if launch.Draft == nil {
		return true
	}

	return *fileAt > launch.Draft.FileAt
}

func (r *Reviews) takeDraft(key string, launch *Launch, fileAt float64) bool {
	content, read := r.deps.ReadDraft(filepath.Join(launch.Worktree, connFolder, DraftFile))

	draft, problems := draftOf(content, read)
	if len(problems) > 0 {
		launch.DraftProblem = problems
		launch.DraftProblemAt = fileAt

		r.save()

		return true
	}

	stored := newStoredDraft(draft, fileAt)

	pull, readable := r.diffReadable(key)
	if !readable {
		r.storeDraft(key, launch, stored)

		return true
	}

	r.placeDraft(key, launch, stored, pull)

	return false
}

func newStoredDraft(draft Draft, fileAt float64) StoredDraft {
	return StoredDraft{
		Draft: draft, Inline: nil, FileAt: fileAt, PostedAt: nil, URL: nil, SetAside: nil,
	}
}

func draftOf(content string, read bool) (Draft, []string) {
	if !read {
		return Draft{}, []string{problemNotRead}
	}

	if len(content) > MaxDraftFileBytes {
		return Draft{}, []string{
			"the file is over " + strconv.Itoa(MaxDraftFileBytes/bytesPerKiB) + " KiB",
		}
	}

	parsed, err := js.Parse([]byte(content))
	if err != nil {
		return Draft{}, []string{problemNotJSON}
	}

	return AcceptDraft(parsed)
}

func (r *Reviews) placeDraft(key string, launch *Launch, draft StoredDraft, pull *PR) {
	r.drafting[launch] = true
	repo, baseRef := pull.Repo, pull.BaseRef

	r.spawn(func() {
		defer delete(r.drafting, launch)

		var err error

		r.outside(func() {
			var diff string

			diff, err = r.deps.Gh.Diff(r.ctx, repo, baseRef, draft.Commit)
			if err == nil {
				draft.Inline = Inline(draft.Findings, Positions(diff))
			}
		})

		if anyOf(r.ctx.Err() != nil, errors.Is(err, context.Canceled)) {
			return
		}

		r.diffTriedAt[launch] = r.now()

		if err != nil {
			draft.DiffTries++

			r.logf("reviews: the diff of %s was not read %v", key, err)
		}

		if anyOf(err == nil, draft.DiffTries >= maxDiffTries) {
			delete(r.diffTriedAt, launch)
		}

		r.storeDraft(key, launch, draft)
		r.bump()
	})
}

func (r *Reviews) storeDraft(key string, launch *Launch, draft StoredDraft) {
	entry := r.entryOf(key)
	if entry == nil {
		return
	}

	index := indexOf(entry.Launches, launch)
	if index < 0 {
		return
	}

	if launch.Draft != nil {
		if anyOf(posted(launch), launch.Draft.FileAt > draft.FileAt) {
			return
		}

		if launch.Draft.FileAt == draft.FileAt {
			r.placeStored(launch.Draft, draft)

			return
		}
	}

	launch.Draft = &draft
	launch.DraftProblem = nil
	launch.DraftProblemAt = 0

	if index < len(entry.Launches)-1 {
		why := SetAsideNewer
		launch.Draft.SetAside = &why
	} else {
		setAside(entry.Launches[:index], SetAsideNewer)
	}

	r.save()
}

func (r *Reviews) placeStored(stored *StoredDraft, placed StoredDraft) {
	if stored.Inline != nil {
		return
	}

	stored.Inline, stored.DiffTries = placed.Inline, placed.DiffTries

	r.save()
}

func indexOf(launches []*Launch, launch *Launch) int {
	for index, candidate := range launches {
		if candidate == launch {
			return index
		}
	}

	return -1
}

func setAside(launches []*Launch, why string) bool {
	changed := false

	for _, launch := range launches {
		if anyOf(!liveDraft(launch), posted(launch)) {
			continue
		}

		reason := why
		launch.Draft.SetAside = &reason
		changed = true
	}

	return changed
}

func setAsideReviewed(file *File, login string, pullOf func(key string) (*PR, bool),
	held func(key string, launch *Launch) bool,
) bool {
	changed := false

	for _, key := range file.PRs.Keys() {
		pull, found := pullOf(key)
		if !found {
			continue
		}

		entry, _ := file.PRs.Get(key)

		for _, launch := range entry.Launches {
			if anyOf(!liveDraft(launch), posted(launch), held(key, launch)) {
				continue
			}

			if reviewedSince(pull, login, launch.Draft.FileAt) {
				changed = setAside([]*Launch{launch}, SetAsideReviewed) || changed
			}
		}
	}

	return changed
}

func reviewedSince(pull *PR, login string, since float64) bool {
	for _, review := range pull.Reviews {
		if all(same(review.Author, login), review.State != reviewPending,
			review.SubmittedAt > since) {
			return true
		}
	}

	return false
}

func (r *Reviews) pullOf(key string) (*PR, bool) {
	pull, found := r.prs.Get(key)
	if found {
		return pull, true
	}

	return r.endedPrs.Get(key)
}

func asStoredDraft(value any) *StoredDraft {
	raw := object(value)
	if raw == nil {
		return nil
	}

	draft, problems := AcceptDraft(value)
	dropped, droppedOK := number(memberOf(raw, "dropped"))
	fileAt, fileOK := number(memberOf(raw, "fileAt"))
	postedAt, postedOK := numberOrNull(member(raw, "postedAt"))
	url, urlOK := textOrNull(memberOf(raw, "url"))
	why, whyOK := setAsideOf(memberOf(raw, "setAside"))
	sentAs := postedVerdictOf(memberOf(raw, "postedVerdict"))

	if !all(len(problems) == 0, draft.Dropped == 0, droppedOK, dropped >= 0,
		dropped == float64(int(dropped)), fileOK, postedOK, urlOK, whyOK) {
		return postedMarker(fileAt, postedAt, url, sentAs)
	}

	draft.Dropped = int(dropped)

	return &StoredDraft{
		Draft: draft, Inline: inlineOf(memberOf(raw, "inline"), len(draft.Findings)),
		DiffTries: diffTriesOf(member(raw, "diffTries")),
		FileAt:    fileAt, PostedAt: postedAt, URL: url, PostedVerdict: sentAs, SetAside: why,
	}
}

func diffTriesOf(value any, present bool) int {
	if !present {
		return 0
	}

	tries, isNumber := number(value)
	if !all(isNumber, tries >= 0, tries <= maxDiffTries, tries == float64(int(tries))) {
		return maxDiffTries
	}

	return int(tries)
}

func postedVerdictOf(value any) *Verdict {
	verdict, known := verdictOf(value)
	if !known {
		return nil
	}

	return &verdict
}

func inlineOf(value any, findings int) []bool {
	values, isList := value.([]any)
	if !all(isList, len(values) == findings) {
		return nil
	}

	inline := make([]bool, 0, findings)

	for _, item := range values {
		flag, isFlag := item.(bool)
		if !isFlag {
			return nil
		}

		inline = append(inline, flag)
	}

	return inline
}

func textOrNull(value any) (*string, bool) {
	if value == nil {
		return nil, true
	}

	found, isText := text(value)
	if !isText {
		return nil, false
	}

	return &found, true
}

func setAsideOf(value any) (*string, bool) {
	why, ok := textOrNull(value)
	if !all(ok, why != nil) {
		return nil, ok
	}

	return why, anyOf(*why == SetAsideReviewed, *why == SetAsideNewer)
}

func asProblems(raw *js.Object) []string {
	values, isList := memberOf(raw, "draftProblem").([]any)
	if !isList {
		return nil
	}

	problems := []string{}

	for _, value := range values {
		if problem, isText := text(value); isText {
			problems = append(problems, problem)
		}
	}

	if len(problems) == 0 {
		return nil
	}

	return problems
}

func (r *Reviews) draftUntaken(entry *Entry, folder string) bool {
	if anyOf(len(entry.Launches) == 0, r.deps.DraftAt == nil) {
		return false
	}

	newest := entry.Launches[len(entry.Launches)-1]
	if anyOf(newest.Worktree != folder, posted(newest)) {
		return false
	}

	if r.drafting[newest] {
		return true
	}

	return draftDue(newest, r.deps.DraftAt(folder))
}

func postedMarker(fileAt float64, postedAt *float64, url *string, verdict *Verdict) *StoredDraft {
	if postedAt == nil {
		return nil
	}

	return &StoredDraft{
		Draft: emptyDraft(), Inline: nil, FileAt: fileAt, PostedAt: postedAt, URL: url,
		PostedVerdict: verdict, SetAside: nil,
	}
}
