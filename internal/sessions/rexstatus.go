package sessions

import (
	"cmp"
	"context"
	"slices"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	waitingAuth    = "password"
	statusEveryMs  = 2000
	maxStatusReads = 4
	maxReportAgeMs = 3 * statusEveryMs
)

// rexReport is what Rex last said about a session, in the registry's terms.
type rexReport struct {
	status     string
	waitingFor *string
	stamp      float64
	message    string
	heard      float64
	byRead     bool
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
	if found.OwnerPID != reg.PID || found.OwnerName == "" {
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

func reportOf(reg Reg, comm string, found *termapp.Status, heard float64) *rexReport {
	if found == nil {
		return nil
	}

	if !reportFits(reg, comm, found) {
		return nil
	}

	report := rexReport{
		status: regIdle, waitingFor: nil, stamp: found.UpdatedAt, message: "", heard: heard,
		byRead: false,
	}

	report.status, report.waitingFor = statusOf(found.State, found.Kind)
	if report.status == regBusy {
		report.message = found.Message
	}

	return &report
}

// statusOf is the session status a terminal's state means, and what a blocked program waits on.
func statusOf(state, kind string) (string, *string) {
	switch state {
	case termapp.StateWorking:
		return regBusy, nil
	case termapp.StateBlocked:
		return regWaiting, waitingForKind(kind)
	default:
		return regIdle, nil
	}
}

func withRex(file Reg, report *rexReport) Reg {
	if report == nil {
		return file
	}

	reg := file
	stamp := report.stamp
	reg.Status, reg.WaitingFor, reg.StatusUpdatedAt = report.status, report.waitingFor, &stamp

	if report.status == regWaiting {
		reg.WaitingFor = strictestReason(file, report.waitingFor)
	}

	return reg
}

// When the file also says the session waits, a reason it keeps in the terminal stays.
func strictestReason(file Reg, reported *string) *string {
	if sameText(reported, new(waitingAuth)) {
		return reported
	}

	if file.Status == regWaiting && terminalOnly(file.WaitingFor) {
		return file.WaitingFor
	}

	return reported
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

type dueStatus struct {
	pid      string
	session  *Session
	terminal termapp.Terminal
	status   statusAsk
	readAt   float64
}

func (s *store) readStatuses(ctx context.Context, now float64) {
	for pid := range s.statuses.at {
		if _, found := s.sessions[pid]; !found {
			delete(s.statuses.at, pid)
		}
	}

	s.stream.forgetGone(s.sessions)

	known := s.knownRuns()
	s.expireReports(now, known)

	due := s.dueStatuses(now, known)
	slices.SortStableFunc(due, func(left, right dueStatus) int {
		return cmp.Compare(left.readAt, right.readAt)
	})

	detached := context.WithoutCancel(ctx)

	for _, next := range due[:min(len(due), max(0, maxStatusReads-len(s.statuses.reading)))] {
		s.statuses.reading[next.pid], s.statuses.at[next.pid] = true, now

		go s.readStatus(detached, next)
	}
}

// A report no read can refresh is dropped, so the registry decides rather than an old report.
func (s *store) expireReports(now float64, known knownRuns) {
	for _, pid := range s.order {
		session := s.sessions[pid]

		stale := session.rex != nil && now-session.rex.heard > maxReportAgeMs
		if stale && !s.fresh(pid, now) {
			s.applyReport(session, nil)
		}

		if s.statuses.reading[pid] {
			continue
		}

		if _, status := s.statusOf(session); status == nil || s.hidden(session, known) {
			s.applyReport(session, nil)
		}
	}
}

func (s *store) dueStatuses(now float64, known knownRuns) []dueStatus {
	due := []dueStatus{}

	for _, pid := range s.order {
		session := s.sessions[pid]
		if s.statuses.reading[pid] || s.fresh(pid, now) {
			continue
		}

		terminal, status := s.statusOf(session)
		if status == nil || s.hidden(session, known) {
			continue
		}

		readAt, read := s.statuses.at[pid]
		if !read {
			readAt = negativeInfinity()
		}

		if now-readAt >= statusEveryMs {
			due = append(due, dueStatus{
				pid: pid, session: session, terminal: terminal, status: status, readAt: readAt,
			})
		}
	}

	return due
}

func (s *store) statusOf(session *Session) (termapp.Terminal, statusAsk) {
	terminal := s.terminalOf(session)
	if terminal == nil {
		return termapp.Terminal{}, nil
	}

	return *terminal, s.deps.Terminals.Of(terminal.App).Status
}

func (s *store) readStatus(ctx context.Context, due dueStatus) {
	found, err := due.status(ctx, due.terminal)
	read := statusRead{
		pid: due.pid, session: due.session, found: found, err: err,
	}

	select {
	case s.statuses.done <- read:
	case <-s.stopped:
	}
}

// A read started before a /clear or an exit is about a session that is gone.
func (s *store) settleStatus(read statusRead, listening bool) {
	delete(s.statuses.reading, read.pid)

	session := s.sessions[read.pid]
	if session != read.session {
		return
	}

	// One failed call keeps the last report until it expires, so a blip does not flip the status.
	if read.err != nil && listening {
		return
	}

	var report *rexReport
	if listening {
		report = reportOf(session.file, s.procs[session.file.PID].Comm, read.found, s.now())
	}

	// Only one read of a session runs at a time, so its start is still the last one recorded.
	startedAt := s.statuses.at[read.pid]
	if s.stream.staleRead(read, startedAt) && !newerThan(report, session.rex) {
		return
	}

	if report != nil {
		report.byRead = true
	}

	s.applyReport(session, report)

	if read.err == nil && listening {
		s.stream.heardRead(read.pid, session, startedAt)
	}
}

// A clear and a missing status have no updated_at, so only two reports can be compared.
func newerThan(report, current *rexReport) bool {
	return report != nil && current != nil && report.stamp > current.stamp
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

	if before.status != after.status || before.message != after.message {
		return true
	}

	if !sameText(before.waitingFor, after.waitingFor) {
		return true
	}

	return after.status == regWaiting && before.stamp != after.stamp
}
