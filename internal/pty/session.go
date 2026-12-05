package pty

import (
	"slices"
	"time"
)

func (h *Host) readOutput(reading *session, readDone chan<- struct{}) {
	defer close(readDone)
	defer close(reading.answers)

	buffer := make([]byte, readBufferBytes)

	for {
		count, err := reading.process.Read(buffer)
		if count > 0 {
			h.publish(reading, buffer[:count])
			h.observe(reading, buffer[:count])
		}

		if err != nil {
			return
		}
	}
}

func (h *Host) publish(target *session, chunk []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()

	target.scrollback.write(chunk)

	kept := target.viewers[:0]

	for _, watching := range target.viewers {
		if len(watching.pending)+len(chunk) > maxViewerQueueBytes {
			watching.why = ViewerEnd{Dropped: true, Ended: false, ExitCode: 0}
			watching.stop()

			continue
		}

		watching.pending = append(watching.pending, chunk...)
		watching.wake()
		kept = append(kept, watching)
	}

	clear(target.viewers[len(kept):])
	target.viewers = kept
}

// observe drops a reply the queue has no room for: the reader never waits on the program.
func (h *Host) observe(reading *session, chunk []byte) {
	reading.screenMu.Lock()
	before := reading.screen.Generation()
	reading.screen.Feed(chunk)

	if reading.screen.Generation() != before {
		close(reading.redrawn)
		reading.redrawn = make(chan struct{})
	}

	queries := reading.screen.Queries()
	reading.screenMu.Unlock()

	for _, query := range queries {
		select {
		case reading.answers <- Reply(*h.answers.Load(), query):
		default:
		}
	}
}

func (held *session) resizeScreen(size Size) Size {
	held.screenMu.Lock()
	defer held.screenMu.Unlock()

	previous := held.screen.Size()

	err := held.screen.Resize(size)
	if err != nil {
		panic("pty: a screen refused a checked size: " + err.Error())
	}

	return previous
}

func (h *Host) answerQueries(answering *session) {
	defer close(answering.answered)

	for reply := range answering.answers {
		// A reply the program does not take is lost, as on any terminal.
		answer := typing{check: nil, input: false, closes: false, answer: true}
		_, _ = h.typeInto(answering, reply, answer)
	}
}

func (h *Host) awaitEnd(waiting *session, readDone <-chan struct{}) {
	code := waiting.process.Wait()

	h.markWaited(waiting)

	var stopErr error

	if !h.isGroupStopped(waiting) {
		// A nil channel never delivers, so the waiter never gives up on the group.
		stopErr = stopGroup(nil, waiting.process, h.limits.StopGrace)
	}

	drain := time.NewTimer(outputDrainTimeout)
	select {
	case <-readDone:
	case <-drain.C:
	}

	drain.Stop()

	_ = waiting.process.Close()

	<-readDone
	<-waiting.answered

	h.finish(waiting, code, stopErr)

	if stopErr != nil {
		h.watchGroup(waiting)
	}
}

// watchGroup records a group empty once it empties on its own, so its number is not reused.
func (h *Host) watchGroup(watched *session) {
	ticker := time.NewTicker(groupWatchInterval)
	defer ticker.Stop()

	for range maxGroupWatches {
		<-ticker.C

		if h.watchOver(watched) {
			return
		}

		if watched.process.Group() == GroupGone {
			h.groupEmptied(watched)

			return
		}
	}
}

func (h *Host) watchOver(held *session) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	if held.groupStopped {
		return true
	}

	return h.closed
}

func (h *Host) finish(ending *session, code int, stopErr error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	ending.exitCode = &code

	for _, watching := range ending.viewers {
		watching.why = ViewerEnd{Dropped: false, Ended: true, ExitCode: code}
		watching.ending = true
		watching.wake()
	}

	ending.viewers = nil

	if stopErr == nil {
		ending.groupStopped = true
	}

	if !ending.groupStopped {
		ending.stopError = "stopping the program's group: " + stopErr.Error()
	}

	h.retire(ending)
	close(ending.ended)
}

func (h *Host) markWaited(held *session) {
	h.mu.Lock()
	defer h.mu.Unlock()

	held.waited = true
}

func (h *Host) isGroupStopped(held *session) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return held.groupStopped
}

func (h *Host) groupEmptied(held *session) {
	h.mu.Lock()
	defer h.mu.Unlock()

	held.groupStopped = true
	held.stopError = ""
	h.retire(held)
}

func (h *Host) retire(held *session) {
	if held.retired {
		return
	}

	if held.exitCode == nil {
		return
	}

	if !held.groupStopped {
		return
	}

	held.retired = true
	h.running--

	h.ended = append(h.ended, held.sessionID)
	if len(h.ended) > maxEnded {
		h.drop(h.ended[0])
	}
}

// Forget lets go of an ended session, or says ErrStillRunning while its program or group runs.
func (h *Host) Forget(sessionID ID) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	held, found := h.sessions[sessionID]
	if !found {
		return ErrNoSession
	}

	if !held.retired {
		return ErrStillRunning
	}

	h.drop(sessionID)

	return nil
}

func (h *Host) drop(sessionID ID) {
	if !h.sessions[sessionID].retired {
		panic("pty: dropping a session that has not retired")
	}

	delete(h.sessions, sessionID)

	matches := func(held ID) bool { return held == sessionID }
	h.order = slices.DeleteFunc(h.order, matches)
	h.ended = slices.DeleteFunc(h.ended, matches)
}
