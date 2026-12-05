// Package launch starts the sessions Conn's modules open where the person's settings say.
package launch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	// The most one argument may hold on Linux (MAX_ARG_STRLEN).
	maxArgumentBytes = 128 << 10

	placeInside = "inside Conn"

	triedInside = "a session inside Conn"

	textNotPastable = "; the folder, the name or an argument holds a character other than " +
		"printable ASCII, so there is no command to paste: a shell's line editor can act on it " +
		"before any quote is read"

	commandShown = "sessions open as a command (Settings, Where sessions open): run this in a " +
		"terminal to start the session"
)

var (
	// ErrInvalidSession is a spec no session may be started from; each problem wraps it.
	ErrInvalidSession = errors.New("cannot start the session")
	// ErrNoProgram is a program that is not found, or not found at an absolute path.
	ErrNoProgram = errors.New("the program was not found")
)

// Opened is how a start went.
type Opened struct {
	OK            bool
	Where         string
	HostedID      pty.ID
	Place         string
	Tried         string
	Error         string
	ManualCommand string
	Note          string
}

// Opener starts a session from spec where the settings say, and says how it went.
type Opener func(ctx context.Context, spec pty.Spec) Opened

// AppOpener opens a program and its arguments in a new window of one terminal app.
type AppOpener func(
	ctx context.Context, saved settings.Sessions, name, dir string, args []string,
) termapp.Opened

// Deps are what an Opener reads and calls.
type Deps struct {
	Sessions func() settings.Sessions
	Start    func(ctx context.Context, spec pty.Spec) (pty.ID, error)
	Openers  map[termapp.App]AppOpener
	LookPath func(file string) (string, error)
	Environ  func() []string
}

// New is an Opener over deps.
func New(deps Deps) Opener {
	return func(ctx context.Context, spec pty.Spec) Opened {
		where := deps.Sessions()

		err := Check(spec)
		if err != nil {
			return Opened{
				OK: false, Where: where.Where, HostedID: "", Place: "", Tried: triedFor(where),
				Error: err.Error(), ManualCommand: "", Note: "",
			}
		}

		switch where.Where {
		case settings.WhereInside:
			return startInside(ctx, deps, spec)
		case settings.WhereTerminal:
			return startInTerminal(ctx, deps, where, spec)
		case settings.WhereCommand:
			line, why := pasteOffer(spec)

			return Opened{
				OK: false, Where: settings.WhereCommand, HostedID: "", Place: "", Tried: "",
				Error: commandShown + why, ManualCommand: line, Note: "",
			}
		}

		panic(fmt.Sprintf("launch: sessions.where %q is none of the choices settings allows",
			where.Where))
	}
}

// Check returns every problem with spec, each wrapping ErrInvalidSession, or nil.
func Check(spec pty.Spec) error {
	var problems []error

	if len(spec.Argv) == 0 {
		problems = append(problems, fmt.Errorf("%w: there is no program to run", ErrInvalidSession))
	}

	for index, argument := range spec.Argv {
		problems = append(problems, checkText(fmt.Sprintf("argument %d", index), argument)...)
	}

	if !filepath.IsAbs(spec.Dir) {
		problems = append(problems, fmt.Errorf("%w: the folder is not an absolute path",
			ErrInvalidSession))
	}

	problems = append(problems, checkText("the folder", spec.Dir)...)
	problems = append(problems, checkShown("the folder", spec.Dir)...)

	problems = append(problems, nameProblems(spec.Name)...)

	return errors.Join(problems...)
}

// CheckName returns every problem Check finds with a session's name, or nil.
func CheckName(name string) error {
	return errors.Join(nameProblems(name)...)
}

func nameProblems(name string) []error {
	var problems []error

	if name == "" {
		problems = append(problems, fmt.Errorf("%w: the session has no name", ErrInvalidSession))
	}

	problems = append(problems, checkText("the name", name)...)

	return append(problems, checkShown("the name", name)...)
}

func checkText(what, value string) []error {
	var problems []error

	if strings.ContainsRune(value, 0) {
		problems = append(problems, fmt.Errorf("%w: %s holds a NUL byte", ErrInvalidSession, what))
	}

	if len(value) > maxArgumentBytes {
		problems = append(problems, fmt.Errorf("%w: %s is %d bytes, more than %d",
			ErrInvalidSession, what, len(value), maxArgumentBytes))
	}

	// These reach the line to paste, where a line editor acts on them before any quote is read.
	if !argv.Pastable(strings.ReplaceAll(value, "\x00", "")) {
		problems = append(problems, fmt.Errorf("%w: %s holds a control character or is not "+
			"UTF-8", ErrInvalidSession, what))
	}

	return problems
}

func checkShown(what, value string) []error {
	for _, char := range value {
		if argv.Invisible(char) {
			return []error{fmt.Errorf("%w: %s holds a character that draws nothing",
				ErrInvalidSession, what)}
		}
	}

	return nil
}

// PasteLine is the line a person pastes into their own shell to start spec.
func PasteLine(spec pty.Spec) string {
	return argv.ShellLine([]string{"cd", spec.Dir}) + " && " + argv.ShellLine(spec.Argv)
}

func pasteOffer(spec pty.Spec) (string, string) {
	line := PasteLine(spec)
	if argv.PastableLine(line) {
		return line, ""
	}

	return "", textNotPastable
}

func startInside(ctx context.Context, deps Deps, spec pty.Spec) Opened {
	failed := func(err error) Opened {
		line, why := pasteOffer(spec)

		return Opened{
			OK: false, Where: settings.WhereInside, HostedID: "", Place: "", Tried: triedInside,
			Error: err.Error() + why, ManualCommand: line, Note: "",
		}
	}

	program, err := findProgram(deps.LookPath, spec.Argv[0])
	if err != nil {
		return failed(err)
	}

	hosted := pty.Spec{
		Argv: append([]string{program}, spec.Argv[1:]...), Dir: spec.Dir, Env: deps.Environ(),
		Name: spec.Name,
	}

	hostedID, err := deps.Start(ctx, hosted)
	if err != nil {
		return failed(fmt.Errorf("starting the session inside Conn: %w", err))
	}

	return Opened{
		OK: true, Where: settings.WhereInside, HostedID: hostedID, Place: placeInside,
		Tried: "", Error: "", ManualCommand: "", Note: "",
	}
}

// A wrapper must exec claude in its place: the session list links a row by the started pid.
func findProgram(lookPath func(string) (string, error), program string) (string, error) {
	if filepath.IsAbs(program) {
		return program, nil
	}

	found, err := lookPath(program)
	if err != nil {
		return "", fmt.Errorf("%w: %s is not on PATH; set CONN_CLAUDE to the absolute path of "+
			"claude itself (a wrapper must exec claude, not start it as a child)", ErrNoProgram,
			program)
	}

	if !filepath.IsAbs(found) {
		return "", fmt.Errorf("%w: %s was found at a relative path; set CONN_CLAUDE to the "+
			"absolute path of claude itself (a wrapper must exec claude, not start it as a child)",
			ErrNoProgram, program)
	}

	return found, nil
}

func places(app termapp.App) (string, string) {
	switch app {
	case termapp.Rex:
		return "in a new Rex window", "a Rex window"
	case termapp.Cmux:
		return "in a new cmux workspace", "a cmux workspace"
	}

	panic(fmt.Sprintf("launch: no words for the terminal app %q", app.Name()))
}

func startInTerminal(
	ctx context.Context, deps Deps, where settings.Sessions, spec pty.Spec,
) Opened {
	app := termapp.App(where.TerminalApp)

	open, found := deps.Openers[app]
	if !found || open == nil {
		panic(fmt.Sprintf("launch: no opener for the terminal app %q", app.Name()))
	}

	opened := open(ctx, where, spec.Name, spec.Dir, spec.Argv)
	place, tried := places(app)

	return Opened{
		OK: opened.OK, Where: settings.WhereTerminal, HostedID: "", Place: place,
		Tried: tried, Error: opened.Error, ManualCommand: opened.ManualCommand,
		Note: opened.Note,
	}
}

func triedFor(where settings.Sessions) string {
	switch where.Where {
	case settings.WhereInside:
		return triedInside
	case settings.WhereTerminal:
		_, tried := places(termapp.App(where.TerminalApp))

		return tried
	}

	return ""
}
