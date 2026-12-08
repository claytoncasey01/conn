package sessions

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	reportPID     = 8518
	reportVersion = "2.1.333"
	reportComm    = "claude"
)

var errReadFailed = errors.New("rex failed")

func reportedReg() Reg {
	return Reg{
		PID: reportPID, SessionID: "s1", Cwd: "/work", Name: new("fix"), Status: regBusy,
		WaitingFor: nil, StartedAt: new(float64(1000)), UpdatedAt: new(float64(1500)),
		StatusUpdatedAt: new(float64(1500)), Version: new(reportVersion),
	}
}

func reported(change func(status *termapp.Status)) *termapp.Status {
	status := termapp.Status{
		State: termapp.StateWorking, Kind: "", Message: "", OwnerPID: reportPID,
		OwnerName: reportVersion, UpdatedAt: 2000,
	}
	change(&status)

	return &status
}

func describeReport(report *rexReport) string {
	if report == nil {
		return "none"
	}

	waiting := "nil"
	if report.waitingFor != nil {
		waiting = *report.waitingFor
	}

	return fmt.Sprintf("%s/%s/%q/%v", report.status, waiting, report.message, report.stamp)
}

func TestReportOf(t *testing.T) {
	t.Parallel()

	blocked := func(kind string) func(status *termapp.Status) {
		return func(status *termapp.Status) {
			status.State, status.Kind = termapp.StateBlocked, kind
		}
	}
	state := func(name string) func(status *termapp.Status) {
		return func(status *termapp.Status) { status.State, status.Message = name, "thinking" }
	}
	working := func(status *termapp.Status) { status.Message = "Running the Go tests" }
	noVersion := func(reg *Reg) { reg.Version = nil }
	noStart := func(reg *Reg) { reg.StartedAt = nil }
	same := func(*Reg) {}

	tests := []struct {
		name   string
		reg    func(reg *Reg)
		status *termapp.Status
		want   string
	}{
		{"working", same, reported(working), `busy/nil/"Running the Go tests"/2000`},
		{"permission", same, reported(blocked("permission")), `waiting/permission prompt/""/2000`},
		{"question", same, reported(blocked("question")), `waiting/input needed/""/2000`},
		{"auth", same, reported(blocked("auth")), `waiting/password/""/2000`},
		{"no kind", same, reported(blocked("")), `waiting/nil/""/2000`},
		{"unknown kind", same, reported(blocked("sudo")), `waiting/nil/""/2000`},
		{"idle", same, reported(state("idle")), `idle/nil/""/2000`},
		{"done", same, reported(state("done")), `idle/nil/""/2000`},
		{"error", same, reported(state("error")), `idle/nil/""/2000`},
		{"unknown state", same, reported(state("sleeping")), `idle/nil/""/2000`},
		{"no record", same, nil, "none"},
		{
			"another pid", same,
			reported(func(status *termapp.Status) { status.OwnerPID = 9999 }), "none",
		},
		{
			"another name", same,
			reported(func(status *termapp.Status) { status.OwnerName = "zsh" }), "none",
		},
		{
			"the process name", same,
			reported(func(status *termapp.Status) { status.OwnerName = reportComm }),
			`busy/nil/""/2000`,
		},
		{"no version", noVersion, reported(func(*termapp.Status) {}), "none"},
		{
			"before the session started", same,
			reported(func(status *termapp.Status) { status.UpdatedAt = 999 }), "none",
		},
		{
			"no start time", noStart,
			reported(func(status *termapp.Status) { status.UpdatedAt = 999 }), `busy/nil/""/999`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg := reportedReg()
			tt.reg(&reg)

			got := describeReport(reportOf(reg, reportComm, tt.status, 0))
			if got != tt.want {
				t.Errorf("report = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestAnUnnamedOwnerIsNotTheSession(t *testing.T) {
	t.Parallel()

	unnamed := reported(func(status *termapp.Status) { status.OwnerName = "" })

	if got := describeReport(reportOf(reportedReg(), "", unnamed, 0)); got != "none" {
		t.Errorf("report = %s, want none", got)
	}
}

func describeReg(reg Reg) string {
	text := func(value *string) string {
		if value == nil {
			return "nil"
		}

		return *value
	}
	number := func(value *float64) string {
		if value == nil {
			return "nil"
		}

		return fmt.Sprint(*value)
	}

	return fmt.Sprintf("%v %s %s %s %s %s %s %s %s %s", reg.PID, reg.SessionID, reg.Cwd,
		text(reg.Name), reg.Status, text(reg.WaitingFor), number(reg.StartedAt),
		number(reg.UpdatedAt), number(reg.StatusUpdatedAt), text(reg.Version))
}

func TestWithRex(t *testing.T) {
	t.Parallel()

	waitingFile := reportedReg()
	waitingFile.Status, waitingFile.WaitingFor = regWaiting, new("input needed")
	permissionFile := reportedReg()
	permissionFile.Status, permissionFile.WaitingFor = regWaiting, new(waitingPermission)
	sandboxFile := reportedReg()
	sandboxFile.Status, sandboxFile.WaitingFor = regWaiting, new("sandbox request")
	blocked := func(waiting *string) *rexReport {
		return &rexReport{status: regWaiting, waitingFor: waiting, stamp: 2000, message: ""}
	}

	tests := []struct {
		name   string
		file   Reg
		report *rexReport
		want   string
	}{
		{"no report", reportedReg(), nil, "8518 s1 /work fix busy nil 1000 1500 1500 2.1.333"},
		{
			"waiting", reportedReg(),
			&rexReport{
				status: regWaiting, waitingFor: new("permission prompt"), stamp: 2000, message: "",
			},
			"8518 s1 /work fix waiting permission prompt 1000 1500 2000 2.1.333",
		},
		{
			"busy over a waiting file", waitingFile,
			&rexReport{status: regBusy, waitingFor: nil, stamp: 2000, message: "Running"},
			"8518 s1 /work fix busy nil 1000 1500 2000 2.1.333",
		},
		{
			"a permission over a terminal-only file", sandboxFile, blocked(new(waitingPermission)),
			"8518 s1 /work fix waiting sandbox request 1000 1500 2000 2.1.333",
		},
		{
			"no kind over a terminal-only file", sandboxFile, blocked(nil),
			"8518 s1 /work fix waiting sandbox request 1000 1500 2000 2.1.333",
		},
		{
			"a password over a terminal-only file", sandboxFile, blocked(new(waitingAuth)),
			"8518 s1 /work fix waiting password 1000 1500 2000 2.1.333",
		},
		{
			"a question over a permission file", permissionFile, blocked(new(defaultWaiting)),
			"8518 s1 /work fix waiting permission prompt 1000 1500 2000 2.1.333",
		},
		{
			"a permission over an answerable file", waitingFile, blocked(new(waitingPermission)),
			"8518 s1 /work fix waiting permission prompt 1000 1500 2000 2.1.333",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			before := describeReg(tt.file)

			got := describeReg(withRex(tt.file, tt.report))
			if got != tt.want {
				t.Errorf("reg = %s, want %s", got, tt.want)
			}

			if describeReg(tt.file) != before {
				t.Errorf("the file's record changed to %s", describeReg(tt.file))
			}
		})
	}
}

func TestParseRegVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		want    string
	}{
		{"a version", `,"version":"2.1.333"`, "2.1.333"},
		{"no version", ``, "nil"},
		{"a version that is a number", `,"version":2`, "nil"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reg, valid := parseReg([]byte(`{"pid":1,"sessionId":"s","cwd":"/"` + tt.version + `}`))
			if !valid {
				t.Fatal("the record did not parse")
			}

			got := "nil"
			if reg.Version != nil {
				got = *reg.Version
			}

			if got != tt.want {
				t.Errorf("version = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestSettleKeepsOnlyAReadOfTheCurrentSession(t *testing.T) {
	t.Parallel()

	blocked := reported(func(status *termapp.Status) {
		status.State, status.Kind = termapp.StateBlocked, termapp.KindPermission
	})

	tests := []struct {
		name  string
		stale bool
		want  string
	}{
		{"the session read", false, regWaiting},
		{"a session the process has left", true, regBusy},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := Deps{}
			deps.Now = time.Now
			state := newStore(deps, func() int64 { return 0 }, nil)
			current := newSession(reportedReg())
			key := current.reg.key()
			read := current

			if tt.stale {
				left := reportedReg()
				left.SessionID = "s0"
				read = newSession(left)
			}

			state.sessions[key] = current
			state.order = []string{key}
			state.procs[reportPID] = Proc{PPID: 1, Comm: reportComm, Path: ""}
			state.statuses.reading[key] = true

			state.settleStatus(statusRead{pid: key, session: read, found: blocked, err: nil}, true)

			if current.reg.Status != tt.want {
				t.Errorf("status = %s, want %s", current.reg.Status, tt.want)
			}

			if state.statuses.reading[key] {
				t.Error("the read is still marked in flight")
			}
		})
	}
}

func TestAReportThatCannotBeRefreshedIsDropped(t *testing.T) {
	t.Parallel()

	report := func(heard float64) *rexReport {
		return &rexReport{
			status: regWaiting, waitingFor: new(waitingPermission), stamp: 2000, message: "",
			heard: heard,
		}
	}

	tests := []struct {
		name     string
		inFlight bool
		heard    float64
		want     string
	}{
		{"no terminal to read", false, 9000, regBusy},
		{"no read settled for too long", true, 1000, regBusy},
		{"a read in flight, heard lately", true, 9000, regWaiting},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := Deps{}
			deps.Hooks.Runs = func() []Run { return nil }
			state := newStore(deps, func() int64 { return 0 }, nil)
			session := newSession(reportedReg())
			key := session.reg.key()

			state.sessions[key] = session
			state.order = []string{key}

			if tt.inFlight {
				state.statuses.reading[key] = true
			}

			state.applyReport(session, report(tt.heard))

			state.readStatuses(t.Context(), 10_000)

			if session.reg.Status != tt.want {
				t.Errorf("status = %s, want %s", session.reg.Status, tt.want)
			}
		})
	}
}

func TestAFailedReadKeepsTheReportUntilItExpires(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		found *termapp.Status
		err   error
		want  string
	}{
		{"a failed call", nil, errReadFailed, regWaiting},
		{"no record", nil, nil, regBusy},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := Deps{}
			deps.Now = time.Now
			state := newStore(deps, func() int64 { return 0 }, nil)
			session := newSession(reportedReg())
			key := session.reg.key()

			state.sessions[key] = session
			state.order = []string{key}
			state.applyReport(session, &rexReport{
				status: regWaiting, waitingFor: new(waitingPermission), stamp: 2000, message: "",
				heard: 9000,
			})

			state.settleStatus(statusRead{pid: key, session: session, found: tt.found, err: tt.err},
				true)

			if session.reg.Status != tt.want {
				t.Errorf("status = %s, want %s", session.reg.Status, tt.want)
			}
		})
	}
}

func TestAReadSettledWithNoPageIsDropped(t *testing.T) {
	t.Parallel()

	deps := Deps{}
	deps.Now = time.Now
	state := newStore(deps, func() int64 { return 0 }, nil)
	session := newSession(reportedReg())
	key := session.reg.key()
	blocked := reported(func(status *termapp.Status) { status.State = termapp.StateBlocked })

	state.sessions[key] = session
	state.order = []string{key}
	state.procs[reportPID] = Proc{PPID: 1, Comm: reportComm, Path: ""}

	state.settleStatus(statusRead{pid: key, session: session, found: blocked, err: nil}, false)

	if session.reg.Status != regBusy {
		t.Errorf("status = %s, want %s", session.reg.Status, regBusy)
	}
}
