// Package termapp holds the shapes Conn shares between the terminal apps a session can run in.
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

// Name is how texts name the app.
func (a App) Name() string {
	if a == Rex {
		return "Rex"
	}

	return string(a)
}

// Terminal is the exact terminal a session runs in (cmux: workspace and surface; Rex: the block).
type Terminal struct {
	App   App
	Group string
	Pane  string
}

// Program states a terminal can report.
const (
	StateIdle    = "idle"
	StateWorking = "working"
	StateDone    = "done"
	StateBlocked = "blocked"
	StateError   = "error"
)

// What a blocked program can be waiting on.
const (
	KindPermission = "permission"
	KindQuestion   = "question"
	KindAuth       = "auth"
)

// Status is what the program in a terminal last reported about itself.
type Status struct {
	State     string
	Kind      string
	Msg       string
	OwnerPID  float64
	OwnerName string
	UpdatedAt float64 // ms since the epoch
}

// Ops are what Conn does with a session's terminal in one app.
type Ops struct {
	Paste func(ctx context.Context, at Terminal, text string) run.Result
	Type  func(ctx context.Context, at Terminal, text string) run.Result
	Enter func(ctx context.Context, at Terminal) run.Result
	Read  func(ctx context.Context, at Terminal, lines int) run.Result
	Focus func(ctx context.Context, at Terminal) run.Result
	Close func(ctx context.Context, at Terminal) run.Result
	// Nil for an app that keeps no status; nil, nil when the program reported none.
	Status func(ctx context.Context, at Terminal) (*Status, error)
}

// Apps holds each app's ops.
type Apps struct {
	Cmux Ops
	Rex  Ops
}

// Of is the ops of app.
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

// Opened is how opening a session in an app went.
type Opened struct {
	OK            bool
	Error         string
	ManualCommand string
	Note          string
}

// Opener opens a program and its arguments in a new terminal of one app.
type Opener func(ctx context.Context, name, dir string, args []string) Opened
