package reviews

import (
	"context"
	"errors"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
)

const (
	eventApprove       = "APPROVE"
	eventComment       = "COMMENT"
	codeBadGateway     = 502
	maxReviewBodyUnits = 65536
)

const (
	textPostDry        = "a dry run posts nothing"
	textPostNoPR       = "that PR is not in the list"
	textPostNoDraft    = "that launch has no review to post"
	textPostInFlight   = "this review is being posted already"
	textPostReading    = "the review file is being read again: try again in a moment"
	textPostUnread     = "the PR has not been read from GitHub yet: try again after the next poll"
	textPostPosted     = "this review was posted already"
	textPostSetAside   = "this draft was set aside: a newer review replaced it"
	textPostEnded      = "the PR has merged or closed, so its review is not posted"
	textPostNotAllowed = "the PR's repo is no longer in the allowed repos"
	textPostGitHubOff  = "GitHub is off in Settings"
	textPostBadKey     = "key: not a PR"
	textPostBadLaunch  = "launchAt: not a launch"
	textPostBadFileAt  = "fileAt: not the time of a review file"
	textPostRewritten  = "the review file was written again: check the new draft"
	textPostBadTicked  = "findings: not a list of finding numbers"
)

var (
	errBadVerdict  = errors.New("verdict: not approve or comment")
	errBadFindings = errors.New(
		"findings: a finding number is past the draft's findings or repeated")
	errBlockerApproved = errors.New(
		"a ticked P0 or P1 finding cannot be approved: comment instead, or untick it")
	errReviewTooLong = errors.New("the review is too long for GitHub: untick some findings")
)

// ReviewPost is one review as GitHub's create-review call takes it.
type ReviewPost struct {
	Commit   string
	Event    string
	Body     string
	Comments []PostComment
}

// PostComment is one line comment of a review.
type PostComment struct {
	Path string `json:"path"`
	Line int64  `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

type launchID struct {
	key string
	at  float64
}

// BuildPost is the review of draft with the ticked findings and the chosen verdict.
func BuildPost(draft StoredDraft, ticked []int, verdict Verdict) (ReviewPost, error) {
	post, problems := buildPost(draft, ticked, verdict)

	return post, errors.Join(problems...)
}

func buildPost(draft StoredDraft, ticked []int, verdict Verdict) (ReviewPost, []error) {
	event, chosen, problems := postProblems(draft.Findings, ticked, verdict)
	if len(problems) > 0 {
		return emptyPost(), problems
	}

	comments, outside := placeTicked(draft, chosen)
	body := ReviewBody(draft.Summary, outside)

	if js.Len(body) > maxReviewBodyUnits {
		return emptyPost(), []error{errReviewTooLong}
	}

	return ReviewPost{Commit: draft.Commit, Event: event, Body: body, Comments: comments}, nil
}

func emptyPost() ReviewPost {
	return ReviewPost{Commit: "", Event: "", Body: "", Comments: []PostComment{}}
}

func postProblems(findings []Finding, ticked []int, verdict Verdict) (string, []bool, []error) {
	problems := []error{}

	event, known := eventOf(verdict)
	if !known {
		problems = append(problems, errBadVerdict)
	}

	chosen, valid := tickedMask(ticked, len(findings))
	if !valid {
		problems = append(problems, errBadFindings)
	}

	if valid && event == eventApprove && blockerTicked(findings, chosen) {
		problems = append(problems, errBlockerApproved)
	}

	return event, chosen, problems
}

func placeTicked(draft StoredDraft, chosen []bool) ([]PostComment, []Finding) {
	comments := []PostComment{}
	outside := []Finding{}

	for index, finding := range draft.Findings {
		if !chosen[index] {
			continue
		}

		inline := index < len(draft.Inline) && draft.Inline[index]
		if !inline {
			outside = append(outside, finding)

			continue
		}

		comments = append(comments, PostComment{
			Path: finding.Path, Line: finding.Line, Side: finding.Side, Body: finding.Body,
		})
	}

	return comments, outside
}

func tickedMask(ticked []int, count int) ([]bool, bool) {
	mask := make([]bool, count)

	for _, index := range ticked {
		if anyOf(index < 0, index >= count) {
			return nil, false
		}

		if mask[index] {
			return nil, false
		}

		mask[index] = true
	}

	return mask, true
}

func blockerTicked(findings []Finding, chosen []bool) bool {
	for index, finding := range findings {
		blocker, _ := severityOf(finding.Severity)
		if all(chosen[index], blocker) {
			return true
		}
	}

	return false
}

type postRequest struct {
	launch  launchID
	parts   KeyParts
	fileAt  float64
	ticked  []int
	verdict Verdict
}

func postRequestOf(body *js.Object) (postRequest, []string) {
	problems := []string{}
	key, _ := text(memberOf(body, "key"))

	parts, isKey := ParseKey(key)
	if !isKey {
		problems = append(problems, textPostBadKey)
	}

	launchAt, isNumber := number(memberOf(body, "launchAt"))
	if !isNumber {
		problems = append(problems, textPostBadLaunch)
	}

	fileAt, isTime := number(memberOf(body, "fileAt"))
	if !isTime {
		problems = append(problems, textPostBadFileAt)
	}

	ticked, isList := tickedOf(memberOf(body, "findings"))
	if !isList {
		problems = append(problems, textPostBadTicked)
	}

	verdict, known := verdictOf(memberOf(body, "verdict"))
	if !known {
		problems = append(problems, errBadVerdict.Error())
	}

	return postRequest{
		launch: launchID{key: key, at: launchAt}, parts: parts, fileAt: fileAt, ticked: ticked,
		verdict: verdict,
	}, problems
}

func tickedOf(value any) ([]int, bool) {
	values, isList := value.([]any)
	if !all(isList, len(values) <= maxDraftFindings) {
		return nil, false
	}

	ticked := make([]int, 0, len(values))

	for _, item := range values {
		found, isNumber := item.(float64)
		if !all(isNumber, found >= 0, found < maxDraftFindings, found == float64(int(found))) {
			return nil, false
		}

		ticked = append(ticked, int(found))
	}

	return ticked, true
}

func (r *Reviews) post(ctx context.Context, body *js.Object) Reply {
	request, problems := postRequestOf(body)
	if len(problems) > 0 {
		return bad(codeBadRequest, strings.Join(problems, "; "))
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.deps.Config.Dry {
		return bad(codeBusy, textPostDry)
	}

	launch, refusal := r.postable(request.launch)
	if refusal != nil {
		return *refusal
	}

	if launch.Draft.FileAt != request.fileAt {
		return bad(codeBusy, textPostRewritten)
	}

	built, buildProblems := buildPost(*launch.Draft, request.ticked, request.verdict)
	if len(buildProblems) > 0 {
		texts := []string{}
		for _, problem := range buildProblems {
			texts = append(texts, problem.Error())
		}

		return bad(codeBadRequest, strings.Join(texts, "; "))
	}

	return r.send(ctx, request, built)
}

func (r *Reviews) postable(target launchID) (*Launch, *Reply) {
	entry := r.entryOf(target.key)
	if entry == nil {
		reply := bad(codeNotFound, textPostNoPR)

		return nil, &reply
	}

	launch := r.launchOf(target)
	if launch == nil || launch.Draft == nil {
		reply := bad(codeNotFound, textPostNoDraft)

		return nil, &reply
	}

	if why := r.postRefusal(target, entry, launch); why != "" {
		reply := bad(codeBusy, why)

		return nil, &reply
	}

	return launch, nil
}

func (r *Reviews) postRefusal(target launchID, entry *Entry, launch *Launch) string {
	current, _ := r.settings()
	pull, known := r.pullOf(target.key)
	ended := anyOf(entry.Ended != nil, known && pull.Ended != nil)
	parts, _ := ParseKey(target.key)
	_, unsure := r.unsure[target]

	refusals := []struct {
		refused bool
		why     string
	}{
		{refused: r.posting[target], why: textPostInFlight},
		{refused: unsure, why: textPostChecking},
		{refused: r.drafting[launch], why: textPostReading},
		{refused: posted(launch), why: textPostPosted},
		{refused: launch.Draft.SetAside != nil, why: textPostSetAside},
		{refused: ended, why: textPostEnded},
		{refused: !known, why: textPostUnread},
		{refused: !repos.Allowed(parts.Repo, current.Repos.Allow), why: textPostNotAllowed},
		{refused: !r.githubOn(&current), why: textPostGitHubOff},
		{refused: !r.writable, why: r.notSaving()},
		{refused: len(r.posting)+len(r.unsure) >= maxUnsurePosts, why: textPostTooMany},
	}

	for _, refusal := range refusals {
		if refusal.refused {
			return refusal.why
		}
	}

	return ""
}

func (r *Reviews) send(ctx context.Context, request postRequest, built ReviewPost) Reply {
	r.posting[request.launch] = true
	defer delete(r.posting, request.launch)

	sentAt := r.now()

	var (
		url string
		err error
	)

	r.outside(func() {
		url, err = r.deps.Gh.PostReview(ctx, request.parts.Repo, request.parts.Number, built)
	})

	if err != nil {
		r.logf("reviews: the review of %s was not posted %v", request.launch.key, err)

		if !errors.Is(err, errPostRefused) {
			r.unsure[request.launch] = unsurePost{
				sentAt: sentAt, verdict: request.verdict, checking: false,
			}
		}

		return bad(codeBadGateway, err.Error())
	}

	return r.recordPosted(request.launch, url, request.verdict)
}

func (r *Reviews) recordPosted(target launchID, url string, verdict Verdict) Reply {
	r.forcePoll = true

	launch := r.launchOf(target)
	if launch == nil || launch.Draft == nil {
		if url == "" {
			return okReply("url", nil)
		}

		return okReply("url", url)
	}

	return okReply("url", r.markPosted(launch, r.now(), url, verdict))
}

func (r *Reviews) entryOf(key string) *Entry {
	if r.file == nil {
		return nil
	}

	entry, found := r.file.PRs.Get(key)
	if !found {
		return nil
	}

	return entry
}

func (r *Reviews) launchOf(target launchID) *Launch {
	entry := r.entryOf(target.key)
	if entry == nil {
		return nil
	}

	for _, launch := range entry.Launches {
		if launch.At == target.at {
			return launch
		}
	}

	return nil
}
