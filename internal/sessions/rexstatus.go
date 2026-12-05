package sessions

import "github.com/claytoncasey01/conn/internal/termapp"

const waitingAuth = "password"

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
