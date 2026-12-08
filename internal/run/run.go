// Package run starts an outside program with a time limit and a cap on what it may print.
package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultMaxOutputBytes = 1 << 20

	waitDelay = 2 * time.Second

	codeNone = -1

	spawnNotFound = "ENOENT"
	signalTerm    = "SIGTERM"
)

// Opts tune one run.
type Opts struct {
	Dir            string
	Timeout        time.Duration
	MaxOutputBytes int
	Stdin          string
	Env            []string
}

// Result is how a run ended.
type Result struct {
	Stdout         string
	Stderr         string
	Code           int
	Err            error
	Spawn          string
	Killed         bool
	Signal         string
	Overflowed     string
	OutputLeftOpen bool
}

// Error is a failed run, with the message the server shows.
type Error struct {
	Message string
	Code    int
	Spawn   string
	Killed  bool
}

// Error is the message Conn shows for the failed run.
func (e *Error) Error() string { return e.Message }

type ending struct {
	err        error
	limitHit   bool
	overflowed string
	stdout     string
	stderr     string
}

// Cmd runs name with args and waits for it.
func Cmd(ctx context.Context, name string, args []string, opts Opts) Result {
	if opts.Timeout > 0 {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()

	maxBytes := opts.MaxOutputBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxOutputBytes
	}

	first := &firstOverflow{mu: sync.Mutex{}, stream: "", stop: stop}
	stdout := &capped{
		mu: sync.Mutex{}, text: strings.Builder{}, maxBytes: maxBytes,
		stream: "stdout", first: first,
	}
	stderr := &capped{
		mu: sync.Mutex{}, text: strings.Builder{}, maxBytes: maxBytes,
		stream: "stderr", first: first,
	}

	cmd := command(runCtx, name, args, stdout, stderr)
	cmd.Dir = opts.Dir
	cmd.Env = opts.Env
	cmd.Stdin = strings.NewReader(opts.Stdin)

	err := cmd.Run()

	return describe(name, args, ending{
		err:        err,
		limitHit:   ctx.Err() != nil,
		overflowed: first.name(),
		stdout:     stdout.String(),
		stderr:     stderr.String(),
	})
}

// command stops name with SIGTERM when ctx ends, then waits waitDelay for its output to close.
func command(
	ctx context.Context, name string, args []string, stdout, stderr io.Writer,
) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = waitDelay
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	return cmd
}

func describe(name string, args []string, end ending) Result {
	result := Result{
		Stdout: end.stdout, Stderr: end.stderr, Code: 0, Err: nil, Spawn: "",
		Killed: false, Signal: "", Overflowed: "", OutputLeftOpen: false,
	}

	if end.overflowed != "" {
		result.Code = codeNone
		result.Killed = true
		result.Signal = signalTerm
		result.Overflowed = end.overflowed
		result.Err = &Error{
			Message: end.overflowed + " maxBuffer length exceeded", Code: codeNone,
			Spawn: "", Killed: true,
		}

		return result
	}

	if end.err == nil {
		return result
	}

	result.Code = codeNone

	if errors.Is(end.err, exec.ErrNotFound) {
		result.Spawn = spawnNotFound
		result.Err = &Error{
			Message: fmt.Sprintf("Executable not found in $PATH: %q", name),
			Code:    codeNone, Spawn: spawnNotFound, Killed: false,
		}

		return result
	}

	exitErr, isExit := errors.AsType[*exec.ExitError](end.err)
	if isExit {
		return failed(name, args, exited(result, exitErr, end.limitHit))
	}

	if !end.limitHit {
		result.OutputLeftOpen = errors.Is(end.err, exec.ErrWaitDelay)
		result.Spawn = end.err.Error()
		result.Err = &Error{
			Message: end.err.Error(), Code: codeNone, Spawn: result.Spawn,
			Killed: false,
		}

		return result
	}

	result.Killed = true
	result.Signal = signalTerm

	return failed(name, args, result)
}

func exited(result Result, exitErr *exec.ExitError, limitHit bool) Result {
	status, isWaitStatus := exitErr.Sys().(syscall.WaitStatus)
	if !isWaitStatus {
		result.Code = exitErr.ExitCode()

		return result
	}

	if !status.Signaled() {
		result.Code = exitErr.ExitCode()

		return result
	}

	result.Signal = signalName(status.Signal())
	result.Killed = limitHit

	return result
}

func failed(name string, args []string, result Result) Result {
	message := "Command failed: " + strings.Join(append([]string{name}, args...), " ")
	if result.Stderr != "" {
		message += "\n" + result.Stderr
	}

	result.Err = &Error{Message: message, Code: result.Code, Spawn: "", Killed: result.Killed}

	return result
}

func signalName(signal syscall.Signal) string {
	if signal == syscall.SIGTERM {
		return signalTerm
	}

	if signal == syscall.SIGKILL {
		return "SIGKILL"
	}

	if signal == syscall.SIGINT {
		return "SIGINT"
	}

	if signal == syscall.SIGHUP {
		return "SIGHUP"
	}

	return fmt.Sprintf("SIG%d", int(signal))
}

// FirstLine is the first line of text.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")

	return line
}

type firstOverflow struct {
	mu     sync.Mutex
	stream string
	stop   context.CancelFunc
}

func (f *firstOverflow) record(stream string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.stream != "" {
		return
	}

	f.stream = stream
	f.stop()
}

func (f *firstOverflow) name() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.stream
}

type capped struct {
	mu       sync.Mutex
	text     strings.Builder
	maxBytes int
	stream   string
	// Nil keeps the first maxBytes and lets the run go on.
	first *firstOverflow
}

func (c *capped) Write(chunk []byte) (int, error) {
	c.mu.Lock()

	room := c.maxBytes - c.text.Len()
	if len(chunk) <= room {
		c.text.Write(chunk)
		c.mu.Unlock()

		return len(chunk), nil
	}

	c.text.Write(chunk[:max(room, 0)])
	c.mu.Unlock()

	if c.first != nil {
		c.first.record(c.stream)
	}

	return len(chunk), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.text.String()
}
