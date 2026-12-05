// Package cmux opens sessions in cmux workspaces and drives their terminals.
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

	opsTimeout        = 10 * time.Second
	opsMaxOutputBytes = 1 << 20

	workspace = "workspace"
)

// textNotTypable is why a command was not handed to cmux.
const textNotTypable = "the command (the program and its arguments, the session's name " +
	"among them) holds a character other than printable ASCII, which cmux would type into a " +
	"shell: open sessions inside Conn instead"

// Open starts args in a new cmux workspace in cwd, and on failure hands back a line to paste.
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

func failedOpen(result run.Result, cwd, command string) termapp.Opened {
	why := result.Stderr
	if why == "" {
		why = result.Err.Error()
	}

	why = js.Cut(js.Trim(why), errorUnits)

	line := argv.ShellLine([]string{"cd", cwd}) + " && " + command

	// A byte beyond printable ASCII would reach a line editor before any quote is read.
	if !argv.PastableLine(line) {
		return termapp.Opened{
			OK: false, Error: why + "; the folder or the command holds a character other " +
				"than printable ASCII, so there is no command to paste", ManualCommand: "",
			Note: "",
		}
	}

	return termapp.Opened{OK: false, Error: why, ManualCommand: line, Note: ""}
}

// Ops are the terminal operations in cmux, run through the cmux program bin.
func Ops(bin string) termapp.Ops {
	return OpsWith(func(ctx context.Context, args []string) run.Result {
		return run.Cmd(ctx, bin, args, run.Opts{
			Dir: "", Timeout: opsTimeout, MaxOutputBytes: opsMaxOutputBytes, Stdin: "", Env: nil,
		})
	})
}

// OpsWith is Ops over call, which runs cmux with the arguments it is given.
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
			// cmux refuses to close a workspace that has a running process.
			return call(ctx, []string{workspace, "close", at.Group, "--force"})
		},
	}
}

func withTerminal(command string, at termapp.Terminal) []string {
	return []string{command, "--workspace", at.Group, "--surface", at.Pane}
}
