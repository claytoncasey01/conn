package pty

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	errGraceOver = errors.New("the group outlived the wait")
	errGaveUp    = errors.New("the caller stopped waiting")
)

// Stop stops the session's program and its process group, or returns ctx's error if ctx ends.
func (h *Host) Stop(ctx context.Context, sessionID ID) error {
	stopping, err := h.find(sessionID)
	if err != nil {
		return err
	}

	return h.stopSession(ctx, stopping)
}

// StopIfStill is Stop, but only if the screen read that gave mark still stands.
func (h *Host) StopIfStill(
	ctx context.Context, sessionID ID, mark ScreenMark, count int,
	still func(lines []string) bool,
) error {
	if still == nil {
		panic("pty: StopIfStill needs a check")
	}

	stopping, err := h.runningSession(sessionID)
	if err != nil {
		return err
	}

	err = h.takeTurn(stopping)
	if err != nil {
		return err
	}

	check := screenCheck{mark: mark, count: count, still: still}

	err = check.passes(stopping)
	if err == nil {
		h.markStopping(stopping)
		err = h.terminateUnlessStopped(stopping)
	}

	<-stopping.writeTurn

	if err != nil {
		return err
	}

	return h.stopSession(ctx, stopping)
}

func (h *Host) terminateUnlessStopped(stopping *session) error {
	if h.isGroupStopped(stopping) {
		return nil
	}

	if stopping.process.Group() == GroupGone {
		return nil
	}

	err := stopping.process.Terminate()
	if err != nil {
		return fmt.Errorf("stopping session %s: %w", stopping.sessionID, err)
	}

	return nil
}

// StopAll refuses new Starts, waits for those in flight, stops every session and joins errors.
func (h *Host) StopAll(ctx context.Context) error {
	var problems []error

	err := h.closeStarts(ctx)
	if err != nil {
		problems = append(problems, err)
	}

	var (
		group      sync.WaitGroup
		problemsMu sync.Mutex
	)

	for _, stopping := range h.unstoppedSessions() {
		group.Go(func() {
			err := h.stopSession(ctx, stopping)
			if err != nil {
				problemsMu.Lock()
				defer problemsMu.Unlock()

				problems = append(problems, err)
			}
		})
	}

	group.Wait()

	return errors.Join(problems...)
}

func (h *Host) closeStarts(ctx context.Context) error {
	h.mu.Lock()
	h.closed = true
	h.signalStartsDone()
	startsDone := h.startsDone
	h.mu.Unlock()

	select {
	case <-startsDone:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for sessions still starting: %w", ctx.Err())
	}
}

func (h *Host) unstoppedSessions() []*session {
	h.mu.Lock()
	defer h.mu.Unlock()

	var unstopped []*session

	for _, held := range h.sessions {
		if !held.groupStopped {
			unstopped = append(unstopped, held)
		}
	}

	return unstopped
}

// A group known empty is not signalled again, but the stop still waits for the session to end.
func (h *Host) stopSession(ctx context.Context, stopping *session) error {
	if h.isGroupStopped(stopping) {
		return waitEnded(ctx, stopping)
	}

	h.markStopping(stopping)

	err := stopGroup(ctx.Done(), stopping.process, h.limits.StopGrace)
	if errors.Is(err, errGaveUp) {
		err = errors.Join(err, ctx.Err())
	}

	if err != nil {
		return fmt.Errorf("stopping session %s: %w", stopping.sessionID, err)
	}

	h.groupEmptied(stopping)

	return waitEnded(ctx, stopping)
}

func (h *Host) markStopping(held *session) {
	h.mu.Lock()
	defer h.mu.Unlock()

	held.stopping = true
}

// stopGroup signals only while the group has a member, as its number may be a new program's.
func stopGroup(giveUp <-chan struct{}, process Process, grace time.Duration) error {
	if process.Group() == GroupGone {
		return nil
	}

	err := process.Terminate()
	if err != nil {
		return errors.Join(err, killGroup(giveUp, process))
	}

	err = waitGroupGone(giveUp, process, grace)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, errGraceOver):
		return killGroup(giveUp, process)
	default:
		// The caller gave up waiting; it does not give up the kill.
		return errors.Join(err, killGroup(nil, process))
	}
}

func killGroup(giveUp <-chan struct{}, process Process) error {
	if process.Group() == GroupGone {
		return nil
	}

	err := process.Kill()
	if err != nil {
		return fmt.Errorf("killing the program's group: %w", err)
	}

	err = waitGroupGone(giveUp, process, killWait)
	if !errors.Is(err, errGraceOver) {
		return err
	}

	if process.Group() == GroupUnreachable {
		return ErrGroupUnreachable
	}

	return errTimedOut
}

func waitGroupGone(giveUp <-chan struct{}, process Process, limit time.Duration) error {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()

	poll := time.NewTicker(stopPoll)
	defer poll.Stop()

	for process.Group() != GroupGone {
		select {
		case <-giveUp:
			return errGaveUp
		case <-deadline.C:
			return errGraceOver
		case <-poll.C:
		}
	}

	return nil
}

func waitEnded(ctx context.Context, stopping *session) error {
	deadline := time.NewTimer(killWait)
	defer deadline.Stop()

	select {
	case <-stopping.ended:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for session %s to end: %w", stopping.sessionID, ctx.Err())
	case <-deadline.C:
		return fmt.Errorf("stopping session %s: %w", stopping.sessionID, errTimedOut)
	}
}
