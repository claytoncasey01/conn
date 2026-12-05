package openwork

import (
	"github.com/claytoncasey01/conn/internal/pty"
)

// ResumeAtLaunch is the session that resumes a run's build session when Conn launches again.
func (w *Work) ResumeAtLaunch(key, worktree string) (pty.Spec, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.deps.Dry {
		return pty.Spec{}, false
	}

	if !w.on() {
		return pty.Spec{}, false
	}

	record, found := w.runs.Get(key)
	if !found {
		return pty.Spec{}, false
	}

	_, refused := w.resumeRefusal(record)
	if refused {
		return pty.Spec{}, false
	}

	slot, found := w.slotIn(record, worktree)
	if !found {
		return pty.Spec{}, false
	}

	if !w.slotResumable(record, slot) {
		return pty.Spec{}, false
	}

	spec, _ := ResumeSpec(w.deps.Claude, record, slot, w.advisorOf(record))
	w.resumedAt[slotKey(record, slot)] = w.now()

	return spec, true
}

func (w *Work) slotIn(record *Record, worktree string) (*Leg, bool) {
	for _, slot := range w.sessionSlots(record) {
		if slot.Worktree == worktree {
			return slot, true
		}
	}

	return nil, false
}

func (w *Work) slotResumable(record *Record, slot *Leg) bool {
	if slot.cleaned() {
		return false
	}

	if !launched(record, slot) {
		return false
	}

	refusal, _ := w.slotLiveRefusal(record, slot)
	if refusal != "" {
		return false
	}

	return sessionUUID.MatchString(sessionText(slot.ClaudeSessionID))
}
