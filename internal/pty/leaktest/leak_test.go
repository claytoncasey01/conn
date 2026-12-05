//go:build unix

// Package leaktest_test checks that hosted sessions leave no descriptor or goroutine behind.
package leaktest_test

import (
	"errors"
	"runtime"
	"runtime/debug"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const rounds = 3

const (
	settleLimit = 5 * time.Second
	settlePoll  = 10 * time.Millisecond
)

const maxDescriptorsScan = 4096

const stopGrace = 200 * time.Millisecond

func TestStartingAndStoppingLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	// A finalizer would close a leaked *os.File and hide the leak, so collection stays off.
	previous := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(previous)

	limits := pty.DefaultLimits()
	limits.StopGrace = stopGrace

	host := pty.NewHost(pty.Config{Spawner: pty.Spawn, Limits: limits})
	dir := t.TempDir()

	fillAndEmpty(t, host, dir, limits.MaxSessions)

	descriptors := descriptorsOpen(t)
	goroutines := runtime.NumGoroutine()

	for range rounds {
		fillAndEmpty(t, host, dir, limits.MaxSessions)
	}

	waitSettled(t, "descriptors", descriptors, func() int { return descriptorsOpen(t) })
	waitSettled(t, "goroutines", goroutines, runtime.NumGoroutine)
}

func fillAndEmpty(t *testing.T, host *pty.Host, dir string, count int) {
	t.Helper()

	ids := make([]pty.ID, 0, count)

	for index := range count {
		script := "exec sleep 600"
		if index%2 == 0 {
			script = "echo done"
		}

		sessionID, err := host.Start(t.Context(), pty.Spec{
			Argv: []string{"/bin/sh", "-c", script}, Dir: dir, Env: nil, Name: "leak",
		})
		if errors.Is(err, pty.ErrUnsupported) {
			t.Skip("terminals are not supported here")
		}

		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, sessionID)
	}

	for _, sessionID := range ids {
		err := host.Stop(t.Context(), sessionID)
		if err != nil {
			t.Fatal(err)
		}
	}
}

// It asks each descriptor, as macOS leaves a revoked terminal out of the /dev/fd listing.
func descriptorsOpen(t *testing.T) int {
	t.Helper()

	count := 0

	for descriptor := range maxDescriptorsScan {
		_, err := unix.FcntlInt(uintptr(descriptor), unix.F_GETFD, 0)
		if err == nil {
			count++
		}
	}

	return count
}

func waitSettled(t *testing.T, what string, baseline int, count func() int) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(settleLimit))

	for time.Now().Before(deadline) {
		if count() <= baseline {
			return
		}

		time.Sleep(settlePoll)
	}

	t.Fatalf("%s: %d open after the sessions ended, %d before", what, count(), baseline)
}
