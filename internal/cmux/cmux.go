// Package cmux is the cmux terminal app: it starts a command in a new cmux workspace, and does
// what Conn does with a session's terminal there (paste, type, press Enter, read, focus, close),
// as the shapes in termapp. The command cmux types is run by a shell, so everything that goes
// into one here is written by argv.ShellLine, and a name is first made safe by
// sessionarg.SafeName.
package cmux

import (
	"context"
	"strconv"
	"time"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	errorUnits = 400
	timeout    = 20 * time.Second
	maxOutput  = 8 << 20

	// opsTimeout bounds one call of Ops.
	opsTimeout = 10 * time.Second
	// opsMaxOutputBytes caps what one call of Ops may print.
	opsMaxOutputBytes = 1 << 20

	// workspace is the cmux command that creates, selects and closes workspaces.
	workspace = "workspace"
)

// textNotTypable is why a command was not handed to cmux.
const textNotTypable = "the command (the program and its arguments, the session's name " +
	"among them) holds a character other than printable ASCII, which cmux would type into a " +
	"shell: open sessions inside Conn instead"

// Open starts the program and arguments args in a new cmux workspace in cwd, without focusing
// it, with the cmux program bin. cmux types a command line, so args are written as one line by
// argv.ShellLine; a line holding a byte other than printable ASCII is not handed to cmux, which
// types it into a shell. Only the command is checked: the folder is handed to cmux as its --cwd
// argument, not as part of the command, so Conn types nothing with it. Whether cmux itself types
// a cd with it is cmux's own (cmux was not available to check). When cmux fails the person gets
// the command to paste: the folder through argv.ShellLine, so it is one word whatever it holds,
// unless the line holds a byte other than printable ASCII (argv.PastableLine). cwd and name go
// to cmux as arguments, never through a shell here.
func Open(bin string) termapp.Opener {
	return func(ctx context.Context, name, cwd string, args []string) termapp.Opened {
		command := argv.ShellLine(args)

		// cmux types the command into a shell in the new workspace, where a line editor acts on
		// a byte other than printable ASCII before any quote is read: it is not handed over.
		if !argv.PastableLine(command) {
			return termapp.Opened{OK: false, Error: textNotTypable, ManualCommand: "", Note: ""}
		}

		result := run.Cmd(ctx, bin, []string{
			workspace, "create", "--name", name, "--cwd", cwd, "--command", command,
			"--focus", "false",
		}, run.Opts{Dir: "", Timeout: timeout, MaxOutputBytes: maxOutput, Stdin: "", Env: nil})
		if result.Err == nil {
			return termapp.Opened{OK: true, Error: "", ManualCommand: "", Note: ""}
		}

		return failedOpen(result, cwd, command)
	}
}

// failedOpen is the outcome of a cmux that did not open the workspace: why, and the line to
// paste instead.
func failedOpen(result run.Result, cwd, command string) termapp.Opened {
	why := result.Stderr
	if why == "" {
		why = result.Err.Error()
	}

	why = js.Cut(js.Trim(why), errorUnits)

	line := argv.ShellLine([]string{"cd", cwd}) + " && " + command

	// A byte other than printable ASCII would reach a line editor before any quote is read: no
	// line.
	if !argv.PastableLine(line) {
		return termapp.Opened{
			OK: false, Error: why + "; the folder or the command holds a character other " +
				"than printable ASCII, so there is no command to paste", ManualCommand: "",
			Note: "",
		}
	}

	return termapp.Opened{OK: false, Error: why, ManualCommand: line, Note: ""}
}

// Ops are what Conn does with a session's terminal in cmux, through the cmux program bin. Each
// call is bounded in time and in what it may print.
func Ops(bin string) termapp.Ops {
	return OpsWith(func(ctx context.Context, args []string) run.Result {
		return run.Cmd(ctx, bin, args, run.Opts{
			Dir: "", Timeout: opsTimeout, MaxOutputBytes: opsMaxOutputBytes, Stdin: "", Env: nil,
		})
	})
}

// OpsWith is Ops over call, which runs cmux with the arguments it is given. Tests give it a
// recording fake.
func OpsWith(call func(ctx context.Context, args []string) run.Result) termapp.Ops {
	return termapp.Ops{
		Paste: func(ctx context.Context, at termapp.Terminal, text string) run.Result {
			return call(ctx, append(withTerminal("send", at), "--paste", "--", text))
		},
		Type: func(ctx context.Context, at termapp.Terminal, text string) run.Result {
			return call(ctx, append(withTerminal("send", at), "--", text))
		},
		Enter: func(ctx context.Context, at termapp.Terminal) run.Result {
			return call(ctx, append(withTerminal("send-key", at), "enter"))
		},
		Read: func(ctx context.Context, at termapp.Terminal, lines int) run.Result {
			read := withTerminal("read-screen", at)

			return call(ctx, append(read, "--lines", strconv.Itoa(lines)))
		},
		Focus: func(ctx context.Context, at termapp.Terminal) run.Result {
			return call(ctx, []string{workspace, "select", at.Group})
		},
		Close: func(ctx context.Context, at termapp.Terminal) run.Result {
			return call(ctx, []string{workspace, "close", at.Group, "--force"})
		},
	}
}

// withTerminal is the start of a cmux call aimed at one surface: the command, then the
// workspace and the surface.
func withTerminal(command string, at termapp.Terminal) []string {
	return []string{command, "--workspace", at.Group, "--surface", at.Pane}
}
