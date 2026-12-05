package reviews

import (
	"context"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	codeBadRequest = 400
	codeNotFound   = 404
	codeServer     = 500
)

var plainDigits = regexp.MustCompile(`^[1-9]\d*$`)

// Reply is an API answer: the HTTP code and the JSON body, its keys in order.
type Reply struct {
	Code int
	Body *js.Object
}

func bad(code int, why string) Reply {
	body := js.NewObject()
	body.Set("error", why)

	return Reply{Code: code, Body: body}
}

func okReply(fields ...any) Reply {
	body := js.NewObject()
	body.Set("ok", true)

	for index := 0; index+1 < len(fields); index += 2 {
		name, _ := fields[index].(string)
		body.Set(name, fields[index+1])
	}

	return Reply{Code: codeOK, Body: body}
}

func prNumber(value any) (int64, bool) {
	if found, isText := value.(string); isText {
		if !plainDigits.MatchString(found) {
			return 0, false
		}

		return safeInteger(js.ToNumber(found))
	}

	return safeInteger(value)
}

// Start is REVIEW pressed for a PR: it refuses before any call, else launches.
func (r *Reviews) Start(ctx context.Context, repo, number, model, chosenAdvisor any) (
	Reply, error,
) {
	name, isText := repo.(string)
	if !all(isText, repos.IsName(name)) {
		return bad(codeBadRequest, "not a repository"), nil
	}

	num, ok := prNumber(number)
	if !ok {
		return bad(codeBadRequest, "not a PR number"), nil
	}

	chosen, _ := model.(string)
	advisorChoice, isChoice := advisor.Requested(chosenAdvisor)

	if problem := PicksProblem(isModel(chosen), isChoice); problem != "" {
		return bad(codeBadRequest, problem), nil
	}

	key, err := PRKey(name, num)
	if err != nil {
		return Reply{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.deps.Config.Dry {
		return r.startDry(key, num)
	}

	return r.start(ctx, key, num, picks{model: chosen, advisor: advisorChoice})
}

// PicksProblem is what is wrong with a press's model and advisor, both at once, "" for nothing.
func PicksProblem(isModel, isAdvisor bool) string {
	problems := []string{}

	if !isModel {
		problems = append(problems, "model must be sonnet or opus")
	}

	if !isAdvisor {
		problems = append(problems, advisor.MustBe())
	}

	return strings.Join(problems, "; ")
}

type picks struct {
	model   string
	advisor string
}

func (r *Reviews) startDry(key string, number int64) (Reply, error) {
	for _, row := range r.dryView(r.now(), refreshCount{Seq: 0, Done: 0}).Rows {
		if row.Key != key {
			continue
		}

		if row.Ended != nil {
			break
		}

		if row.NoClone != nil {
			return bad(codeBusy, *row.NoClone), nil
		}

		name, err := r.names.ReviewName(row.Repo, number, row.Launches)
		if err != nil {
			return Reply{}, err
		}

		return okReply("name", name), nil
	}

	return bad(codeNotFound, "that PR is not in the list"), nil
}

type launchable struct {
	pr    *PR
	row   *Row
	entry *Entry
	clone string
}

func (r *Reviews) start(ctx context.Context, key string, number int64, chosen picks) (
	Reply, error,
) {
	current, _ := r.settings()
	chosen.advisor = advisor.Or(chosen.advisor, current.Sessions.Advisor)

	if reason := r.disabledReason(&current); reason != nil {
		reply := bad(codeBusy, *reason)
		reply.Body.Set("disabledReason", *reason)

		return reply, nil
	}

	if !r.writable {
		return bad(codeBusy, r.notSaving()), nil
	}

	target, refusal := r.target(key, &current)
	if refusal != nil {
		return *refusal, nil
	}

	refusal, err := r.refuseBeside(key, number, target)
	if refusal != nil {
		return *refusal, err
	}

	return r.launch(ctx, key, number, chosen, target)
}

func (r *Reviews) target(key string, current *settings.Settings) (launchable, *Reply) {
	now := r.now()
	pull, found := r.prs.Get(key)

	var row *Row

	if found {
		if repos.Allowed(pull.Repo, current.Repos.Allow) {
			row = r.rowFor(pull, now, nil, r.shownSources(current))
		}
	}

	if anyOf(row == nil, r.file == nil) {
		refusal := bad(codeNotFound, "that PR is not in the list, or is not open")

		return launchable{}, &refusal
	}

	if failedOn := r.failedPatterns(); len(failedOn) > 0 {
		if repos.Allowed(pull.Repo, failedOn) {
			refusal := bad(codeBusy, pull.Repo+" could not be searched at the last poll, so this "+
				"row may be out of date: try again once it can")

			return launchable{}, &refusal
		}
	}

	clone := r.cloneOf(pull.Repo)
	if clone == "" {
		refusal := bad(codeBusy, "No local clone of "+pull.Repo+": set a folder in Settings")

		return launchable{}, &refusal
	}

	return launchable{pr: pull, row: row, entry: TrackOf(r.file, key, now), clone: clone}, nil
}

func (r *Reviews) failedPatterns() []string {
	out := make([]string, 0, len(r.failed))
	for _, failed := range r.failed {
		out = append(out, failed.Pattern)
	}

	return out
}

func (r *Reviews) refuseBeside(key string, number int64, target launchable) (*Reply, error) {
	base, err := r.names.ReviewName(target.pr.Repo, number, 0)
	if err != nil {
		return &Reply{}, err
	}

	if r.finishing[key] {
		refusal := bad(codeBusy, "a previous review of this PR is still being closed: give it "+
			"a few seconds")

		return &refusal, nil
	}

	live := r.deps.Sessions()
	digits := strconv.FormatInt(number, 10)

	if find(live, func(x *sessions.LiveSession) bool {
		return r.names.IsReviewNameOf(x.Name, target.pr.Repo, number)
	}) != nil {
		refusal := bad(codeBusy, "a session named "+base+" is already running")

		return &refusal, nil
	}

	oldFolder := filepath.Join(r.dataDir(), "reviews", "pr-"+digits)
	oldName := regexp.MustCompile(`^pr-` + digits + `(?:-\d+)?$`)

	if find(live, func(x *sessions.LiveSession) bool {
		return all(oldName.MatchString(x.Name), Within(x.Cwd, oldFolder))
	}) != nil {
		refusal := bad(codeBusy, "a review of PR #"+digits+" started by an earlier conn is "+
			"still running: close it first")

		return &refusal, nil
	}

	return r.refuseRestart(key, target.entry), nil
}

func (r *Reviews) refuseRestart(key string, entry *Entry) *Reply {
	now := r.now()
	recent := r.starting[key]

	for _, launch := range entry.Launches {
		if now-launch.At < restartMs {
			recent = true
		}
	}

	if recent {
		refusal := bad(codeBusy, "a review of this PR was just started: give it a few seconds")

		return &refusal
	}

	if len(entry.Launches) == 0 {
		return nil
	}

	newest := entry.Launches[len(entry.Launches)-1]
	if all(newest.SessionID == nil, newest.ClosedAt == nil, now-newest.At < appearMs) {
		refusal := bad(codeBusy, "a review of this PR was started a moment ago and has not "+
			"appeared yet")

		return &refusal
	}

	return r.refuseResuming(newest, now)
}

func (r *Reviews) refuseResuming(newest *Launch, now float64) *Reply {
	if newest.ClosedAt != nil {
		return nil
	}

	if !r.resumeHeld(now) {
		return nil
	}

	refusal := bad(codeBusy, "a review of this PR may be resuming after Conn's launch: give it "+
		"a few minutes")

	return &refusal
}

func (r *Reviews) launch(
	ctx context.Context, key string, number int64, chosen picks, target launchable,
) (Reply, error) {
	var sha *string

	if last := mine(target.pr, *r.me); last != nil {
		if shaShape.MatchString(last.Commit) {
			commit := last.Commit
			sha = &commit
		}
	}

	if !anyOf(target.row.State == StateRereview, len(target.entry.Launches) > 0) {
		sha = nil
	}

	name, err := r.names.ReviewName(target.pr.Repo, number, len(target.entry.Launches))
	if err != nil {
		return Reply{}, err
	}

	r.starting[key] = true
	defer delete(r.starting, key)

	var result LaunchResult

	r.outside(func() {
		result = r.deps.Launch(ctx, LaunchOpts{
			Repo: target.pr.Repo, Number: number, BaseRef: target.pr.BaseRef,
			Model: chosen.model, Advisor: chosen.advisor, Name: name, RepoPath: target.clone,
			DataDir: "", ReReviewSha: sha,
		})
	})

	if !result.OK {
		if launchedByHand(result) {
			r.recordLaunch(target, chosen.model, name, result, false)
		}

		return failedReply(result), nil
	}

	r.recordLaunch(target, chosen.model, name, result, true)

	reply := okReply("name", name)
	if result.Note != "" {
		reply.Body.Set("note", result.Note)
	}

	return reply, nil
}

func launchedByHand(result LaunchResult) bool {
	if result.ManualCommand == "" {
		return false
	}

	return result.Worktree != ""
}

func (r *Reviews) recordLaunch(
	target launchable, model, name string, result LaunchResult, started bool,
) {
	launchedAt := r.now()

	for _, launch := range target.entry.Launches {
		if !started {
			break
		}

		if launch.ClosedAt == nil {
			r.markClosed(launch, launchedAt)
		}
	}

	if started {
		setAside(target.entry.Launches, SetAsideNewer)
	}

	target.entry.Launches = append(target.entry.Launches, &Launch{
		At: launchedAt, Model: model, Name: name, HeadSha: target.pr.HeadSha,
		Worktree:  result.Worktree,
		SessionID: nil, ClosedAt: nil, Clone: target.clone,
	})

	r.save()
	r.bump()
}

func failedReply(result LaunchResult) Reply {
	reply := okReply("error", result.Error)
	reply.Body.Set("ok", false)

	if result.ManualCommand != "" {
		reply.Body.Set("manualCommand", result.ManualCommand)
	}

	return reply
}

// PlaceLegacy puts an old review record, or every one, under an allowed repo.
func (r *Reviews) PlaceLegacy(number, repo any) (Reply, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.deps.Config.Dry {
		return bad(codeBusy, "nothing is kept in the dry view"), nil
	}

	which := placeAll
	if number != placeAll {
		num, ok := prNumber(number)
		if !ok {
			return bad(codeBadRequest, "not a PR number"), nil
		}

		which = strconv.FormatInt(num, 10)
	}

	current, _ := r.settings()

	name, isText := repo.(string)
	if !all(isText, repos.IsName(name)) {
		return bad(codeBadRequest, "not a repository: write it as owner/repo"), nil
	}

	if !repos.Allowed(name, current.Repos.Allow) {
		return bad(codeBadRequest, name+" is not an allowed repository"), nil
	}

	if r.file == nil {
		return bad(codeBusy, "the review records are not read yet"), nil
	}

	if !r.writable {
		return bad(codeBusy, r.notSaving()), nil
	}

	moved, err := PlaceLegacy(r.file, which, name, r.now())
	if err != nil {
		return Reply{}, err
	}

	if moved == 0 {
		return bad(codeBusy, "there is no such old record, or that repository already has a "+
			"record for that PR"), nil
	}

	r.save()
	r.forcePoll = true
	r.bump()

	return okReply("placed", moved), nil
}
