package sessions

import (
	"context"
	"slices"
	"time"

	"github.com/claytoncasey01/conn/internal/codingtool"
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
	heardSessions map[string]*Session
	lastEvent     map[string]sessionEvent
	// The local servers running in each Rex block.
	servers map[string][]termapp.Server
}

type sessionEvent struct {
	session *Session
	at      float64
}

func newRexStream() rexStream {
	return rexStream{
		cancel: nil, events: nil, ready: false, readyAt: 0, beatAt: 0,
		heardSessions: map[string]*Session{}, lastEvent: map[string]sessionEvent{},
		servers: map[string][]termapp.Server{},
	}
}

func (r *rexStream) healthy(now float64) bool {
	return r.ready && now-r.beatAt <= maxHeartbeatGapMs
}

func (r *rexStream) heardRead(pid string, session *Session, startedAt float64) {
	if r.ready && startedAt >= r.readyAt {
		r.heardSessions[pid] = session
	}
}

// A read that began before the stream's last word on its session is older news.
func (r *rexStream) staleRead(read statusRead, startedAt float64) bool {
	last, found := r.lastEvent[read.pid]

	return found && last.session == read.session && startedAt <= last.at
}

func (r *rexStream) forgetGone(sessions map[string]*Session) {
	for pid, session := range r.heardSessions {
		if sessions[pid] != session {
			delete(r.heardSessions, pid)
		}
	}

	for pid, last := range r.lastEvent {
		if sessions[pid] != last.session {
			delete(r.lastEvent, pid)
		}
	}
}

func (s *store) fresh(pid string, now float64) bool {
	session, heard := s.stream.heardSessions[pid]

	return heard && session == s.sessions[pid] && s.stream.healthy(now)
}

// follow runs Rex's stream while a page listens, restarting a quiet one. Another tool's terminal
// is known only from the stream, so it runs with no Claude session in Rex.
func (s *store) follow(ctx context.Context, listening bool) {
	now := s.now()
	running := s.stream.cancel != nil

	if running && s.stream.ready && !s.stream.healthy(now) {
		s.stopFollowing(now)

		running = false
	}

	wanted := listening && s.deps.Follow != nil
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
		for pid, session := range s.stream.heardSessions {
			if session == s.sessions[pid] && session.rex != nil {
				session.rex.heard = now
			}
		}
	}

	s.stream.ready = false
	clear(s.stream.heardSessions)
	clear(s.stream.lastEvent)
	s.forgetServers()
	s.forgetTools()
}

func (s *store) heardEvent(ctx context.Context, event termapp.Event) {
	now := s.now()

	switch event.Kind {
	case termapp.EventReady:
		s.stream.ready, s.stream.readyAt, s.stream.beatAt = true, now, now
		clear(s.stream.heardSessions)
		clear(s.stream.lastEvent)
		s.forgetServers()
		s.heardTools(s.notClaudes(event.Terminals))
	case termapp.EventBeat:
		s.stream.beatAt = now
	case termapp.EventEnded:
		s.streamLost(now)
	case termapp.EventProgram:
		s.rescanUntil = now + rescanMs
	case termapp.EventServers:
		s.heardServers(event)
	case termapp.EventStatus, termapp.EventCleared:
		s.heardChange(ctx, event, now)
	}
}

// A change goes through the same checks as a read; a clear hands the status to the registry.
func (s *store) heardChange(ctx context.Context, event termapp.Event, now float64) {
	pid, session, found := s.claudeIn(event.Block)
	if !found || anotherTool(event, session) {
		s.heardTool(event)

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
	s.stream.heardSessions[pid] = session
	s.stream.lastEvent[pid] = sessionEvent{session: session, at: now}

	if report != nil && report.status == regWaiting {
		s.readAskNow(ctx, pid, now)
	}
}

// An event can wait in the channel while a read settles, so it may be older than the read.
func olderThanRead(report, current *rexReport) bool {
	return current != nil && current.byRead && report.stamp < current.stamp
}

func (s *store) claudeIn(block string) (string, *Session, bool) {
	return s.shownInRex(func(terminal termapp.Terminal) bool { return terminal.Pane == block })
}

func (s *store) notClaudes(terminals []termapp.Event) []termapp.Event {
	return slices.DeleteFunc(slices.Clone(terminals), func(terminal termapp.Event) bool {
		_, session, found := s.claudeIn(terminal.Block)

		return found && !anotherTool(terminal, session)
	})
}

// A tool the session's own program does not run has taken its terminal since the last read.
func anotherTool(event termapp.Event, session *Session) bool {
	listed := event.Kind == termapp.EventStatus && codingtool.IsListed(event.Status.App)

	return listed && event.Status.OwnerPID != session.file.PID
}

// shownInRex is the first shown session in Rex whose terminal matches.
func (s *store) shownInRex(matches func(terminal termapp.Terminal) bool) (string, *Session, bool) {
	known := s.knownRuns()

	for _, pid := range s.order {
		session := s.sessions[pid]

		terminal := s.terminalOf(session)
		if terminal == nil || terminal.App != termapp.Rex || !matches(*terminal) {
			continue
		}

		if !s.hidden(session, known) {
			return pid, session, true
		}
	}

	return "", nil, false
}
