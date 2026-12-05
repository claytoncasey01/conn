package pty

import "slices"

type viewer struct {
	output  chan []byte
	wakeup  chan struct{}
	stopped chan struct{}

	pending   []byte
	ending    bool
	isStopped bool
	why       ViewerEnd
}

func newViewer() *viewer {
	return &viewer{
		output:    make(chan []byte),
		wakeup:    make(chan struct{}, 1),
		stopped:   make(chan struct{}),
		pending:   nil,
		ending:    false,
		isStopped: false,
		why:       ViewerEnd{Dropped: false, Ended: false, ExitCode: 0},
	}
}

func (v *viewer) wake() {
	select {
	case v.wakeup <- struct{}{}:
	default:
	}
}

func (v *viewer) stop() {
	if v.isStopped {
		return
	}

	v.isStopped = true
	v.pending = nil
	close(v.stopped)
}

// Subscribe adds a viewer, which holds one of the session's places until closed or dropped.
func (h *Host) Subscribe(sessionID ID) (Viewer, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	watched, found := h.sessions[sessionID]
	if !found {
		return Viewer{}, ErrNoSession
	}

	if watched.exitCode != nil {
		output := make(chan []byte)
		close(output)

		ended := ViewerEnd{Dropped: false, Ended: true, ExitCode: *watched.exitCode}

		return Viewer{
			Replay: watched.replay(), Output: output,
			Ending: func() ViewerEnd { return ended }, close: nil,
		}, nil
	}

	if len(watched.viewers) >= h.limits.MaxViewers {
		return Viewer{}, ErrViewersFull
	}

	// The replay and the registration happen under one lock, so no output is lost or doubled
	// between them.
	added := newViewer()
	watched.viewers = append(watched.viewers, added)

	go h.pump(added)

	return Viewer{
		Replay: watched.replay(),
		Output: added.output,
		Ending: func() ViewerEnd { return h.viewerEnd(added) },
		close:  func() { h.unsubscribe(watched, added) },
	}, nil
}

func (h *Host) viewerEnd(watching *viewer) ViewerEnd {
	h.mu.Lock()
	defer h.mu.Unlock()

	return watching.why
}

func (h *Host) pump(watching *viewer) {
	defer close(watching.output)

	for {
		select {
		case <-watching.wakeup:
		case <-watching.stopped:
			return
		}

		batch, last := h.takePending(watching)
		if len(batch) > 0 {
			select {
			case watching.output <- batch:
			case <-watching.stopped:
				return
			}
		}

		if last {
			return
		}
	}
}

func (h *Host) takePending(watching *viewer) ([]byte, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	batch := watching.pending
	watching.pending = nil

	return batch, watching.ending
}

func (h *Host) unsubscribe(watched *session, leaving *viewer) {
	h.mu.Lock()
	defer h.mu.Unlock()

	leaving.stop()

	index := slices.Index(watched.viewers, leaving)
	if index >= 0 {
		watched.viewers = slices.Delete(watched.viewers, index, index+1)
	}
}

// replay takes the screen's lock inside Host.mu; nothing takes Host.mu while holding it.
func (watched *session) replay() []byte {
	watched.screenMu.Lock()
	preamble := watched.screen.ModePreamble(watched.scrollback.windowStart())
	watched.screenMu.Unlock()

	return watched.scrollback.contentsAfter(preamble)
}
