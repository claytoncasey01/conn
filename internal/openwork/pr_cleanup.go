package openwork

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
)

const (
	prStillOpen    = "the PR is still open"
	alreadyRemoved = "the worktree is already removed"
)

// MoveTicket moves the ticket to the status the person picks, after the PRs merge.
func (w *Work) MoveTicket(key string, status any) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.on() {
		return notFound(jira.Off)
	}

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	if !merged(record) {
		return conflict("the PR has not merged")
	}

	name, isText := status.(string)
	if !isText {
		return badRequest("give the Jira status name to move to")
	}

	target := js.Trim(name)
	if !statusName.MatchString(target) {
		return badRequest("give the Jira status name to move to")
	}

	if w.runBusy(record) {
		return conflict("another change to this run is in progress")
	}

	release := w.hold(key, record.Repos)

	w.launch(func(step *task) {
		defer release()

		if !w.deps.Dry {
			w.moveJira(step, record, jira.MoveTo(target))

			return
		}

		step.outside(func() { w.deps.Sleep(w.ctx, dryMoveWait) })

		record.JiraStatus = target
		record.TicketStatus = target
		w.log(record, logStatus, "Jira "+record.Key+" is now "+target+" (dry run)")
	})

	return ok()
}

func merged(record *Record) bool {
	if record.State != statePROpen {
		return false
	}

	mergedAny := false

	for _, leg := range record.Repos {
		if leg.PR == nil {
			continue
		}

		if leg.PR.Status == nil {
			return false
		}

		switch leg.PR.Status.State {
		case prMerged:
			mergedAny = true
		case prClosed:
		default:
			return false
		}
	}

	return mergedAny
}

// Cleanup removes the worktrees of the PRs that are done.
func (w *Work) Cleanup(key, repo string) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	asked, refusal, refused := legsAsked(record, repo)
	if refused {
		return refusal
	}

	legs, said := siftLegs(leadLast(record, asked), func(leg *Leg) (Reply, bool, bool) {
		return w.cleanupLegRefusal(record, leg)
	})
	if len(legs) == 0 {
		return refusedAll(record, said)
	}

	w.logRefused(record, said)

	if w.deps.Dry {
		for _, leg := range legs {
			cleaned := true
			leg.Cleaned = &cleaned
			w.log(record, logStatus, legSaid(record, leg, "Worktree "+leg.Worktree+
				" removed (dry run). The branch "+leg.Branch+" stays."))
		}

		return ok()
	}

	return w.removeWorktrees(record, legs)
}

func (w *Work) cleanupLegRefusal(record *Record, leg *Leg) (Reply, bool, bool) {
	if reply, quiet := cleanupQuiet(record.State, leg); quiet {
		return reply, true, true
	}

	if reply, refused := cleanupRefusal(leg); refused {
		return reply, true, false
	}

	if repo := w.repoOf(leg); repo != "" {
		if !w.allowed(repo) {
			return conflict(notAllowed(repo)), true, false
		}
	}

	if w.legBusy(record.Key, leg) {
		return conflict("another change to this run is in progress"), true, false
	}

	if open := openElsewhere(record, leg); open != nil {
		return conflict("the run's session works in this worktree for " + open.Repo +
			", whose PR is still open"), true, false
	}

	if w.deps.Dry {
		return Reply{}, false, false
	}

	if w.sessionIn(record, leg) {
		return conflict("the session is still running: close it first"), true, false
	}

	return Reply{}, false, false
}

func leadLast(record *Record, legs []*Leg) []*Leg {
	if record.Layout == layoutSplit {
		return legs
	}

	lead := record.lead()
	out := slices.DeleteFunc(slices.Clone(legs), func(leg *Leg) bool { return leg == lead })

	if len(out) == len(legs) {
		return out
	}

	return append(out, lead)
}

func openElsewhere(record *Record, leg *Leg) *Leg {
	if record.Layout == layoutSplit {
		return nil
	}

	if leg != record.lead() {
		return nil
	}

	for _, other := range record.Repos[1:] {
		if other.cleaned() {
			continue
		}

		if other.PR == nil {
			continue
		}

		if !prSettled(other.PR) {
			return other
		}
	}

	return nil
}

func prSettled(pull *PR) bool {
	if pull.Status == nil {
		return false
	}

	return finished(pull.Status.State)
}

func (w *Work) sessionIn(record *Record, leg *Leg) bool {
	if w.findSession(record, leg) != nil {
		return true
	}

	worker := w.workerOf(record, leg)
	if worker == leg {
		return false
	}

	return w.findSession(record, worker) != nil
}

func cleanupQuiet(runState string, leg *Leg) (Reply, bool) {
	if runState != statePROpen {
		return conflict(prStillOpen), true
	}

	state := ""

	if leg.PR != nil {
		if leg.PR.Status != nil {
			state = leg.PR.Status.State
		}
	}

	if !finished(state) {
		return conflict(prStillOpen), true
	}

	if leg.cleaned() {
		return conflict(alreadyRemoved), true
	}

	return Reply{}, false
}

func cleanupRefusal(leg *Leg) (Reply, bool) {
	if !strings.HasPrefix(leg.Worktree, "/") {
		return badRequest("refusing to remove " + leg.Worktree), true
	}

	if strings.Contains(leg.Worktree, "\x00") {
		return badRequest("refusing to remove " + leg.Worktree), true
	}

	return Reply{}, false
}

func (w *Work) removeWorktrees(record *Record, legs []*Leg) Reply {
	removed := 0
	failed := []legRefusal{}

	release := w.hold(record.Key, legs)
	defer release()

	for _, leg := range legs {
		if leg.cleaned() {
			continue
		}

		reply := w.removeWorktree(w.held(), record, leg)
		if reply.Code != http.StatusOK {
			failed = append(failed, legRefusal{leg: leg, reply: reply, needsNothing: false})

			continue
		}

		removed++
	}

	if removed == 0 {
		if len(failed) == 0 {
			return conflict(alreadyRemoved)
		}

		return refusedAll(record, failed)
	}

	w.logRefused(record, failed)

	return ok()
}

func (w *Work) removeWorktree(step *task, record *Record, leg *Leg) Reply {
	if exists(leg.Worktree) {
		reply, refused := w.removeLinked(step, leg)
		if refused {
			return reply
		}
	}

	cleaned := true
	leg.Cleaned = &cleaned
	w.log(record, logStatus, legSaid(record, leg, "Worktree "+leg.Worktree+" removed. The "+
		"branch "+leg.Branch+" stays."))

	return ok()
}

func (w *Work) removeLinked(step *task, leg *Leg) (Reply, bool) {
	var (
		repo   string
		linked bool
	)

	step.outside(func() { repo, linked = LinkedWorktreeRepo(w.ctx, leg.Worktree, w.deps.Sh) })

	if !linked {
		return badRequest("refusing to remove " + leg.Worktree + ": it is not a linked " +
			"worktree of a repository"), true
	}

	if leg.Clone != "" {
		if realPath(repo) != realPath(leg.Clone) {
			return badRequest("refusing to remove " + leg.Worktree + ": it belongs to " +
				"another repository than " + leg.Clone), true
		}
	}

	var (
		out string
		err error
	)

	step.outside(func() {
		out, err = w.sh("git", []string{"status", argPorcelain}, leg.Worktree, gitTimeout)
	})

	if err != nil {
		return bad(http.StatusInternalServerError, err.Error()), true
	}

	if dirty := countLines(out); dirty > 0 {
		plural := "s"
		if dirty == 1 {
			plural = ""
		}

		return conflict(strconv.Itoa(dirty) + " uncommitted file" + plural + " in " +
			leg.Worktree + ": commit or discard them first"), true
	}

	step.outside(func() {
		_, err = w.sh("git", []string{argWorktree, "remove", leg.Worktree}, repo, removeTimeout)
	})

	if err != nil {
		return bad(http.StatusInternalServerError, err.Error()), true
	}

	return Reply{}, false
}
