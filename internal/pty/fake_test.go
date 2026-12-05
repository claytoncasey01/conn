package pty_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	fakeTerminatedCode = 143
	fakeKilledCode     = 137
)

const (
	signalTerminate = "terminate"
	signalKill      = "kill"
)

const (
	waitLimit = 5 * time.Second
	waitPoll  = 5 * time.Millisecond
)

var errFakeClosed = errors.New("the fake terminal is closed")

type killOutcome int

const (
	killClears killOutcome = iota
	killLeavesUnreachable
	killLeavesUnreachableBriefly
)

const unreachableLooks = 3

type fakeProcess struct {
	pid                int
	ignoreTerminate    bool
	orphans            bool
	writeGate          chan struct{}
	resizeErr          error
	writeErr           error
	cut                int
	duringCut          func()
	afterKill          killOutcome
	unreachableAnswers atomic.Int32
	reused             atomic.Bool
	emptied            atomic.Bool
	background         atomic.Bool
	lineMode           atomic.Bool
	keyboardErr        error

	output    chan []byte
	closed    chan struct{}
	closeOnce sync.Once
	exited    chan struct{}
	exitOnce  sync.Once
	groupGone chan struct{}
	groupOnce sync.Once

	mu          sync.Mutex
	written     []byte
	sizes       []pty.Size
	signals     []string
	exitCode    int
	writing     int
	writingMost int
}

func (f *fakeProcess) Read(buffer []byte) (int, error) {
	select {
	case chunk, open := <-f.output:
		if !open {
			return 0, io.EOF
		}

		if len(chunk) > len(buffer) {
			panic("a fake output chunk is larger than the host's read buffer")
		}

		return copy(buffer, chunk), nil
	case <-f.closed:
		return 0, errFakeClosed
	}
}

func (f *fakeProcess) Write(data []byte) (int, error) {
	select {
	case <-f.closed:
		return 0, errFakeClosed
	default:
	}

	if f.writeErr != nil {
		return 0, f.writeErr
	}

	f.mu.Lock()
	f.writing++
	f.writingMost = max(f.writingMost, f.writing)
	f.mu.Unlock()

	if f.writeGate != nil {
		<-f.writeGate
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.writing--

	if f.cut > 0 {
		taken := min(f.cut, len(data))
		f.cut = 0
		f.written = append(f.written, data[:taken]...)
		during := f.duringCut

		if during != nil {
			f.mu.Unlock()
			during()
			f.mu.Lock()
		}

		return taken, fmt.Errorf("writing to the terminal: %w", os.ErrDeadlineExceeded)
	}

	f.written = append(f.written, data...)

	return len(data), nil
}

func (f *fakeProcess) Resize(size pty.Size) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sizes = append(f.sizes, size)

	return f.resizeErr
}

func (f *fakeProcess) PID() int { return f.pid }

func (f *fakeProcess) Terminate() error {
	f.record(signalTerminate)

	if !f.ignoreTerminate {
		f.endGroup()
		f.exit(fakeTerminatedCode)
	}

	return nil
}

func (f *fakeProcess) Kill() error {
	f.record(signalKill)
	f.endGroup()
	f.exit(fakeKilledCode)

	return nil
}

func (f *fakeProcess) Group() pty.GroupState {
	select {
	case <-f.groupGone:
	default:
		return pty.GroupRunning
	}

	if f.reused.Load() {
		return pty.GroupRunning
	}

	if f.emptied.Load() {
		return pty.GroupGone
	}

	switch f.afterKill {
	case killLeavesUnreachable:
		return pty.GroupUnreachable
	case killLeavesUnreachableBriefly:
		if f.unreachableAnswers.Add(-1) >= 0 {
			return pty.GroupUnreachable
		}
	case killClears:
	}

	return pty.GroupGone
}

func (f *fakeProcess) Wait() int {
	<-f.exited

	f.mu.Lock()
	defer f.mu.Unlock()

	return f.exitCode
}

func (f *fakeProcess) Close() error {
	f.closeOnce.Do(func() { close(f.closed) })

	return nil
}

func (f *fakeProcess) Keyboard() (pty.Keyboard, error) {
	if f.keyboardErr != nil {
		return pty.Keyboard{}, f.keyboardErr
	}

	return pty.Keyboard{Foreground: !f.background.Load(), LineMode: f.lineMode.Load()}, nil
}

func (f *fakeProcess) cutNextWrite(count int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.cut = count
}

func (f *fakeProcess) reuse() { f.reused.Store(true) }

func (f *fakeProcess) empty() { f.emptied.Store(true) }

func (f *fakeProcess) record(signal string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.signals = append(f.signals, signal)
}

func (f *fakeProcess) exit(code int) {
	f.exitOnce.Do(func() {
		f.mu.Lock()
		f.exitCode = code
		f.mu.Unlock()
		close(f.exited)
	})
}

func (f *fakeProcess) endGroup() {
	f.groupOnce.Do(func() { close(f.groupGone) })
}

// finish ends the program with code after its output so far. Its group ends with it, unless the
// fake orphans. As in a real group, the group is gone before the program's exit can be seen.
func (f *fakeProcess) finish(code int) {
	if !f.orphans {
		f.endGroup()
	}

	f.exit(code)
	close(f.output)
}

func (f *fakeProcess) mostWritersAtOnce() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.writingMost
}

func (f *fakeProcess) writtenSoFar() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.written)
}

func (f *fakeProcess) signalsSoFar() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.signals)
}

func (f *fakeProcess) sizesSoFar() []pty.Size {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.sizes)
}

func (f *fakeProcess) feed(t *testing.T, chunk []byte) {
	t.Helper()

	timer := time.NewTimer(testtime.Scaled(waitLimit))
	defer timer.Stop()

	select {
	case f.output <- chunk:
	case <-timer.C:
		t.Fatal("the host stopped reading the program's output")
	}
}

type fakes struct {
	ignoreTerminate bool
	orphans         bool
	writeGate       chan struct{}
	resizeErr       error
	writeErr        error
	afterKill       killOutcome
	pid             int
	spawning        chan struct{}
	release         chan struct{}
	err             error

	mu      sync.Mutex
	started []*fakeProcess
	specs   []pty.Spec
}

func (f *fakes) spawn(spec pty.Spec) (pty.Process, error) {
	if f.err != nil {
		return nil, f.err
	}

	if f.spawning != nil {
		f.spawning <- struct{}{}

		<-f.release
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	pid := f.pid
	if pid == 0 {
		pid = len(f.started) + 1000
	}

	process := &fakeProcess{
		pid:             pid,
		ignoreTerminate: f.ignoreTerminate,
		orphans:         f.orphans,
		writeGate:       f.writeGate,
		resizeErr:       f.resizeErr,
		writeErr:        f.writeErr,
		afterKill:       f.afterKill,
		output:          make(chan []byte),
		closed:          make(chan struct{}),
		exited:          make(chan struct{}),
		groupGone:       make(chan struct{}),
	}
	f.started = append(f.started, process)
	f.specs = append(f.specs, spec)

	process.unreachableAnswers.Store(unreachableLooks)

	return process, nil
}

func (f *fakes) last(t *testing.T) *fakeProcess {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.started) == 0 {
		t.Fatal("no process was started")
	}

	return f.started[len(f.started)-1]
}

func (f *fakes) lastSpec(t *testing.T) pty.Spec {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.specs) == 0 {
		t.Fatal("no process was started")
	}

	return f.specs[len(f.specs)-1]
}

func testSpec(t *testing.T) pty.Spec {
	t.Helper()

	return pty.Spec{
		Argv: []string{"/bin/sh", "-c", "true"},
		Dir:  t.TempDir(),
		Env:  []string{"PATH=/usr/bin:/bin"},
		Name: "test",
	}
}

func newFakeHost(t *testing.T, limits pty.Limits) (*pty.Host, *fakes) {
	t.Helper()

	spawner := &fakes{}
	host := pty.NewHost(pty.Config{Spawner: spawner.spawn, Limits: limits})

	t.Cleanup(func() { _ = host.StopAll(context.WithoutCancel(t.Context())) })

	return host, spawner
}

func info(t *testing.T, host *pty.Host, sessionID pty.ID) (pty.Info, bool) {
	t.Helper()

	for _, entry := range host.Live() {
		if entry.ID == sessionID {
			return entry, true
		}
	}

	return pty.Info{}, false
}

func waitEnded(t *testing.T, host *pty.Host, sessionID pty.ID) pty.Info {
	t.Helper()

	return waitEndedWithin(t, host, sessionID, waitLimit)
}

func waitEndedWithin(
	t *testing.T, host *pty.Host, sessionID pty.ID, limit time.Duration,
) pty.Info {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(limit))

	for time.Now().Before(deadline) {
		entry, found := info(t, host, sessionID)
		if !found {
			t.Fatalf("session %s is not in Live", sessionID)
		}

		if entry.ExitCode != nil {
			return entry
		}

		time.Sleep(waitPoll)
	}

	t.Fatalf("session %s did not end", sessionID)

	return pty.Info{}
}

func receive(t *testing.T, output <-chan []byte) []byte {
	t.Helper()

	timer := time.NewTimer(testtime.Scaled(waitLimit))
	defer timer.Stop()

	select {
	case chunk, open := <-output:
		if !open {
			t.Fatal("the viewer's output closed")
		}

		return chunk
	case <-timer.C:
		t.Fatal("no output arrived")
	}

	return nil
}

func drainUntilClosed(t *testing.T, output <-chan []byte) []byte {
	t.Helper()

	timer := time.NewTimer(testtime.Scaled(waitLimit))
	defer timer.Stop()

	var all []byte

	for {
		select {
		case chunk, open := <-output:
			if !open {
				return all
			}

			all = append(all, chunk...)
		case <-timer.C:
			t.Fatal("the viewer's output never closed")
		}
	}
}
