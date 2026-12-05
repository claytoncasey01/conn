package openwork

import (
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/settings"
)

const noCommits = "the branch has no commits yet"

// OpenPR pushes the branch of each leg asked for and opens its PR.
func (w *Work) OpenPR(key, repo string) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	if !openable(record) {
		return conflict(key + " is " + record.State + ", not building")
	}

	asked, refusal, refused := prLegsAsked(record, repo)
	if refused {
		return refusal
	}

	repos := map[*Leg]string{}
	legs, said := siftLegs(asked, func(leg *Leg) (Reply, bool, bool) {
		repos[leg] = w.repoOf(leg)
		reply, isRefused := w.openRefusal(record.Key, leg, repos[leg])

		return reply, isRefused, false
	})

	if len(legs) == 0 {
		return refusedAll(record, said)
	}

	w.logRefused(record, said)

	pushes := make([]legPush, 0, len(legs))
	for _, leg := range legs {
		pushes = append(pushes, legPush{leg: leg, repo: repos[leg], ahead: 0})
	}

	alone := !w.runBusy(record)
	release := w.hold(key, legs)

	w.launch(func(step *task) {
		defer release()

		w.openPRs(step, record, pushes, alone)
	})

	return ok()
}

func openable(record *Record) bool {
	switch record.State {
	case stateBuilding:
		return true
	case statePROpen:
		return slices.ContainsFunc(record.Repos, func(leg *Leg) bool { return leg.PR == nil })
	}

	return false
}

func prLegsAsked(record *Record, repo string) ([]*Leg, Reply, bool) {
	if repo == "" {
		return slices.DeleteFunc(slices.Clone(record.Repos), func(leg *Leg) bool {
			return leg.PR != nil
		}), Reply{}, false
	}

	legs, refusal, refused := legsAsked(record, repo)
	if refused {
		return nil, refusal, true
	}

	if legs[0].PR != nil {
		return nil, conflict(legs[0].Repo + " already has a pull request"), true
	}

	return legs, Reply{}, false
}

func (w *Work) openRefusal(key string, leg *Leg, repo string) (Reply, bool) {
	if w.legBusy(key, leg) {
		return conflict("a pull request is already being opened"), true
	}

	if refusal, refused := w.pushRefusal(key, leg); refused {
		return refusal, true
	}

	if refusal, refused := w.repoRefusal(leg, repo); refused {
		return refusal, true
	}

	if refusal, refused := w.originRefusal(leg); refused {
		return refusal, true
	}

	return w.cloneRefusal(leg)
}

func (w *Work) originRefusal(leg *Leg) (Reply, bool) {
	if w.deps.Dry {
		return Reply{}, false
	}

	if leg.Repo == "" {
		return Reply{}, false
	}

	if !exists(leg.Worktree) {
		return Reply{}, false
	}

	origin := w.deps.OriginOf(leg.Worktree)
	if js.Lower(origin) == js.Lower(leg.Repo) {
		return Reply{}, false
	}

	named := origin
	if named == "" {
		named = "no GitHub repository"
	}

	return conflict(leg.Worktree + " pushes to " + named + ", not " + leg.Repo +
		": refusing to push " + leg.Branch), true
}

func (w *Work) cloneRefusal(leg *Leg) (Reply, bool) {
	if w.deps.Dry {
		return Reply{}, false
	}

	if leg.Repo == "" {
		return Reply{}, false
	}

	if _, problem := w.cloneOf(leg); problem != "" {
		return conflict(problem), true
	}

	return Reply{}, false
}

type legPush struct {
	leg   *Leg
	repo  string
	ahead float64
}

func (w *Work) openPRs(step *task, record *Record, pushes []legPush, alone bool) {
	if alone {
		record.Error = nil
	}

	if w.deps.Dry {
		for _, push := range pushes {
			w.dryPR(step, record, push.leg)
			w.reviewAfterOpen(step, record, nil)
		}

		return
	}

	counted, failures := w.countPushes(step, record, pushes)
	fresh := map[*Leg]float64{}
	withCommits := make([]legPush, 0, len(counted))

	for _, push := range counted {
		fresh[push.leg] = push.ahead
		if push.ahead >= 1 {
			withCommits = append(withCommits, push)
		}
	}

	failures = w.skipEmpty(record, counted, withCommits, failures)

	for _, push := range withCommits {
		err := w.pushLeg(step, record, push)
		if err != nil {
			failures = append(failures, legSaid(record, push.leg, err.Error()))

			continue
		}

		w.reviewAfterOpen(step, record, fresh)
	}

	w.prFailed(record, failures)
}

func (w *Work) prFailed(record *Record, failures []string) {
	if len(failures) == 0 {
		return
	}

	message := strings.Join(failures, "; ")
	kept := message

	if record.Error != nil {
		kept = *record.Error + "; " + message
	}

	record.Error = &kept
	w.log(record, logError, "Pull request failed: "+message)
}

func (w *Work) countPushes(step *task, record *Record, pushes []legPush) ([]legPush, []string) {
	counted := make([]legPush, 0, len(pushes))
	failures := []string{}

	for _, push := range pushes {
		if push.repo == "" {
			failures = append(failures, legSaid(record, push.leg,
				"Could not tell which repository "+push.leg.Worktree+" belongs to."))

			continue
		}

		ahead, err := w.commitsAhead(step, push.leg)
		if err != nil {
			failures = append(failures, legSaid(record, push.leg, err.Error()))

			continue
		}

		push.ahead = ahead
		counted = append(counted, push)
	}

	return counted, failures
}

func (w *Work) skipEmpty(record *Record, counted, withCommits []legPush, failures []string,
) []string {
	if len(counted) == len(withCommits) {
		return failures
	}

	if len(withCommits) == 0 {
		if len(failures) == 0 {
			return []string{noCommits}
		}
	}

	for _, push := range counted {
		if push.ahead < 1 {
			w.log(record, logPR, "Skipped "+push.leg.Repo+": "+noCommits)
		}
	}

	return failures
}

func (w *Work) pushNowRefusal(push legPush) string {
	if refusal := w.prRefusal(push.repo); refusal != "" {
		return refusal + "."
	}

	if reply, refused := w.cloneRefusal(push.leg); refused {
		return errorText(reply)
	}

	return ""
}

func (w *Work) pushLeg(step *task, record *Record, push legPush) error {
	leg := push.leg

	if refusal := w.pushNowRefusal(push); refusal != "" {
		return textError(refusal + " " + leg.Branch + " was not pushed: press OPEN PR again " +
			"once that is fixed.")
	}

	w.log(record, logPR, legSaid(record, leg, "Pushing "+leg.Branch))

	var err error

	step.outside(func() {
		_, err = w.sh("git", []string{"push", "-u", "origin", leg.Branch}, leg.Worktree,
			pushTimeout)
	})

	if err != nil {
		return err
	}

	prText, err := w.prBody(step, leg)
	if err != nil {
		return err
	}

	if after := w.prRefusal(push.repo); after != "" {
		return textError(after + ". " + leg.Branch + " was pushed, and no pull request was " +
			"opened: press OPEN PR again once that is fixed.")
	}

	return w.createPR(step, record, leg, push.repo, prText)
}

// createPR gives gh the body on standard input, never an argument the process table shows.
func (w *Work) createPR(step *task, record *Record, leg *Leg, repo, prText string) error {
	var (
		out string
		err error
	)

	step.outside(func() {
		out, err = w.deps.ShInput(w.ctx, "gh", []string{
			"pr", "create", "--repo", repo, "--base", leg.PRBase,
			"--head", leg.Branch, "--title", record.Key + ": " + record.Title,
			"--body-file", "-",
		}, leg.Worktree, prText, createTimeout)
	})

	if err != nil {
		return err
	}

	lines := strings.Split(js.Trim(out), "\n")
	url := lines[len(lines)-1]

	number := 0.0
	if match := pullNumber.FindStringSubmatch(url); match != nil {
		number = js.ToNumber(match[1])
	}

	leg.PR = &PR{URL: url, Number: number, Status: nil}
	record.State = statePROpen
	record.Stage = stagePR
	w.log(record, logPR, legSaid(record, leg, "Pull request opened into "+leg.PRBase+": "+url))

	return nil
}

func reviewDue(policy string, opened, withCommits int, moved bool) bool {
	if moved {
		return false
	}

	if opened < 1 {
		return false
	}

	switch policy {
	case settings.ReviewFirst:
		return true
	case settings.ReviewAll:
		return opened >= withCommits
	}

	return false
}

func reviewCounts(record *Record, fresh map[*Leg]float64) (int, int) {
	opened, withCommits := 0, 0

	for _, leg := range record.Repos {
		if leg.PR != nil {
			opened++
			withCommits++

			continue
		}

		ahead := leg.Ahead
		if counted, found := fresh[leg]; found {
			ahead = counted
		}

		if ahead >= 1 {
			withCommits++
		}
	}

	return opened, withCommits
}

func (w *Work) reviewAfterOpen(step *task, record *Record, fresh map[*Leg]float64) {
	opened, withCommits := reviewCounts(record, fresh)
	policy := w.settings().Atlassian.Jira.ReviewMove

	if !reviewDue(policy, opened, withCommits, record.ReviewMoved) {
		return
	}

	if w.reviewMoving[record.Key] {
		return
	}

	if !w.deps.Dry {
		w.reviewMoving[record.Key] = true
		w.moveJira(step, record, jira.MoveReview())
		delete(w.reviewMoving, record.Key)

		return
	}

	record.JiraStatus = "In Review"
	record.ReviewMoved = true
	w.log(record, logStatus, "Jira "+record.Key+" is now In Review")
}

func (w *Work) dryPR(step *task, record *Record, leg *Leg) {
	w.log(record, logPR, legSaid(record, leg, "Pushing "+leg.Branch))
	step.outside(func() { w.deps.Sleep(w.ctx, dryPRWait) })

	place := slices.Index(record.Repos, leg)
	if place < 0 {
		panic("openwork: the dry PR of " + record.Key + " is for a leg it does not have")
	}

	repo := "acme/widgets"

	if place > 0 {
		if leg.Repo != "" {
			repo = leg.Repo
		}
	}

	number := dryPRFirst + float64(int(ticketNumber(record.Key))%dryPRSpread+place*dryPRLegStep)
	leg.PR = &PR{
		URL: "https://github.com/" + repo + "/pull/" + js.Number(number), Number: number,
		Status: nil,
	}
	record.State = statePROpen
	record.Stage = stagePR
	w.log(record, logPR, legSaid(record, leg, "Pull request opened into "+leg.PRBase))
}
