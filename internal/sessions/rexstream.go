package sessions

import (
	"context"
	"time"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	maxHeartbeatGapMs = float64(termapp.MaxBeatGap / time.Millisecond)
	maxEvents         = 64
)

// rexStream is Rex's event stream as the loop knows it; events is nil while it is not followed.
type rexStream struct {
	cancel  context.CancelFunc
	events  chan termapp.Event
	ready   bool
	readyAt float64
	beatAt  float64
	// The sessions heard since ready, by a read or an event: their status needs no poll.
	// A /clear keeps the pid for another session, so the session itself is kept.
	heard   map[string]*Session
	eventAt map[string]sessionEvent
}

type sessionEvent struct {
	session *Session
	at      float64
}

func newRexStream() rexStream {
	return rexStream{
		cancel: nil, events: nil, ready: false, readyAt: 0, beatAt: 0,
		heard: map[string]*Session{}, eventAt: map[string]sessionEvent{},
	}
}

func (r *rexStream) healthy(now float64) bool {
	return r.ready && now-r.beatAt <= maxHeartbeatGapMs
}

func (r *rexStream) heardRead(pid string, session *Session, startedAt float64) {
	if r.ready && startedAt >= r.readyAt {
		r.heard[pid] = session
	}
}

// A read that began before the stream's last word on its session is older news.
func (r *rexStream) newer(read statusRead) bool {
	last, found := r.eventAt[read.pid]

	return found && last.session == read.session && read.startedAt <= last.at
}

func (r *rexStream) forgetGone(sessions map[string]*Session) {
	for pid, session := range r.heard {
		if sessions[pid] != session {
			delete(r.heard, pid)
		}
	}

	for pid, last := range r.eventAt {
		if sessions[pid] != last.session {
			delete(r.eventAt, pid)
		}
	}
}

func (s *store) fresh(pid string, now float64) bool {
	session, heard := s.stream.heard[pid]

	return heard && session == s.sessions[pid] && s.stream.healthy(now)
}

// follow runs Rex's stream while a page and a shown Rex session need it, restarting a quiet one.
func (s *store) follow(ctx context.Context, listening bool) {
	now := s.now()
	running := s.stream.cancel != nil

	if running && s.stream.ready && !s.stream.healthy(now) {
		s.stopFollowing(now)

		running = false
	}

	wanted := listening && s.deps.Follow != nil && s.inRex()
	if wanted == running {
		return
	}

	if !wanted {
		s.stopFollowing(now)

		return
	}

	following, cancel := context.WithCancel(ctx)
	events := make(chan termapp.Event, maxEvents)
	s.stream.cancel, s.stream.events = cancel, events

	go s.deps.Follow(following, events)
}

func (s *store) inRex() bool {
	keys, runs := s.runKeys()

	for _, pid := range s.order {
		session := s.sessions[pid]

		terminal := s.terminalOf(session)
		if terminal == nil || terminal.App != termapp.Rex {
			continue
		}

		if !s.hidden(session, keys, runs) {
			return true
		}
	}

	return false
}

// Nothing the old stream still sends is read: its channel is dropped with it.
func (s *store) stopFollowing(now float64) {
	if s.stream.cancel != nil {
		s.stream.cancel()
	}

	s.stream.cancel, s.stream.events = nil, nil
	s.streamLost(now)
}

// A report the stream kept fresh gets the usual time for a poll to refresh it, once.
func (s *store) streamLost(now float64) {
	if s.stream.ready {
		for pid, session := range s.stream.heard {
			if session == s.sessions[pid] && session.rex != nil {
				session.rex.heard = now
			}
		}
	}

	s.stream.ready = false
	clear(s.stream.heard)
	clear(s.stream.eventAt)
}

func (s *store) heardEvent(ctx context.Context, event termapp.Event) {
	now := s.now()

	switch event.Kind {
	case termapp.EventReady:
		s.stream.ready, s.stream.readyAt, s.stream.beatAt = true, now, now
		clear(s.stream.heard)
		clear(s.stream.eventAt)
	case termapp.EventBeat:
		s.stream.beatAt = now
	case termapp.EventEnded:
		s.streamLost(now)
	case termapp.EventStatus, termapp.EventCleared:
		s.heardChange(ctx, event, now)
	}
}

// A change goes through the same checks as a read; a clear hands the status to the registry.
func (s *store) heardChange(ctx context.Context, event termapp.Event, now float64) {
	pid, session, found := s.sessionInBlock(event.Block)
	if !found {
		return
	}

	var report *rexReport

	if event.Kind == termapp.EventStatus {
		report = reportOf(session.file, s.procs[session.file.PID].Comm, event.Status, now)
		if report == nil || olderThanRead(report, session.rex) {
			return
		}
	}

	s.applyReport(session, report)
	s.stream.heard[pid] = session
	s.stream.eventAt[pid] = sessionEvent{session: session, at: now}

	if report != nil && report.status == regWaiting {
		s.readAskNow(ctx, pid, now)
	}
}

// An event can wait in the channel while a read settles, so it may be older than the read.
func olderThanRead(report, current *rexReport) bool {
	return current != nil && current.byRead && report.stamp < current.stamp
}

func (s *store) sessionInBlock(block string) (string, *Session, bool) {
	keys, runs := s.runKeys()

	for _, pid := range s.order {
		session := s.sessions[pid]

		terminal := s.terminalOf(session)
		if terminal == nil || terminal.App != termapp.Rex || terminal.Pane != block {
			continue
		}

		if s.hidden(session, keys, runs) {
			return "", nil, false
		}

		return pid, session, true
	}

	return "", nil, false
}
