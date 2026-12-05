package pty

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

const hostPath = "/dev/ptmx"

// readModes reads termios; on a pty's host side it reads the program side's.
const readModes = unix.TCGETS

const childFolder = "/dev/pts/"

const peerFlags = unix.O_RDWR | unix.O_NOCTTY | unix.O_CLOEXEC

func openTerminal() (*os.File, *os.File, error) {
	hostDescriptor, err := openHostSide()
	if err != nil {
		return nil, nil, err
	}

	childDescriptor, path, err := openPeer(hostDescriptor)
	if err != nil {
		_ = unix.Close(hostDescriptor)

		return nil, nil, err
	}

	return finishTerminal(hostDescriptor, childDescriptor, path)
}

// openPeer opens the program's side with TIOCGPTPEER (Linux 4.13), or by TIOCGPTN's path.
func openPeer(hostDescriptor int) (int, string, error) {
	err := unix.IoctlSetPointerInt(hostDescriptor, unix.TIOCSPTLCK, 0)
	if err != nil {
		return 0, "", fmt.Errorf("unlocking the terminal: %w", err)
	}

	number, err := unix.IoctlGetUint32(hostDescriptor, unix.TIOCGPTN)
	if err != nil {
		return 0, "", fmt.Errorf("naming the terminal: %w", err)
	}

	path := childFolder + strconv.FormatUint(uint64(number), 10)

	descriptor, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(hostDescriptor),
		unix.TIOCGPTPEER, peerFlags)
	if errno == 0 {
		return int(descriptor), path, nil
	}

	if !peerUnsupported(errno) {
		return 0, "", fmt.Errorf("opening the program's side of the terminal: %w", errno)
	}

	childDescriptor, err := openChildPath(path)
	if err != nil {
		return 0, "", err
	}

	return childDescriptor, path, nil
}

func peerUnsupported(errno unix.Errno) bool {
	if errors.Is(errno, unix.EINVAL) {
		return true
	}

	return errors.Is(errno, unix.ENOTTY)
}
