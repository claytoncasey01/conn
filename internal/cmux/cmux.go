// Package cmux starts a command in a new cmux workspace. The command string is run by a shell, so
// everything that goes into one here is written by argv.ShellLine, and a name is first made safe
// by sessionarg.SafeName.
package cmux

import (
	"context"
	"time"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
)

const (
	errorUnits = 400
	timeout    = 20 * time.Second
	maxOutput  = 8 << 20
)

// Opened is how a start went: ok, or why not with the command to paste instead.
type Opened struct {
	OK            bool
	Error         string
	ManualCommand string
}

// textNotTypable is why a command was not handed to cmux.
const textNotTypable = "the command (the program and its arguments, the session's name " +
	"among them) holds a character other than printable ASCII, which cmux would type into a " +
	"shell: open sessions inside Conn instead"

// Opener starts a command in a new cmux workspace.
type Opener func(ctx context.Context, name, cwd, command string) Opened

// Open starts command in a new cmux workspace in cwd, without focusing it, with the cmux program
// bin; a command holding a byte other than printable ASCII is not handed to cmux, which types it
// into a shell. Only the command is checked: the folder is handed to cmux as its --cwd argument,
// not as part of the command, so Conn types nothing with it. Whether cmux itself types a cd with
// it is cmux's own (cmux was not available to check). When cmux fails the person gets the
// command to paste: the folder through argv.ShellLine, so it is one word whatever it holds,
// unless the line holds a byte other than printable ASCII (argv.PastableLine). cwd and name go
// to cmux as arguments, never through a shell here.
func Open(bin string) Opener {
	return func(ctx context.Context, name, cwd, command string) Opened {
		// cmux types the command into a shell in the new workspace, where a line editor acts on
		// a byte other than printable ASCII before any quote is read: it is not handed over.
		if !argv.PastableLine(command) {
			return Opened{OK: false, Error: textNotTypable, ManualCommand: ""}
		}

		result := run.Cmd(ctx, bin, []string{
			"workspace", "create", "--name", name, "--cwd", cwd, "--command", command,
			"--focus", "false",
		}, run.Opts{Dir: "", Timeout: timeout, MaxOutputBytes: maxOutput, Stdin: "", Env: nil})
		if result.Err == nil {
			return Opened{OK: true, Error: "", ManualCommand: ""}
		}

		why := result.Stderr
		if why == "" {
			why = result.Err.Error()
		}

		why = js.Cut(js.Trim(why), errorUnits)

		line := argv.ShellLine([]string{"cd", cwd}) + " && " + command

		// A byte other than printable ASCII would reach a line editor before any quote is
		// read: no line.
		if !argv.PastableLine(line) {
			return Opened{
				OK: false, Error: why + "; the folder or the command holds a character other " +
					"than printable ASCII, so there is no command to paste", ManualCommand: "",
			}
		}

		return Opened{OK: false, Error: why, ManualCommand: line}
	}
}
