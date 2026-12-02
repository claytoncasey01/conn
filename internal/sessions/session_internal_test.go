package sessions

import (
	"errors"
	"slices"
	"testing"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/termapp"
)

var errNoEnvironment = errors.New("no such process")

// The ids a cmux terminal's environment holds, and the cmux app's own executable.
const (
	cmuxWorkspace  = "11111111-2222-3333-4444-555555555555"
	cmuxSurface    = "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
	cmuxExecutable = "/Applications/cmux.app/Contents/MacOS/cmux"
)

// The block id a Rex terminal's environment holds, and the Rex app's own executable.
const (
	rexBlock      = "block:01234567-89ab-4cde-8f01-23456789abcd"
	rexExecutable = "/Applications/Rex Server.app/Contents/MacOS/rex"
)

// The process chain the rows walk: the CLI 50, its shell 40, and above it 30.
const (
	cliPID    = 50
	shellPID  = 40
	parentPID = 30
	// grandparentPID is above parentPID, for rows with two apps in the chain.
	grandparentPID = 20
)

// chainOf is a process chain from the CLI up: the CLI under a shell under near, which is under
// far.
func chainOf(near, far Proc) map[float64]Proc {
	procs := chain(near)
	procs[parentPID] = Proc{PPID: grandparentPID, Comm: near.Comm, Path: near.Path}
	procs[grandparentPID] = far

	return procs
}

// chain is a process chain from the CLI up: the CLI under a shell under parent.
func chain(parent Proc) map[float64]Proc {
	return map[float64]Proc{
		cliPID:    {PPID: shellPID, Comm: "claude", Path: "claude"},
		shellPID:  {PPID: parentPID, Comm: "fish", Path: "/opt/homebrew/bin/fish"},
		parentPID: parent,
	}
}

func TestTerminalOf(t *testing.T) {
	t.Parallel()

	cmuxIDs := []string{
		"CMUX_WORKSPACE_ID=" + cmuxWorkspace, "CMUX_SURFACE_ID=" + cmuxSurface,
	}
	underCmuxApp := chain(Proc{PPID: 1, Comm: "cmux", Path: cmuxExecutable})
	cycle := chain(Proc{PPID: cliPID, Comm: "login", Path: "/usr/bin/login"})
	rexIDs := []string{"REX_BLOCK=" + rexBlock}
	both := append(slices.Clone(cmuxIDs), rexIDs...)
	rexProc := Proc{PPID: 1, Comm: "rex", Path: rexExecutable}
	cmuxProc := Proc{PPID: 1, Comm: "cmux", Path: cmuxExecutable}
	rexTerminal := &termapp.Terminal{App: termapp.Rex, Group: rexBlock, Pane: rexBlock}
	cmuxTerminal := &termapp.Terminal{App: termapp.Cmux, Group: cmuxWorkspace, Pane: cmuxSurface}

	tests := []struct {
		name        string
		environment []string
		procs       map[float64]Proc
		hosted      map[float64]pty.ID
		want        *termapp.Terminal
	}{
		{
			"cmux ids, with cmux as an ancestor", cmuxIDs, underCmuxApp, nil,
			&termapp.Terminal{App: termapp.Cmux, Group: cmuxWorkspace, Pane: cmuxSurface},
		},
		{
			"cmux ids, with no cmux ancestor", cmuxIDs,
			chain(Proc{PPID: 1, Comm: "Terminal", Path: "/System/Terminal.app/Terminal"}), nil,
			nil,
		},
		{"an ancestor, but no ids", []string{"HOME=/Users/me"}, underCmuxApp, nil, nil},
		{
			"ids that do not match the pattern",
			[]string{"CMUX_WORKSPACE_ID=workspace-1", "CMUX_SURFACE_ID=surface-1"},
			underCmuxApp, nil, nil,
		},
		{
			"a hosted parent, which stops the walk", cmuxIDs, underCmuxApp,
			map[float64]pty.ID{shellPID: "hosted-1"},
			nil,
		},
		{"a cycle in the process chain", cmuxIDs, cycle, nil, nil},
		{"a Rex block, with Rex as an ancestor", rexIDs, chain(rexProc), nil, rexTerminal},
		{"a Rex block, with no Rex ancestor", rexIDs, underCmuxApp, nil, nil},
		{"both ids, Rex nearer", both, chainOf(rexProc, cmuxProc), nil, rexTerminal},
		{"both ids, cmux nearer", both, chainOf(cmuxProc, rexProc), nil, cmuxTerminal},
		// The nearer app decides which ids count: the other app's ids never stand in for them.
		{"Rex nearer, only cmux ids", cmuxIDs, chainOf(rexProc, cmuxProc), nil, nil},
		{"Rex as an ancestor, no REX_BLOCK", []string{"HOME=/Users/me"}, chain(rexProc), nil, nil},
		{"cmux nearer, only REX_BLOCK", rexIDs, chainOf(cmuxProc, rexProc), nil, nil},
		{
			"a Rex session id, not a block",
			[]string{"REX_BLOCK=session:01234567-89ab-4cde-8f01-23456789abcd"},
			chain(rexProc), nil, nil,
		},
		{
			"a Rex block with a capital letter",
			[]string{"REX_BLOCK=block:01234567-89AB-4cde-8f01-23456789abcd"},
			chain(rexProc), nil, nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// A session keeps its lookup, so each row has a session of its own.
			session := newSession(Reg{
				PID: cliPID, SessionID: "s", Cwd: "/work", Name: nil, Status: "idle",
				WaitingFor: nil, StartedAt: nil, UpdatedAt: nil, StatusUpdatedAt: nil,
			})
			env := func(pid float64) ([]string, error) {
				if pid != cliPID {
					return nil, errNoEnvironment
				}

				return tt.environment, nil
			}

			got := session.terminalOf(tt.procs, env, tt.hosted)

			if (got == nil) != (tt.want == nil) {
				t.Fatalf("terminalOf = %+v, want %+v", got, tt.want)
			}

			if got != nil && *got != *tt.want {
				t.Errorf("terminalOf = %+v, want %+v", *got, *tt.want)
			}
		})
	}
}

// countingEnv is an environment reader that counts its reads.
type countingEnv struct {
	environment []string
	reads       int
}

func (c *countingEnv) read(pid float64) ([]string, error) {
	c.reads++

	if pid != cliPID {
		return nil, errNoEnvironment
	}

	return c.environment, nil
}

func TestTerminalOfAPidMissingFromTheProcessTable(t *testing.T) {
	t.Parallel()

	session := newSession(Reg{
		PID: cliPID, SessionID: "s", Cwd: "/work", Name: nil, Status: "idle",
		WaitingFor: nil, StartedAt: nil, UpdatedAt: nil, StatusUpdatedAt: nil,
	})
	env := &countingEnv{environment: []string{"REX_BLOCK=" + rexBlock}, reads: 0}
	rexProc := Proc{PPID: 1, Comm: "rex", Path: rexExecutable}

	if got := session.terminalOf(map[float64]Proc{}, env.read, nil); got != nil {
		t.Fatalf("terminalOf with no process = %+v, want nil", got)
	}

	if session.looked {
		t.Error("a missing pid marked the session as looked up")
	}

	if env.reads != 0 {
		t.Errorf("environment reads with no process = %d, want 0", env.reads)
	}

	got := session.terminalOf(chain(rexProc), env.read, nil)
	if got == nil || got.App != termapp.Rex {
		t.Errorf("terminalOf once the process is there = %+v, want the Rex terminal", got)
	}
}

func TestTerminalOfIsLookedUpOnce(t *testing.T) {
	t.Parallel()

	session := newSession(Reg{
		PID: cliPID, SessionID: "s", Cwd: "/work", Name: nil, Status: "idle",
		WaitingFor: nil, StartedAt: nil, UpdatedAt: nil, StatusUpdatedAt: nil,
	})
	env := &countingEnv{environment: []string{"REX_BLOCK=" + rexBlock}, reads: 0}
	procs := chain(Proc{PPID: 1, Comm: "rex", Path: rexExecutable})

	first := session.terminalOf(procs, env.read, nil)
	second := session.terminalOf(procs, env.read, nil)

	if first == nil || first != second {
		t.Errorf("second lookup = %p, want the kept %p", second, first)
	}

	if env.reads != 1 {
		t.Errorf("environment reads = %d, want 1", env.reads)
	}
}
