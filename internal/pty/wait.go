package pty

import (
	"context"
	"fmt"
	"strings"
)

const (
	focusIn  = "\x1b[I"
	focusOut = "\x1b[O"
)

// onlyFocusReports is whether data is nothing but focus reports, taken one a turn.
func onlyFocusReports(data []byte) bool {
	rest := string(data)
	for rest != "" {
		switch {
		case strings.HasPrefix(rest, focusIn):
			rest = rest[len(focusIn):]
		case strings.HasPrefix(rest, focusOut):
			rest = rest[len(focusOut):]
		default:
			return false
		}
	}

	return len(data) > 0
}

const maxRedrawsWaited = 1 << 16

// WaitScreen waits until the bottom count lines pass still, and returns them; ctx needs a deadline.
func (h *Host) WaitScreen(
	ctx context.Context, sessionID ID, count int, still func(lines []string) bool,
) ([]string, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		panic("pty: WaitScreen needs a context with a deadline")
	}

	held, err := h.find(sessionID)
	if err != nil {
		return nil, err
	}

	for range maxRedrawsWaited {
		held.screenMu.Lock()
		lines := held.screen.Lines(count)
		redrawn := held.redrawn
		held.screenMu.Unlock()

		if still(lines) {
			return lines, nil
		}

		select {
		case <-redrawn:
		case <-held.ended:
			return nil, ErrEnded
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for the screen: %w", ctx.Err())
		}
	}

	return nil, fmt.Errorf("%w: %d redraws waited for", ErrScreenChanged, maxRedrawsWaited)
}
