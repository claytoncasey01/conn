package sessions

import (
	"context"
	"math"
	"strings"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	askLines   = 80
	askEveryMs = 2000
	maxReads   = 4
)

// The raw field is compared, so an entry without waitingFor loses its buttons: that fails safe.
func waitingFor(kind string) (string, bool) {
	switch kind {
	case ask.KindPermission:
		return waitingPermission, true
	case ask.KindQuestion:
		return defaultWaiting, true
	}

	return "", false
}

type seen struct {
	sessionID string
	stamp     float64
	ask       *ask.Ask
	since     *float64
	readAt    float64
}

type answeredPrompt struct {
	sessionID string
	stamp     float64
	id        string
}

type askRead struct {
	pid     string
	session *Session
	stamp   float64
	screen  *string
	now     float64
}

func statusStamp(reg Reg) float64 {
	if reg.StatusUpdatedAt != nil {
		return *reg.StatusUpdatedAt
	}

	return valueOr(reg.UpdatedAt, 0)
}

// SharedAsk is an ask shown as text only, never as something to click.
func SharedAsk(found *ask.Ask, stamp float64) *ask.Ask {
	shared := *found
	shared.Kind = ask.KindUnknown
	shared.Options = []ask.Option{}
	shared.ID = ask.ID(ask.KindUnknown, found.Title, found.Text, shared.Options, stamp)

	return &shared
}

func (s *store) readAsks(ctx context.Context, now float64) {
	s.forgetAsks()
	s.readHostedAsks(now)

	ready := s.dueReads(now)

	js.Sort(ready, func(left, right dueRead) float64 {
		if left.readAt == right.readAt {
			return 0
		}

		if left.readAt < right.readAt {
			return -1
		}

		return 1
	})

	detached := context.WithoutCancel(ctx)

	for _, next := range ready[:min(len(ready), max(0, maxReads-len(s.reading)))] {
		s.reading[next.pid] = true
		go s.readScreen(detached, next, now)
	}
}

type dueRead struct {
	pid       string
	session   *Session
	processID float64
	stamp     float64
	terminal  termapp.Terminal
	readAt    float64
}

func (s *store) dueReads(now float64) []dueRead {
	keys, runs := s.runKeys()
	ready := []dueRead{}

	for _, pid := range s.order {
		if due, found := s.dueRead(pid, now, keys, runs, true); found {
			ready = append(ready, due)
		}
	}

	return ready
}

// A read due now skips the gap since the last one, as for a prompt Rex just reported.
func (s *store) readAskNow(ctx context.Context, pid string, now float64) {
	if len(s.reading) >= maxReads {
		return
	}

	keys, runs := s.runKeys()

	due, found := s.dueRead(pid, now, keys, runs, false)
	if !found {
		return
	}

	s.reading[pid] = true
	go s.readScreen(context.WithoutCancel(ctx), due, now)
}

func (s *store) dueRead(
	pid string, now float64, keys map[string]bool, runs []Run, gap bool,
) (dueRead, bool) {
	session := s.sessions[pid]
	if session.reg.Status != regWaiting || s.reading[pid] || s.hidden(session, keys, runs) {
		return dueRead{}, false
	}

	terminal := s.terminalOf(session)
	if terminal == nil {
		return dueRead{}, false
	}

	readAt := negativeInfinity()
	if last, found := s.asks[pid]; found {
		readAt = last.readAt
	}

	if gap && now-readAt < askEveryMs {
		return dueRead{}, false
	}

	return dueRead{
		pid: pid, session: session, processID: session.reg.PID,
		stamp: statusStamp(session.reg), terminal: *terminal, readAt: readAt,
	}, true
}

func (s *store) forgetAsks() {
	for pid, last := range s.asks {
		session, found := s.sessions[pid]
		if !found {
			delete(s.asks, pid)

			continue
		}

		if session.reg.Status != regWaiting {
			delete(s.asks, pid)

			continue
		}

		if session.reg.SessionID != last.sessionID {
			delete(s.asks, pid)
		}
	}

	for pid, tomb := range s.answered {
		session, found := s.sessions[pid]
		if !found {
			delete(s.answered, pid)

			continue
		}

		if session.reg.Status != regWaiting {
			delete(s.answered, pid)

			continue
		}

		if session.reg.SessionID != tomb.sessionID {
			delete(s.answered, pid)

			continue
		}

		if statusStamp(session.reg) != tomb.stamp {
			delete(s.answered, pid)
		}
	}
}

// Suspended or exiting, the surface shows the shell, whose text could draw a fake dialog.
func (s *store) readScreen(ctx context.Context, due dueRead, now float64) {
	result := askRead{pid: due.pid, session: due.session, stamp: due.stamp, screen: nil, now: now}

	if s.ownsTerminal(ctx, due.processID) {
		read := s.deps.Terminals.Of(due.terminal.App).Read(ctx, due.terminal, askLines)
		if read.Err == nil {
			result.screen = &read.Stdout
		}
	}

	select {
	case s.askDone <- result:
	case <-s.stopped:
	}
}

func (s *store) ownsTerminal(ctx context.Context, pid float64) bool {
	stat, ended, err := s.statOf(ctx, pid)
	if err != nil {
		return false
	}

	if ended {
		return false
	}

	return ask.OwnsTerminal(stat)
}

func (s *store) screenRead(result askRead) {
	delete(s.reading, result.pid)

	if s.sessions[result.pid] != result.session {
		return
	}

	if result.session.reg.Status != regWaiting {
		return
	}

	if statusStamp(result.session.reg) != result.stamp {
		return
	}

	var found *ask.Ask
	if result.screen != nil {
		found = s.screenAsk(result.pid, result.session, *result.screen, result.stamp)
	}

	s.record(result.pid, result.session, result.stamp, found, result.now)
}

// A transient frame while the terminal redraws must not replace the answered prompt.
func (s *store) screenAsk(pid string, session *Session, screen string, stamp float64) *ask.Ask {
	found := ask.Parse(screen, stamp)
	if found != nil {
		return found
	}

	if s.tombstone(pid, session, stamp) != "" {
		return nil
	}

	return ask.Unread(screen, stamp)
}

func (s *store) tombstone(pid string, session *Session, stamp float64) string {
	tomb, found := s.answered[pid]
	if !found {
		return ""
	}

	if tomb.sessionID != session.reg.SessionID {
		return ""
	}

	if tomb.stamp != stamp {
		return ""
	}

	return tomb.id
}

func (s *store) justAnswered(pid string, session *Session, stamp float64, askID string) bool {
	answered := s.tombstone(pid, session, stamp)
	if answered == "" {
		return false
	}

	return baseID(answered) == baseID(askID)
}

func (s *store) record(pid string, session *Session, stamp float64, parsed *ask.Ask, now float64) {
	sessionID := session.reg.SessionID
	prev, had := s.asks[pid]
	same := false

	if had {
		if prev.sessionID == sessionID {
			same = prev.stamp == stamp
		}
	}

	var since *float64
	if same {
		since = prev.since
	}

	found := parsed
	if found != nil {
		if since == nil {
			began := waitBegan(stamp, now)
			since = &began
		}

		copied := *found
		copied.Since = *since
		found = &copied
	}

	s.asks[pid] = seen{sessionID: sessionID, stamp: stamp, ask: found, since: since, readAt: now}

	var before *ask.Ask
	if same {
		before = prev.ask
	}

	if askKey(before) != askKey(found) {
		s.version++
	}
}

// It is when the registry last changed status, not when this dashboard first looked.
func waitBegan(stamp, now float64) float64 {
	if stamp <= 0 {
		return now
	}

	if stamp > now {
		return now
	}

	return stamp
}

func askKey(found *ask.Ask) string {
	if found == nil {
		return ""
	}

	return found.ID + nul + found.Kind + nul + found.Text
}

func (s *store) askFor(pid string, session *Session, found *ask.Ask, shared *bool) *ask.Ask {
	if found == nil {
		return nil
	}

	misnamed := sameText(session.reg.WaitingFor, new(waitingAuth))
	if wants, named := waitingFor(found.Kind); named {
		misnamed = !sameText(session.reg.WaitingFor, &wants)
	}

	if shared == nil {
		sharing := false
		if terminal := s.terminalOf(session); terminal != nil {
			sharing = s.sharesWorkspace(pid, *terminal, true)
		}

		shared = &sharing
	}

	if misnamed {
		return SharedAsk(found, statusStamp(session.reg))
	}

	if *shared {
		return SharedAsk(found, statusStamp(session.reg))
	}

	return found
}

func (s *store) askOf(pid string, session *Session) *ask.Ask {
	if session.reg.Status != regWaiting {
		return nil
	}

	last, found := s.asks[pid]
	if !found {
		return nil
	}

	if last.sessionID != session.reg.SessionID {
		return nil
	}

	if last.stamp != statusStamp(session.reg) {
		return nil
	}

	return s.askFor(pid, session, last.ask, nil)
}

// A session whose terminal has not been looked up yet counts as sharing it.
func (s *store) sharesWorkspace(pid string, terminal termapp.Terminal, lookup bool) bool {
	for _, other := range s.order {
		if other == pid {
			continue
		}

		session := s.sessions[other]
		if session.hosted != "" {
			continue
		}

		theirs := session.terminal

		if lookup {
			theirs = s.terminalOf(session)
		} else if !session.looked {
			return true
		}

		if theirs == nil {
			continue
		}

		if theirs.App == terminal.App && theirs.Group == terminal.Group {
			return true
		}
	}

	return false
}

// ps exits 1 and prints nothing for an ended process; any other failure is an error.
func (s *store) statOf(ctx context.Context, pid float64) (string, bool, error) {
	result := s.deps.Stat(ctx, pid)
	if result.Err == nil {
		return js.Trim(result.Stdout), false, nil
	}

	if result.Code == 1 {
		if js.Trim(result.Stdout) == "" {
			return "", true, nil
		}
	}

	return "", false, result.Err
}

// It is never the screen or the command line, which holds the ids and an answer's text.
func appError(result run.Result) string {
	line, _, _ := strings.Cut(js.Trim(result.Stderr), "\n")
	line = js.Cut(line, appErrorUnits)

	if line != "" {
		return line
	}

	if result.Killed {
		return "it did not answer in time"
	}

	return "it failed and said nothing"
}

const appErrorUnits = 200

func negativeInfinity() float64 { return math.Inf(-1) }
