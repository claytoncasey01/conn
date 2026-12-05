package sessions

import (
	"context"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	waitingAuth    = "password"
	statusEveryMs  = 2000
	maxStatusReads = 4
)

// rexReport is what Rex last said about a session, in the registry's terms.
type rexReport struct {
	status     string
	waitingFor *string
	stamp      float64
	msg        string
}

func waitingForKind(kind string) *string {
	var waiting string

	switch kind {
	case termapp.KindPermission:
		waiting = waitingPermission
	case termapp.KindQuestion:
		waiting = defaultWaiting
	case termapp.KindAuth:
		waiting = waitingAuth
	default:
		return nil
	}

	return &waiting
}

// A pid is reused and a process can be another program, so only the session's own program counts.
func reportFits(reg Reg, comm string, found *termapp.Status) bool {
	if found.OwnerPID != reg.PID {
		return false
	}

	named := found.OwnerName == comm
	if reg.Version != nil {
		named = named || found.OwnerName == *reg.Version
	}

	if !named {
		return false
	}

	if reg.StartedAt != nil {
		return found.UpdatedAt >= *reg.StartedAt
	}

	return true
}

func reportOf(reg Reg, comm string, found *termapp.Status) *rexReport {
	if found == nil {
		return nil
	}

	if !reportFits(reg, comm, found) {
		return nil
	}

	report := rexReport{status: regIdle, waitingFor: nil, stamp: found.UpdatedAt, msg: ""}

	switch found.State {
	case termapp.StateWorking:
		report.status, report.msg = regBusy, found.Msg
	case termapp.StateBlocked:
		report.status, report.waitingFor = regWaiting, waitingForKind(found.Kind)
	}

	return &report
}

func withRex(file Reg, report *rexReport) Reg {
	if report == nil {
		return file
	}

	reg := file
	stamp := report.stamp
	reg.Status, reg.WaitingFor, reg.StatusUpdatedAt = report.status, report.waitingFor, &stamp

	return reg
}

type statusRead struct {
	pid     string
	session *Session
	found   *termapp.Status
	err     error
}

type statusReads struct {
	at      map[string]float64
	reading map[string]bool
	done    chan statusRead
}

func newStatusReads() statusReads {
	return statusReads{
		at: map[string]float64{}, reading: map[string]bool{},
		done: make(chan statusRead, maxStatusReads),
	}
}

type statusAsk func(ctx context.Context, at termapp.Terminal) (*termapp.Status, error)

func (s *store) readStatuses(ctx context.Context, now float64) {
	for pid := range s.statuses.at {
		if _, found := s.sessions[pid]; !found {
			delete(s.statuses.at, pid)
		}
	}

	keys, runs := s.runKeys()
	detached := context.WithoutCancel(ctx)

	for _, pid := range s.order {
		if len(s.statuses.reading) >= maxStatusReads {
			return
		}

		session := s.sessions[pid]
		if s.statuses.reading[pid] {
			continue
		}

		last, read := s.statuses.at[pid]
		if read && now-last < statusEveryMs {
			continue
		}

		if s.hidden(session, keys, runs) {
			continue
		}

		terminal, status := s.statusOf(session)
		if status == nil {
			continue
		}

		s.statuses.reading[pid], s.statuses.at[pid] = true, now
		go s.readStatus(detached, pid, session, terminal, status)
	}
}

func (s *store) statusOf(session *Session) (termapp.Terminal, statusAsk) {
	terminal := s.terminalOf(session)
	if terminal == nil {
		return termapp.Terminal{}, nil
	}

	return *terminal, s.deps.Terminals.Of(terminal.App).Status
}

func (s *store) readStatus(
	ctx context.Context, pid string, session *Session, terminal termapp.Terminal, status statusAsk,
) {
	found, err := status(ctx, terminal)

	select {
	case s.statuses.done <- statusRead{pid: pid, session: session, found: found, err: err}:
	case <-s.stopped:
	}
}

// A read started before a /clear or an exit is about a session that is gone.
func (s *store) settleStatus(read statusRead) {
	delete(s.statuses.reading, read.pid)

	session := s.sessions[read.pid]
	if session != read.session {
		return
	}

	var report *rexReport
	if read.err == nil {
		report = reportOf(session.file, s.procs[session.file.PID].Comm, read.found)
	}

	s.applyReport(session, report)
}

func (s *store) dropReports() {
	for _, pid := range s.order {
		s.applyReport(s.sessions[pid], nil)
	}
}

func (s *store) applyReport(session *Session, report *rexReport) {
	before := session.rex
	session.rex = report
	session.reg = withRex(session.file, report)

	if reportChanged(before, report) {
		s.version++
	}
}

func reportChanged(before, after *rexReport) bool {
	if before == nil || after == nil {
		return before != after
	}

	if before.status != after.status || before.msg != after.msg {
		return true
	}

	if !sameText(before.waitingFor, after.waitingFor) {
		return true
	}

	return after.status == regWaiting && before.stamp != after.stamp
}
