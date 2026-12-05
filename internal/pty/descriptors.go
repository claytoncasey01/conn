//go:build darwin || linux

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

const (
	descriptorsFolder   = "/dev/fd"
	maxDescriptorsSwept = 1 << 16
	firstInherited      = 3
)

// markCloseOnExec sets close-on-exec on every descriptor past stderr, as cgo may leave them.
func markCloseOnExec() error {
	return sweepDescriptors(descriptorSources{list: listDescriptors, limit: descriptorLimit})
}

type descriptorSources struct {
	list  func() ([]string, error)
	limit func() (int, error)
}

// sweepDescriptors marks the listed descriptors, or all below the limit if /dev/fd is unreadable.
func sweepDescriptors(sources descriptorSources) error {
	names, err := sources.list()
	if err != nil {
		names, err = walkedDescriptors(sources.limit)
		if err != nil {
			return fmt.Errorf("finding the open descriptors: %w", err)
		}
	}

	for _, name := range names {
		err = markOneCloseOnExec(name)
		if err != nil {
			return err
		}
	}

	return nil
}

func listDescriptors() ([]string, error) {
	folder, err := os.Open(descriptorsFolder)
	if err != nil {
		return nil, fmt.Errorf("listing the open descriptors: %w", err)
	}

	defer func() { _ = folder.Close() }()

	names, err := folder.Readdirnames(maxDescriptorsSwept)
	if err != nil {
		if !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("listing the open descriptors: %w", err)
		}
	}

	return names, nil
}

func walkedDescriptors(limit func() (int, error)) ([]string, error) {
	highest, err := limit()
	if err != nil {
		return nil, err
	}

	highest = min(max(highest, firstInherited), maxDescriptorsSwept)
	names := make([]string, 0, highest-firstInherited)

	for descriptor := firstInherited; descriptor < highest; descriptor++ {
		names = append(names, strconv.Itoa(descriptor))
	}

	return names, nil
}

func descriptorLimit() (int, error) {
	var limit unix.Rlimit

	err := unix.Getrlimit(unix.RLIMIT_NOFILE, &limit)
	if err != nil {
		return 0, fmt.Errorf("reading the descriptor limit: %w", err)
	}

	return int(min(limit.Cur, uint64(maxDescriptorsSwept))), nil
}

func markOneCloseOnExec(name string) error {
	descriptor, inherited := inheritedNumber(name)
	if !inherited {
		return nil
	}

	flags, open := descriptorFlags(descriptor)
	if !open {
		return nil
	}

	if flags&unix.FD_CLOEXEC != 0 {
		return nil
	}

	_, err := unix.FcntlInt(uintptr(descriptor), unix.F_SETFD, flags|unix.FD_CLOEXEC)
	if err != nil {
		return fmt.Errorf("marking descriptor %d close-on-exec: %w", descriptor, err)
	}

	return nil
}

func inheritedNumber(name string) (int, bool) {
	descriptor, err := strconv.Atoi(name)
	if err != nil {
		return 0, false
	}

	return descriptor, descriptor >= firstInherited
}

// A listed descriptor may be closed by now, the listing's own among them.
func descriptorFlags(descriptor int) (int, bool) {
	flags, err := unix.FcntlInt(uintptr(descriptor), unix.F_GETFD, 0)
	if err != nil {
		return 0, false
	}

	return flags, true
}
