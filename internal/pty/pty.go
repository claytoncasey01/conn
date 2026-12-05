// Package pty hosts programs on pseudo-terminals, with their scrollback, screen and viewers.
package pty

import (
	"errors"
	"fmt"
	"time"
)

const (
	maxSessions        = 12
	maxScrollbackBytes = 4 << 20
	maxViewers         = 4
	stopGrace          = 5 * time.Second
)

const (
	readBufferBytes       = 32 << 10
	maxViewerQueueBytes   = 1 << 20
	maxWriteBytes         = 64 << 10
	maxWriteWait          = 5 * time.Second
	foreignWriteSettle    = 250 * time.Millisecond
	maxEnded              = maxSessions
	idBytes               = 16
	outputDrainTimeout    = time.Second
	stopPoll              = 20 * time.Millisecond
	killWait              = 5 * time.Second
	groupWatchInterval    = time.Second
	maxGroupWatches       = 24 * 60 * 60
	maxArguments          = 256
	maxEnvironmentEntries = 4096
	maxNameBytes          = 256
	maxColumns            = 1000
	maxRows               = 1000
	maxCells              = 1 << 18
	defaultColumns        = 80
	defaultRows           = 24
)

var (
	// ErrSessionsFull is a Start while maxSessions programs are running.
	ErrSessionsFull = errors.New("too many sessions are running")
	// ErrViewersFull is a Subscribe to a session that has maxViewers viewers.
	ErrViewersFull = errors.New("the session has too many viewers")
	// ErrNoSession is an ID the host does not hold.
	ErrNoSession = errors.New("no such session")
	// ErrInvalidID is text that is not an ID's shape.
	ErrInvalidID = errors.New("not a session id")
	// ErrEnded is input or a resize for a session whose program has ended.
	ErrEnded = errors.New("the session has ended")
	// ErrStillRunning is a Forget of a session whose program or group has not ended.
	ErrStillRunning = errors.New("the session's program or its group is still running")
	// ErrClosed is a Start after StopAll.
	ErrClosed = errors.New("the host is stopping its sessions")
	// ErrInvalidSpec is a Spec that cannot be started; each problem wraps it.
	ErrInvalidSpec = errors.New("invalid session spec")
	// ErrInputTooLarge is a Write of more than maxWriteBytes.
	ErrInputTooLarge = errors.New("too much input at once")
	// ErrInputBlocked is a Write that waited maxWriteWait behind another.
	ErrInputBlocked = errors.New("the program is not taking input")
	// ErrPasteClosed is input refused because a cut-short paste was open and has been closed.
	ErrPasteClosed = errors.New("a paste was cut short and has been closed")
	// ErrPasteOpen is a WriteIfStill refused because a cut-short paste is still open.
	ErrPasteOpen = fmt.Errorf("a paste into the terminal was cut short and is still open: %w",
		ErrOtherInput)
	// ErrScreenChanged is a WriteIfStill whose session's screen no longer passed its check.
	ErrScreenChanged = errors.New("the screen changed since it was read")
	// ErrOtherInput is a WriteIfStill after other input reached the session since its read.
	ErrOtherInput = errors.New("other input reached the session since its screen was read")
	// ErrNotForeground is a WriteIfStill while a program the session started has its terminal.
	ErrNotForeground = errors.New("the session's program is not in the foreground of its " +
		"terminal")
	// ErrLineMode is a WriteIfStill while the session's terminal reads whole lines.
	ErrLineMode = errors.New("the session's terminal is reading a line for a program")
	// ErrInvalidSize is a Resize to a size out of range.
	ErrInvalidSize = errors.New("terminal size out of range")
	// ErrUnsupported is Spawn on a system without the pseudo-terminals it knows.
	ErrUnsupported = errors.New("terminals are not supported on this system")
	// ErrGroupUnreachable is a group with members no signal reaches killWait after the kill.
	ErrGroupUnreachable = errors.New("the program's group is unreachable by signals")
	errTimedOut         = errors.New("the program did not end after it was killed")
)

// ID names a session.
type ID string

// Spec is what to run: the program, its arguments, folder and environment.
type Spec struct {
	Argv []string
	Dir  string
	Env  []string
	Name string
}

// Size is a terminal's size in character cells.
type Size struct {
	Columns uint16
	Rows    uint16
}

// Info is what the host says about one session.
type Info struct {
	ID        ID
	Name      string
	Dir       string
	PID       int
	StartedAt time.Time
	ExitCode  *int
	StopError string
	Stopping  bool
}

// Limits are a Host's limits. Each must be above zero and at most its default.
type Limits struct {
	MaxSessions        int
	MaxScrollbackBytes int
	MaxViewers         int
	StopGrace          time.Duration
}

// DefaultLimits are the limits Conn runs with.
func DefaultLimits() Limits {
	return Limits{
		MaxSessions:        maxSessions,
		MaxScrollbackBytes: maxScrollbackBytes,
		MaxViewers:         maxViewers,
		StopGrace:          stopGrace,
	}
}

// Config is what a Host is made with.
type Config struct {
	Spawner    Spawner
	Limits     Limits
	Answers    Answers
	TurnWaited func(sessionID ID)
}

// Spawner starts a Spec's program on a terminal of its own. Spawn is the real one.
type Spawner func(spec Spec) (Process, error)

// Process is a running program on its terminal, as a Host drives it.
type Process interface {
	Read(buffer []byte) (int, error)
	Write(data []byte) (int, error)
	Resize(size Size) error
	PID() int
	Terminate() error
	Kill() error
	Group() GroupState
	Keyboard() (Keyboard, error)
	Wait() int
	Close() error
}

// Keyboard is who a terminal's input goes to.
type Keyboard struct {
	Foreground bool
	LineMode   bool
}

// GroupState is what is left of a program's process group.
type GroupState int

const (
	// GroupGone is no member left.
	GroupGone GroupState = iota
	// GroupRunning is a member a signal reaches.
	GroupRunning
	// GroupUnreachable is members no signal may reach (EPERM), which is never taken for gone.
	GroupUnreachable
)

// Viewer is one viewer of a session: the scrollback when it joined, then the output after.
type Viewer struct {
	Replay []byte
	Output <-chan []byte
	Ending func() ViewerEnd

	close func()
}

// ViewerEnd is why a viewer's Output closed.
type ViewerEnd struct {
	Dropped  bool
	Ended    bool
	ExitCode int
}

// Close stops the viewer and closes its Output. Calling it again does nothing.
func (v Viewer) Close() {
	if v.close != nil {
		v.close()
	}
}

// Ended says why the viewer's Output closed; the zero ViewerEnd for a viewer with no Ending.
func (v Viewer) Ended() ViewerEnd {
	if v.Ending == nil {
		return ViewerEnd{Dropped: false, Ended: false, ExitCode: 0}
	}

	return v.Ending()
}
