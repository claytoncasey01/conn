package openwork

import (
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/settings"
)

const repoNotName = "repo must be a repository name"

func (w *Work) sessionSlots(record *Record) []*Leg {
	if record.Layout == layoutSplit {
		return record.Repos
	}

	return []*Leg{record.lead()}
}

func (w *Work) isSlot(record *Record, leg *Leg) bool {
	return slices.Contains(w.sessionSlots(record), leg)
}

func worktreesOf(record *Record) []string { return legWorktrees(record.Repos) }

func reachArgs(record *Record, slot *Leg) []string {
	if record.Layout == layoutSplit {
		return nil
	}

	if slot != record.lead() {
		return nil
	}

	var args []string

	for _, leg := range record.Repos[1:] {
		if leg.cleaned() {
			continue
		}

		if !exists(leg.Worktree) {
			continue
		}

		args = append(args, "--add-dir", leg.Worktree)
	}

	return args
}

func (w *Work) findSession(record *Record, slot *Leg) *Found {
	name := record.Key
	if len(record.Repos) > 1 {
		name = ""
	}

	return w.deps.FindSession(name, slot.Worktree)
}

func (w *Work) sessionNamed(record *Record, slot *Leg) string {
	if len(w.sessionSlots(record)) == 1 {
		return "Session " + record.Key
	}

	return "Session " + record.Key + " in " + slot.Repo
}

func (w *Work) slotSaid(record *Record, slot *Leg, message string) string {
	if len(w.sessionSlots(record)) == 1 {
		return message
	}

	return slot.Repo + ": " + message
}

func (w *Work) slotProblem(record *Record, slot *Leg) string {
	if record.Layout == layoutSplit {
		return w.buildProblem(slot)
	}

	return w.runProblem(record)
}

func (w *Work) launchProblem(record *Record) string {
	if record.Layout != layoutSplit {
		return w.runProblem(record)
	}

	for _, leg := range record.Repos {
		if w.buildProblem(leg) == "" {
			return ""
		}
	}

	return w.runProblem(record)
}

func launched(record *Record, slot *Leg) bool {
	if slot.SessionLaunched {
		return true
	}

	if record.Layout != layoutSplit {
		return true
	}

	if slot.ClaudeSessionID != nil {
		return true
	}

	return slot.ManualCommand != nil
}

func markLaunched(record *Record, slot *Leg) {
	if record.Layout == layoutSplit {
		slot.SessionLaunched = true
	}
}

func slotKey(record *Record, slot *Leg) string { return legKey(record.Key, slot.Repo) }

func (w *Work) openWorkspace(step *task, record *Record, slot *Leg, spec pty.Spec, verb string) {
	var opened launch.Opened

	step.outside(func() { opened = w.deps.Open(w.ctx, spec) })

	if opened.OK {
		slot.ManualCommand = nil

		w.log(record, logBuild, w.sessionNamed(record, slot)+" "+verb+" "+placed(opened))

		return
	}

	where := ""
	if len(w.sessionSlots(record)) > 1 {
		where = " for " + slot.Repo
	}

	slot.ManualCommand = &opened.ManualCommand

	if opened.Where == settings.WhereCommand {
		w.log(record, logBuild, "Run the command shown"+where+" to start the session: "+
			"sessions open as a command (Settings).")

		return
	}

	w.log(record, logError, "Could not open "+opened.Tried+where+" ("+opened.Error+"). Run "+
		"the command shown to start the session.")
}

func placed(opened launch.Opened) string {
	if opened.Note == "" {
		return opened.Place
	}

	return opened.Place + "; " + opened.Note
}

func bodyRepo(body *js.Object) (string, bool) {
	value := field(body, "repo")
	if value == nil {
		return "", true
	}

	repo, isText := value.(string)

	return repo, isText
}

// Resume reopens the build sessions that exited.
func (w *Work) Resume(key, repo string) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	slots, refusal, refused := w.resumeCandidates(record, repo)
	if refused {
		return refusal
	}

	slots, said := w.sift(record, slots, func(slot *Leg) (string, bool) {
		if slot.cleaned() {
			return key + " is cleaned up: nothing to resume", true
		}

		return "", false
	})
	if len(slots) == 0 {
		return conflict(strings.Join(said.all, "; "))
	}

	if refusal, refused := w.resumeRefusal(record); refused {
		return refusal
	}

	if w.deps.Dry {
		for _, slot := range slots {
			w.log(record, logBuild, w.sessionNamed(record, slot)+" resumed (dry run)")
			w.openDry(w.held(), record, slot)
		}

		return ok()
	}

	return w.reopen(record, slots)
}

func (w *Work) resumeCandidates(record *Record, repo string) ([]*Leg, Reply, bool) {
	if repo == "" {
		return w.sessionSlots(record), Reply{}, false
	}

	leg, found := record.legFor(repo)
	if !found {
		return nil, notFound(record.Key + " does not build in " + repo), true
	}

	if !w.isSlot(record, leg) {
		return nil, conflict(leg.Repo + " has no session of its own: the run's session works " +
			"in " + record.lead().Repo), true
	}

	return []*Leg{leg}, Reply{}, false
}

type refusals struct{ all, loud []string }

func (w *Work) sift(record *Record, slots []*Leg, check func(slot *Leg) (string, bool),
) ([]*Leg, refusals) {
	kept := make([]*Leg, 0, len(slots))
	said := refusals{all: []string{}, loud: []string{}}

	for _, slot := range slots {
		message, needsNothing := check(slot)
		if message == "" {
			kept = append(kept, slot)

			continue
		}

		message = w.slotSaid(record, slot, message)
		said.all = append(said.all, message)

		if !needsNothing {
			said.loud = append(said.loud, message)
		}
	}

	return kept, said
}

func (w *Work) resumeRefusal(record *Record) (Reply, bool) {
	key := record.Key

	resumable := record.State == stateBuilding
	if record.State == statePROpen {
		resumable = true
	}

	if !resumable {
		return conflict(key + " is " + record.State + ": nothing to resume"), true
	}

	if w.runBusy(record) {
		return conflict("another change to this run is in progress"), true
	}

	return Reply{}, false
}

func (w *Work) reopen(record *Record, slots []*Leg) Reply {
	key := record.Key

	slots, said := w.sift(record, slots, func(slot *Leg) (string, bool) {
		return w.slotLiveRefusal(record, slot)
	})
	if len(slots) == 0 {
		return conflict(strings.Join(said.all, "; "))
	}

	release := w.hold(key, record.Repos)

	opened := 0
	failures := []string{}

	for _, slot := range slots {
		err := w.reopenSlot(record, slot)
		if err != nil {
			failures = append(failures, w.slotSaid(record, slot, err.Error()))

			continue
		}

		opened++
	}

	release()

	loud := slices.Concat(said.loud, failures)

	if opened == 0 {
		w.touch(record)

		return conflict(strings.Join(loud, "; "))
	}

	for _, message := range loud {
		w.log(record, logError, message)
	}

	w.touch(record)

	return ok()
}

func (w *Work) reopenSlot(record *Record, slot *Leg) error {
	if launched(record, slot) {
		w.resumedAt[slotKey(record, slot)] = w.now()
		spec, verb := ResumeSpec(w.deps.Claude, record, slot, w.advisorOf(record))
		w.openWorkspace(w.held(), record, slot, spec, verb)

		return nil
	}

	return w.launchFresh(record, slot)
}

func (w *Work) launchFresh(record *Record, slot *Leg) error {
	err := writeBrief(record, slot, briefFor(record, slot))
	if err != nil {
		return err
	}

	worktree := slot.Worktree

	w.held().outside(func() { reviews.ExcludeConn(w.ctx, w.excludeDeps(), worktree) })

	w.resumedAt[slotKey(record, slot)] = w.now()
	markLaunched(record, slot)
	w.openWorkspace(w.held(), record, slot,
		LaunchSpec(w.deps.Claude, record, slot, w.advisorOf(record)), "opened")

	return nil
}

func (w *Work) slotLiveRefusal(record *Record, slot *Leg) (string, bool) {
	if w.findSession(record, slot) != nil {
		return "a session for " + record.Key + " is already running", true
	}

	// An opening session is not in the session list yet; a second would share its conversation.
	if record.State == stateBuilding {
		if sessionText(slot.ClaudeSessionID) == "" {
			if launched(record, slot) {
				return "the session has not started yet: wait for it to open", false
			}
		}
	}

	if w.now()-w.resumedAt[slotKey(record, slot)] < resumeGapMs {
		return "a session was just opened for this run: give it a few seconds to appear", false
	}

	if !exists(slot.Worktree) {
		return slot.Worktree + " no longer exists", false
	}

	return w.slotProblem(record, slot), false
}

func sessionText(id *string) string {
	if id == nil {
		return ""
	}

	return *id
}

// ResumeSpec is what reopens a slot's session, and what the log says it did.
func ResumeSpec(claude string, record *Record, slot *Leg, advisorChoice string) (pty.Spec, string) {
	argv := []string{claude}
	verb := "reopened on its last conversation"

	id := sessionText(slot.ClaudeSessionID)
	if sessionUUID.MatchString(id) {
		argv = append(argv, "--resume", id)
		verb = "resumed"
	} else {
		argv = append(argv, "--continue")
	}

	argv = append(argv, "--name", record.Key, "--model", "sonnet")
	argv = append(argv, advisor.Args(advisorChoice)...)

	if ownDelegation(slot.Worktree) {
		argv = append(argv, "--append-system-prompt-file", ".conn/delegation.md")
	}

	argv = append(argv, reachArgs(record, slot)...)
	argv = append(argv, "--permission-mode", "acceptEdits")

	return pty.Spec{Argv: argv, Dir: slot.Worktree, Env: nil, Name: record.Key}, verb
}

// ownDelegation is false for a link: a repository can commit .conn or delegation.md as one.
func ownDelegation(worktree string) bool {
	file, err := reviews.OpenInOwnFolder(filepath.Join(worktree, connFolder), delegationFile)
	if err != nil {
		return false
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return false
	}

	if !info.Mode().IsRegular() {
		return false
	}

	text, err := io.ReadAll(io.LimitReader(file, int64(len(Delegation))+1))
	if err != nil {
		return false
	}

	return string(text) == Delegation
}
