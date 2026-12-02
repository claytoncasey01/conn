package sessions

import (
	"errors"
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

// The process chain the rows walk: the CLI 50, its shell 40, and above it 30.
const (
	cliPID    = 50
	shellPID  = 40
	parentPID = 30
)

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
