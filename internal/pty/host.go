package pty

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Host runs sessions, and its methods are safe to call from many goroutines.
type Host struct {
	spawner    Spawner
	limits     Limits
	answers    atomic.Pointer[Answers]
	turnWaited func(sessionID ID)

	mu               sync.Mutex
	sessions         map[ID]*session
	order            []ID
	ended            []ID
	running          int
	starting         int
	closed           bool
	startsDone       chan struct{}
	startsDoneClosed bool
}

type session struct {
	sessionID         ID
	name              string
	dir               string
	pid               int
	startedAt         time.Time
	process           Process
	ended             chan struct{}
	writeTurn         chan struct{}
	pasteClosing      []byte
	pasteResetsAtOpen uint64
	answersHeldBack   atomic.Uint64
	answers           chan []byte
	answered          chan struct{}

	screenMu sync.Mutex
	screen   *Screen

	inputs     atomic.Uint64
	inputsDone atomic.Uint64
	inputAt    atomic.Int64

	redrawn chan struct{}

	exitCode   *int
	scrollback ring
	viewers    []*viewer
	waited     bool
	// Once the group is empty its number is never signalled again: a new program may hold it.
	groupStopped bool
	stopError    string
	stopping     bool
	retired      bool
}

// NewHost is a Host over config. It panics on a Config with no Spawner or a limit out of range.
func NewHost(config Config) *Host {
	if config.Spawner == nil {
		panic("pty: NewHost needs a Spawner")
	}

	checkLimits(config.Limits)

	made := &Host{
		spawner: config.Spawner,
		limits:  config.Limits,
		answers: atomic.Pointer[Answers]{},
		mu:      sync.Mutex{},

		turnWaited: config.TurnWaited,
		sessions:   make(map[ID]*session, maxSessions+maxEnded),
		order:      nil,
		ended:      nil,
		running:    0,
		starting:   0,
		closed:     false,

		startsDone:       make(chan struct{}),
		startsDoneClosed: false,
	}

	made.SetAnswers(config.Answers)

	return made
}

// SetAnswers sets what the host's replies vary by for queries a program sends from now on.
func (h *Host) SetAnswers(answers Answers) {
	h.answers.Store(&answers)
}

func checkLimits(limits Limits) {
	checkLimit("MaxSessions", int64(limits.MaxSessions), maxSessions)
	checkLimit("MaxScrollbackBytes", int64(limits.MaxScrollbackBytes), maxScrollbackBytes)
	checkLimit("MaxViewers", int64(limits.MaxViewers), maxViewers)
	checkLimit("StopGrace", int64(limits.StopGrace), int64(stopGrace))
}

func checkLimit(name string, value, most int64) {
	if value <= 0 {
		panic(fmt.Sprintf("pty: limit %s is %d, want above zero", name, value))
	}

	if value > most {
		panic(fmt.Sprintf("pty: limit %s is %d, want at most %d", name, value, most))
	}
}

// Start runs the program on a new terminal and returns its ID; ctx bounds only the start.
func (h *Host) Start(ctx context.Context, requested Spec) (ID, error) {
	spec, err := childSpec(requested)
	if err != nil {
		return "", err
	}

	err = ctx.Err()
	if err != nil {
		return "", fmt.Errorf("starting session %q: %w", spec.Name, err)
	}

	sessionID, err := newID()
	if err != nil {
		return "", err
	}

	err = h.reserve()
	if err != nil {
		return "", err
	}

	process, err := h.spawner(spec)
	if err != nil {
		h.release()

		return "", fmt.Errorf("starting session %q: %w", spec.Name, err)
	}

	return sessionID, h.admit(sessionID, spec, process)
}

// Write types data into the session's terminal. It never logs or quotes data.
func (h *Host) Write(sessionID ID, data []byte) error {
	_, err := h.write(sessionID, data, nil)

	return err
}

// ScreenMark is what a screen read says besides its lines.
type ScreenMark struct {
	Inputs         uint64
	Quiet          bool
	BracketedPaste bool
	FocusReports   bool
}

// WriteIfStill types data only while what the caller read with mark still stands.
func (h *Host) WriteIfStill(
	sessionID ID, mark ScreenMark, count int, still func(lines []string) bool, data []byte,
) (ScreenMark, error) {
	if still == nil {
		panic("pty: WriteIfStill needs a check")
	}

	inputs, err := h.write(sessionID, data, &screenCheck{mark: mark, count: count, still: still})
	if err != nil {
		return ScreenMark{}, err
	}

	return ScreenMark{
		Inputs: inputs, Quiet: true, BracketedPaste: mark.BracketedPaste,
		FocusReports: mark.FocusReports,
	}, nil
}

// Resize sets the session's terminal to columns by rows.
func (h *Host) Resize(sessionID ID, columns, rows uint16) error {
	size := Size{Columns: columns, Rows: rows}

	err := checkSize(size)
	if err != nil {
		return err
	}

	resizing, err := h.runningSession(sessionID)
	if err != nil {
		return err
	}

	// The screen takes the new size first, as a terminal does, so the program's redraw reads at it.
	previous := resizing.resizeScreen(size)

	err = resizing.process.Resize(size)
	if err != nil {
		resizing.resizeScreen(previous)

		return fmt.Errorf("resizing a session: %w", err)
	}

	return nil
}

// ScreenLines is the bottom count lines of the session's screen, and its mark.
func (h *Host) ScreenLines(sessionID ID, count int) ([]string, ScreenMark, error) {
	held, err := h.find(sessionID)
	if err != nil {
		return nil, ScreenMark{}, err
	}

	// The input is read before the screen, so input after this is counted against the mark.
	inputs := held.inputs.Load()
	quiet := held.settled()

	held.screenMu.Lock()
	defer held.screenMu.Unlock()

	return held.screen.Lines(count), ScreenMark{
		Inputs: inputs, Quiet: quiet, BracketedPaste: held.screen.BracketedPaste(),
		FocusReports: held.screen.FocusReports(),
	}, nil
}

func (held *session) settled() bool {
	done := held.inputsDone.Load()
	if held.inputs.Load() != done {
		return false
	}

	if done == 0 {
		return true
	}

	return time.Since(held.startedAt)-time.Duration(held.inputAt.Load()) >= foreignWriteSettle
}

func (held *session) focusReported(data []byte) bool {
	if !onlyFocusReports(data) {
		return false
	}

	held.screenMu.Lock()
	defer held.screenMu.Unlock()

	return held.screen.FocusReports()
}

func (held *session) lines(count int) []string {
	held.screenMu.Lock()
	defer held.screenMu.Unlock()

	return held.screen.Lines(count)
}

// Room is how many programs a host runs, and the most it runs at once.
type Room struct {
	Running     int
	MaxSessions int
}

// Room is the host's Room now.
func (h *Host) Room() Room {
	h.mu.Lock()
	defer h.mu.Unlock()

	return Room{Running: h.running, MaxSessions: h.limits.MaxSessions}
}

// Live is every session the host holds, running or ended, oldest Start first.
func (h *Host) Live() []Info {
	h.mu.Lock()
	defer h.mu.Unlock()

	infos := make([]Info, 0, len(h.order))

	for _, sessionID := range h.order {
		held := h.sessions[sessionID]

		var exitCode *int

		if held.exitCode != nil {
			code := *held.exitCode
			exitCode = &code
		}

		infos = append(infos, Info{
			ID: held.sessionID, Name: held.name, Dir: held.dir, PID: held.pid,
			StartedAt: held.startedAt, ExitCode: exitCode, StopError: held.stopError,
			Stopping: held.stopping,
		})
	}

	return infos
}

type screenCheck struct {
	mark  ScreenMark
	count int
	still func(lines []string) bool
}

func (check *screenCheck) passes(writing *session) error {
	if writing.openPaste() != nil {
		return ErrPasteOpen
	}

	if !check.mark.Quiet {
		return ErrOtherInput
	}

	if writing.inputs.Load() != check.mark.Inputs {
		return ErrOtherInput
	}

	keyboard, err := writing.process.Keyboard()
	if err != nil {
		return keyboardFailure(err)
	}

	if !keyboard.Foreground {
		return ErrNotForeground
	}

	if keyboard.LineMode {
		return ErrLineMode
	}

	if !check.still(writing.lines(check.count)) {
		return ErrScreenChanged
	}

	return nil
}

func (h *Host) write(sessionID ID, data []byte, check *screenCheck) (uint64, error) {
	if len(data) > maxWriteBytes {
		return 0, fmt.Errorf("%w: %d bytes, at most %d", ErrInputTooLarge, len(data),
			maxWriteBytes)
	}

	writing, err := h.runningSession(sessionID)
	if err != nil {
		return 0, err
	}

	if len(data) == 0 {
		return writing.inputs.Load(), nil
	}

	// A focus report the program asked for is not a key, so it never makes a screen read stale.
	input := !writing.focusReported(data)

	closes := !onlyFocusReports(data)

	return h.typeInto(writing, data,
		typing{check: check, input: input, closes: closes, answer: false})
}

type typing struct {
	check  *screenCheck
	input  bool
	closes bool
	answer bool
}

func (h *Host) typeInto(writing *session, data []byte, how typing) (uint64, error) {
	err := h.takeTurn(writing)
	if err != nil {
		return 0, err
	}

	defer func() { <-writing.writeTurn }()

	if how.check != nil {
		err := how.check.passes(writing)
		if err != nil {
			return 0, err
		}
	}

	closing := writing.openPaste()
	if closing != nil {
		if !how.closes {
			return writing.holdBack(how), nil
		}
	}

	inputs := writing.inputs.Load()
	if how.input {
		inputs = writing.inputs.Add(1)

		defer func() {
			writing.inputAt.Store(int64(time.Since(writing.startedAt)))
			writing.inputsDone.Add(1)
		}()
	}

	if closing != nil {
		return inputs, writing.closePaste(closing)
	}

	// Taken before the write, so a reset made while it waits counts as after the paste opened.
	resets := writing.pasteResets()
	written, err := writing.process.Write(data)
	writing.notePaste(data, written, resets)

	if err != nil {
		return 0, writeFailure(err)
	}

	return inputs, nil
}

// Written into an open paste, an answer would be pasted text, so it is dropped.
func (held *session) holdBack(how typing) uint64 {
	if how.answer {
		held.answersHeldBack.Add(1)
	}

	return held.inputs.Load()
}

func (held *session) pasteResets() uint64 {
	held.screenMu.Lock()
	defer held.screenMu.Unlock()

	return held.screen.PasteResets()
}

func (held *session) notePaste(data []byte, written int, resetsBefore uint64) {
	opened := held.pasteClosing == nil

	held.pasteClosing = pasteClosingAfter(held.pasteClosing, data, written)
	if held.pasteClosing == nil {
		return
	}

	if opened {
		held.pasteResetsAtOpen = resetsBefore
	}
}

// Bracketed paste turned off since the paste opened means the program is inside none.
func (held *session) openPaste() []byte {
	if held.pasteClosing == nil {
		return nil
	}

	held.screenMu.Lock()
	resets := held.screen.PasteResets()
	bracketed := held.screen.BracketedPaste()
	held.screenMu.Unlock()

	if resets != held.pasteResetsAtOpen {
		held.pasteClosing = nil
	}

	if !bracketed {
		held.pasteClosing = nil
	}

	return held.pasteClosing
}

func (held *session) closePaste(closing []byte) error {
	written, err := held.process.Write(closing)

	held.pasteClosing = nil
	if written < len(closing) {
		held.pasteClosing = closing[max(0, written):]
	}

	if err != nil {
		return writeFailure(fmt.Errorf("closing a paste: %w", err))
	}

	return ErrPasteClosed
}

func (h *Host) takeTurn(writing *session) error {
	select {
	case writing.writeTurn <- struct{}{}:
		return nil
	default:
	}

	if h.turnWaited != nil {
		h.turnWaited(writing.sessionID)
	}

	turnWait := time.NewTimer(maxWriteWait)
	defer turnWait.Stop()

	select {
	case writing.writeTurn <- struct{}{}:
		return nil
	case <-turnWait.C:
		return ErrInputBlocked
	}
}

// keyboardFailure maps EIO and ENOTTY, the terminal's program side gone, to ErrEnded.
func keyboardFailure(err error) error {
	switch {
	case errors.Is(err, os.ErrClosed):
		return fmt.Errorf("%w: %w", ErrEnded, err)
	case errors.Is(err, syscall.EIO):
		return fmt.Errorf("%w: %w", ErrEnded, err)
	case errors.Is(err, syscall.ENOTTY):
		return fmt.Errorf("%w: %w", ErrEnded, err)
	}

	return fmt.Errorf("reading who the terminal's input goes to: %w", err)
}

// writeFailure maps EIO, nothing holding the program's side of the terminal, to ErrEnded.
func writeFailure(err error) error {
	switch {
	case errors.Is(err, syscall.EIO):
		return fmt.Errorf("%w: %w", ErrEnded, err)
	case errors.Is(err, os.ErrClosed):
		return fmt.Errorf("%w: %w", ErrEnded, err)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("%w: %w", ErrInputBlocked, err)
	default:
		return fmt.Errorf("typing into a session: %w", err)
	}
}

func (h *Host) reserve() error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.closed {
		return ErrClosed
	}

	if h.running >= h.limits.MaxSessions {
		return fmt.Errorf("%w: at most %d", ErrSessionsFull, h.limits.MaxSessions)
	}

	h.running++
	h.starting++

	return nil
}

func (h *Host) release() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.running--
	h.starting--
	h.signalStartsDone()
}

func (h *Host) signalStartsDone() {
	if !h.closed {
		return
	}

	if h.starting > 0 {
		return
	}

	if h.startsDoneClosed {
		return
	}

	h.startsDoneClosed = true
	close(h.startsDone)
}

// admit kills a program that started while StopAll ran, since nothing would stop it later.
func (h *Host) admit(sessionID ID, spec Spec, process Process) error {
	pid := process.PID()
	if pid <= 1 {
		// A signal to the group -pid would reach every process the user may signal.
		panic(fmt.Sprintf("pty: a spawner returned process id %d", pid))
	}

	screen, err := NewScreen(Size{Columns: defaultColumns, Rows: defaultRows})
	if err != nil {
		panic("pty: the default terminal size is out of range: " + err.Error())
	}

	started := &session{
		sessionID: sessionID, name: spec.Name, dir: spec.Dir, pid: pid, startedAt: time.Now(),
		process: process, ended: make(chan struct{}), writeTurn: make(chan struct{}, 1),
		answers: make(chan []byte, maxAnswersQueued), answered: make(chan struct{}),
		screenMu: sync.Mutex{}, screen: screen, redrawn: make(chan struct{}),
		exitCode: nil, scrollback: newRing(h.limits.MaxScrollbackBytes), viewers: nil,
		groupStopped: false, stopError: "", stopping: false, retired: false,
	}

	h.mu.Lock()

	if h.closed {
		h.mu.Unlock()
		abandon(process)
		h.release()

		return ErrClosed
	}

	_, taken := h.sessions[sessionID]
	if taken {
		h.mu.Unlock()
		panic("pty: crypto/rand gave two sessions the same id")
	}

	h.sessions[sessionID] = started
	h.order = append(h.order, sessionID)
	h.starting--
	h.mu.Unlock()

	readDone := make(chan struct{})

	go h.readOutput(started, readDone)
	go h.answerQueries(started)
	go h.awaitEnd(started, readDone)

	return nil
}

func abandon(process Process) {
	// The program is being thrown away: if the kill fails, Close below still hangs it up.
	_ = process.Kill()
	_ = process.Close()
	process.Wait()
}

func (h *Host) find(sessionID ID) (*session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	found, ok := h.sessions[sessionID]
	if !ok {
		return nil, ErrNoSession
	}

	return found, nil
}

func (h *Host) runningSession(sessionID ID) (*session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	found, ok := h.sessions[sessionID]
	if !ok {
		return nil, ErrNoSession
	}

	if found.waited {
		return nil, ErrEnded
	}

	return found, nil
}
