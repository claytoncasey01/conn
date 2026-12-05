package openwork

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/claytoncasey01/conn/internal/prstatus"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	noPRWatched = " has no open PR being watched"
	notFailing  = "the checks are not failing"
)

// FixChecks asks the build sessions to fix failing checks.
func (w *Work) FixChecks(key, repo string) (Reply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key), nil
	}

	asked, refusal, refused := legsAsked(record, repo)
	if refused {
		return refusal, nil
	}

	sessions := map[*Leg]*Found{}

	legs, said := siftLegs(asked, func(leg *Leg) (Reply, bool, bool) {
		return w.fixLegRefusal(record, leg, sessions)
	})
	if len(legs) == 0 {
		return refusedAll(record, said), nil
	}

	w.logRefused(record, said)

	if w.deps.Dry {
		for _, leg := range legs {
			polled := legKey(key, leg.Repo)
			w.dryFixed[polled] = true
			w.dryPolls[polled] = 0
			delete(w.lastPoll, polled)
			w.log(record, logBuild, legSaid(record, leg,
				"Asked the session to fix the failing checks (dry run)"))
		}

		return ok(), nil
	}

	release := w.hold(key, legs)
	defer release()

	return w.askToFix(record, legs, sessions)
}

func (w *Work) fixLegRefusal(record *Record, leg *Leg, sessions map[*Leg]*Found,
) (Reply, bool, bool) {
	if reply, quiet := fixQuiet(record.Key, record.State, leg); quiet {
		return reply, true, true
	}

	if reply, _, refused := w.fixRefusal(leg); refused {
		return reply, true, false
	}

	if w.deps.Dry {
		return Reply{}, false, false
	}

	if w.legBusy(record.Key, leg) {
		return conflict("another change to this run is in progress"), true, false
	}

	worker := w.workerOf(record, leg)

	session := w.findSession(record, worker)
	if session == nil {
		return conflict("no session for " + record.Key + " is running; open one in " +
			worker.Worktree + " first"), true, false
	}

	sessions[leg] = session

	return Reply{}, false, false
}

func fixQuiet(key, state string, leg *Leg) (Reply, bool) {
	if state != statePROpen {
		return conflict(key + noPRWatched), true
	}

	if leg.PR == nil {
		return conflict(key + noPRWatched), true
	}

	status := leg.PR.Status
	if status == nil {
		return conflict(key + noPRWatched), true
	}

	if status.Checks.State != checksFailing {
		return conflict(notFailing), true
	}

	if finished(status.State) {
		return conflict(notFailing), true
	}

	return Reply{}, false
}

func (w *Work) fixRefusal(leg *Leg) (Reply, string, bool) {
	if !w.moduleEnabled(settings.ModuleGitHub) {
		return conflict(githubOff), "", true
	}

	repo := PRURLRepo(leg.PR.URL)
	if !w.prRepoAllowed(leg, repo) {
		named := repo
		if named == "" {
			named = "this repository"
			if leg.Repo != "" {
				named = leg.Repo
			}
		}

		return conflict(named + " is not an allowed repository: add it in Settings."), "", true
	}

	return Reply{}, repo, false
}

func (w *Work) askToFix(record *Record, legs []*Leg, sessions map[*Leg]*Found,
) (Reply, error) {
	asked := 0
	failed := []legRefusal{}

	for _, leg := range legs {
		if _, quiet := fixQuiet(record.Key, record.State, leg); quiet {
			continue
		}

		reply, err := w.askLegToFix(record, leg, sessions[leg])
		if err != nil {
			return Reply{}, err
		}

		if reply.Code != http.StatusOK {
			failed = append(failed, legRefusal{leg: leg, reply: reply, needsNothing: false})

			continue
		}

		asked++
	}

	if asked == 0 {
		if len(failed) == 0 {
			return conflict(notFailing), nil
		}

		return refusedAll(record, failed), nil
	}

	w.logRefused(record, failed)

	return ok(), nil
}

func (w *Work) askLegToFix(record *Record, leg *Leg, session *Found) (Reply, error) {
	refusal, repo, refused := w.fixRefusal(leg)
	if refused {
		return refusal, nil
	}

	status := leg.PR.Status

	message, err := prstatus.FixChecksMessage(leg.PR.Number, status.Checks.Failed, repo)
	if err != nil {
		return Reply{}, fmt.Errorf("asking the session to fix the checks: %w", err)
	}

	var reply Reply

	w.held().outside(func() { reply = w.deps.Reply(w.ctx, session.ID, message) })

	if reply.Code != http.StatusOK {
		return reply, nil
	}

	w.log(record, logBuild, legSaid(record, leg, "Asked the session to fix the failing checks: "+
		failedOr(status.Checks.Failed)))

	return ok(), nil
}

func failedOr(failed []string) string {
	if len(failed) == 0 {
		return "see GitHub"
	}

	return strings.Join(failed, ", ")
}
