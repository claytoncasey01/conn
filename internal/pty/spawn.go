//go:build darwin || linux

package pty

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	writeTimeout        = 5 * time.Second
	exitCodeUnknown     = -1
	exitCodeSignalBase  = 128
	maxHostOpenAttempts = 8
	openRetryPause      = time.Millisecond
	// Owner only, so no other user can write to the program's screen.
	childMode = 0o600
)

type terminalProcess struct {
	hostSide *os.File
	command  *exec.Cmd
}

// Spawn is the real Spawner: the program leads a new session and process group on a new terminal.
func Spawn(requested Spec) (Process, error) {
	spec, err := childSpec(requested)
	if err != nil {
		return nil, err
	}

	err = markCloseOnExec()
	if err != nil {
		return nil, err
	}

	hostSide, childSide, err := openTerminal()
	if err != nil {
		return nil, fmt.Errorf("opening a terminal: %w", err)
	}

	command, err := startOn(spec, hostSide, childSide)

	_ = childSide.Close()

	if err != nil {
		_ = hostSide.Close()

		return nil, fmt.Errorf("starting %q: %w", spec.Name, err)
	}

	return &terminalProcess{hostSide: hostSide, command: command}, nil
}

func startOn(spec Spec, hostSide, childSide *os.File) (*exec.Cmd, error) {
	err := setSize(hostSide, Size{Columns: defaultColumns, Rows: defaultRows})
	if err != nil {
		return nil, err
	}

	command := newCommand(spec, childSide)

	err = command.Start()
	if err != nil {
		return nil, fmt.Errorf("running the program: %w", err)
	}

	return command, nil
}

func newCommand(spec Spec, childSide *os.File) *exec.Cmd {
	return &exec.Cmd{
		Path: spec.Argv[0],
		Args: slices.Clone(spec.Argv),
		// ChildEnv's (childSpec), which is never nil: nil would hand the program Conn's own.
		Env:        spec.Env,
		Dir:        spec.Dir,
		Stdin:      childSide,
		Stdout:     childSide,
		Stderr:     childSide,
		ExtraFiles: nil,
		// Ctty is a descriptor of the child, and 0 is the terminal.
		SysProcAttr:  &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0},
		Cancel:       nil,
		WaitDelay:    0,
		Process:      nil,
		ProcessState: nil,
		Err:          nil,
	}
}

func (p *terminalProcess) Read(buffer []byte) (int, error) {
	count, err := p.hostSide.Read(buffer)
	if err != nil {
		return count, fmt.Errorf("reading the terminal: %w", err)
	}

	return count, nil
}

func (p *terminalProcess) Write(data []byte) (int, error) {
	err := p.hostSide.SetWriteDeadline(time.Now().Add(writeTimeout))
	if err != nil {
		return 0, fmt.Errorf("bounding a write to the terminal: %w", err)
	}

	count, err := p.hostSide.Write(data)
	if err != nil {
		return count, fmt.Errorf("writing to the terminal: %w", err)
	}

	return count, nil
}

func (p *terminalProcess) Resize(size Size) error { return setSize(p.hostSide, size) }

func (p *terminalProcess) PID() int { return p.command.Process.Pid }

func (p *terminalProcess) Terminate() error { return p.signalGroup(unix.SIGTERM) }

func (p *terminalProcess) Kill() error { return p.signalGroup(unix.SIGKILL) }

// Group asks with signal 0: ESRCH is gone, EPERM is unreachable (on macOS, all exiting).
func (p *terminalProcess) Group() GroupState {
	err := unix.Kill(-p.groupID(), 0)
	if errors.Is(err, unix.ESRCH) {
		return GroupGone
	}

	if errors.Is(err, unix.EPERM) {
		return GroupUnreachable
	}

	return GroupRunning
}

// Wait waits for the program and returns its exit code, 128 plus the signal, or -1 if unread.
func (p *terminalProcess) Wait() int {
	// A non-zero exit is an error too; the code is read from ProcessState either way.
	_ = p.command.Wait()

	return exitCode(p.command.ProcessState)
}

func (p *terminalProcess) Close() error {
	err := p.hostSide.Close()
	if err != nil {
		return fmt.Errorf("closing the terminal: %w", err)
	}

	return nil
}

// Keyboard says who the terminal's input goes to.
func (p *terminalProcess) Keyboard() (Keyboard, error) {
	raw, err := p.hostSide.SyscallConn()
	if err != nil {
		return Keyboard{}, fmt.Errorf("reaching the terminal: %w", err)
	}

	var (
		group    int
		modes    *unix.Termios
		ioctlErr error
	)

	err = raw.Control(func(descriptor uintptr) {
		group, ioctlErr = unix.IoctlGetInt(int(descriptor), unix.TIOCGPGRP)
		if ioctlErr != nil {
			return
		}

		modes, ioctlErr = unix.IoctlGetTermios(int(descriptor), readModes)
	})
	if err != nil {
		return Keyboard{}, fmt.Errorf("reaching the terminal: %w", err)
	}

	if ioctlErr != nil {
		return Keyboard{}, fmt.Errorf("reading the terminal's owner: %w", ioctlErr)
	}

	return Keyboard{
		Foreground: group == p.groupID(), LineMode: modes.Lflag&unix.ICANON != 0,
	}, nil
}

func (p *terminalProcess) signalGroup(signal unix.Signal) error {
	err := unix.Kill(-p.groupID(), signal)
	if beyondReach(err) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("signalling the program's group: %w", err)
	}

	return nil
}

// beyondReach is ESRCH or EPERM, which are no error to the sender; the wait tells them apart.
func beyondReach(err error) bool {
	if errors.Is(err, unix.ESRCH) {
		return true
	}

	return errors.Is(err, unix.EPERM)
}

// Ids 1 and below are a bug: kill(-1) reaches every process the user may signal.
func (p *terminalProcess) groupID() int {
	pid := p.PID()
	if pid <= 1 {
		panic(fmt.Sprintf("pty: a process group id of %d", pid))
	}

	return pid
}

func exitCode(state *os.ProcessState) int {
	if state == nil {
		return exitCodeUnknown
	}

	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok {
		return state.ExitCode()
	}

	if status.Signaled() {
		return exitCodeSignalBase + int(status.Signal())
	}

	return status.ExitStatus()
}

func setSize(hostSide *os.File, size Size) error {
	raw, err := hostSide.SyscallConn()
	if err != nil {
		return fmt.Errorf("reaching the terminal: %w", err)
	}

	var ioctlErr error

	err = raw.Control(func(descriptor uintptr) {
		ioctlErr = unix.IoctlSetWinsize(int(descriptor), unix.TIOCSWINSZ,
			&unix.Winsize{Row: size.Rows, Col: size.Columns, Xpixel: 0, Ypixel: 0})
	})
	if err != nil {
		return fmt.Errorf("reaching the terminal: %w", err)
	}

	if ioctlErr != nil {
		return fmt.Errorf("sizing the terminal: %w", ioctlErr)
	}

	return nil
}

func openChildPath(path string) (int, error) {
	descriptor, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, fmt.Errorf("opening the program's side of the terminal: %w", err)
	}

	return descriptor, nil
}

// The host side is non-blocking, so writes can be bounded and Close can end a pending read.
func finishTerminal(hostDescriptor, childDescriptor int, path string) (*os.File, *os.File, error) {
	err := unix.Fchmod(childDescriptor, childMode)
	if err == nil {
		err = unix.SetNonblock(hostDescriptor, true)
	}

	if err != nil {
		_ = unix.Close(childDescriptor)
		_ = unix.Close(hostDescriptor)

		return nil, nil, fmt.Errorf("preparing the terminal: %w", err)
	}

	hostSide := os.NewFile(uintptr(hostDescriptor), hostPath)

	return hostSide, os.NewFile(uintptr(childDescriptor), path), nil
}

// macOS sometimes refuses /dev/ptmx while another goroutine forks (errno -6); a retry works.
func openHostSide() (int, error) {
	var err error

	for attempt := range maxHostOpenAttempts {
		if attempt > 0 {
			time.Sleep(openRetryPause)
		}

		var descriptor int

		descriptor, err = unix.Open(hostPath, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
		if err == nil {
			return descriptor, nil
		}
	}

	return 0, fmt.Errorf("opening %s: %w", hostPath, err)
}
