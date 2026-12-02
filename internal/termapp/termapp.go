// Package termapp holds the shapes Conn shares between the terminal apps a session can run in:
// which app, the exact terminal in it, what Conn does there, and how opening a session went. It
// is data and function values only. The apps fill them in, each in its own package (cmux, rex),
// and the code that acts on a session picks the app's functions by Terminal.App.
package termapp

import (
	"context"
	"fmt"

	"github.com/claytoncasey01/conn/internal/run"
)

// App is a terminal app a session can run in.
type App string

const (
	// Cmux is the cmux terminal app.
	Cmux App = "cmux"
	// Rex is the Rex terminal app.
	Rex App = "rex"
)

// Name is how texts name the app: "cmux", "Rex".
func (a App) Name() string {
	if a == Rex {
		return "Rex"
	}

	return string(a)
}

// Terminal is the exact terminal a session runs in. cmux: Group is the workspace and Pane the
// surface. Rex: both are the block.
type Terminal struct {
	App   App
	Group string
	Pane  string
}

// Ops are what Conn does with a session's terminal in one app. Read's Stdout is the last lines
// of the screen joined by "\n", as `cmux read-screen` gives them.
type Ops struct {
	Paste func(ctx context.Context, at Terminal, text string) run.Result
	Type  func(ctx context.Context, at Terminal, text string) run.Result
	Enter func(ctx context.Context, at Terminal) run.Result
	Read  func(ctx context.Context, at Terminal, lines int) run.Result
	Focus func(ctx context.Context, at Terminal) run.Result
	Close func(ctx context.Context, at Terminal) run.Result
}

// Apps holds each app's ops.
type Apps struct {
	Cmux Ops
	Rex  Ops
}

// Of is the ops of app. It panics on an App no rule produces: that is a program bug.
func (a Apps) Of(app App) Ops {
	switch app {
	case Cmux:
		return a.Cmux
	case Rex:
		return a.Rex
	default:
		panic(fmt.Sprintf("termapp: no ops for the app %q", string(app)))
	}
}

// Opened is how opening a session in an app went: ok, or why not with the command to paste
// instead. Note is set when it opened somewhere other than asked.
type Opened struct {
	OK            bool
	Error         string
	ManualCommand string
	Note          string
}

// Opener opens a program and its arguments in a new terminal of one app.
type Opener func(ctx context.Context, name, dir string, args []string) Opened
