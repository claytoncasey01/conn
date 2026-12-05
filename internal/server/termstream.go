package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
)

// Close reasons never repeat a frame's content.
const (
	reasonExited     = "the program exited"
	reasonStopping   = "conn is stopping"
	reasonBehind     = "fell behind the program's output"
	reasonMalformed  = "malformed frame"
	reasonTextOnly   = "only text frames are taken"
	reasonInputRate  = "input over the session's rate"
	reasonReplaySlow = "the replay took too long to write"
	reasonBadSize    = "terminal size out of range"
	reasonHostFailed = "the terminal failed"
)

type link struct {
	conn   *websocket.Conn
	cancel context.CancelFunc
	once   sync.Once
}

func (l *link) end(code websocket.StatusCode, reason string) {
	l.once.Do(func() {
		_ = l.conn.Close(code, reason)

		l.cancel()
	})
}

func (l *link) drop() {
	l.once.Do(func() {
		_ = l.conn.CloseNow()

		l.cancel()
	})
}

func (t *Terminals) run(
	conn *websocket.Conn, viewer pty.Viewer, sessionID pty.ID, replay []byte,
	replayWritten func(),
) {
	// The request's context is not used once the connection is taken over.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ending := func() {
		cancel()

		if t.ended != nil {
			t.ended(sessionID)
		}
	}
	open := &link{conn: conn, cancel: ending, once: sync.Once{}}
	queue := make(chan []byte, maxInputQueueFrames)

	var group sync.WaitGroup

	group.Go(func() { t.readFrames(ctx, open, sessionID, queue) })
	group.Go(func() { t.typeFrames(ctx, open, sessionID, queue) })
	group.Go(func() { t.ping(ctx, open) })
	group.Go(func() { t.watchStopping(ctx, open) })

	if t.writeReplay(ctx, open, replay, replayWritten) {
		t.writeOutput(ctx, open, viewer)
	}

	open.drop()
	group.Wait()
}

func (t *Terminals) watchStopping(ctx context.Context, open *link) {
	select {
	case <-t.stopping:
		open.end(websocket.StatusGoingAway, reasonStopping)
	case <-ctx.Done():
	}
}

func (t *Terminals) writeReplay(
	ctx context.Context, open *link, replay []byte, replayWritten func(),
) bool {
	defer replayWritten()

	replayCtx, cancel := context.WithTimeout(ctx, t.times.replayWriteTimeout)
	defer cancel()

	if !t.writeBinary(replayCtx, open, replay) {
		// The bytes go back before the close, which may wait for a peer that does not answer.
		replayWritten()
		open.end(websocket.StatusTryAgainLater, reasonReplaySlow)

		return false
	}

	return true
}

func (t *Terminals) writeOutput(ctx context.Context, open *link, viewer pty.Viewer) {
	if !t.writeText(ctx, open, []byte(replayEndText)) {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case batch, more := <-viewer.Output:
			if !more {
				t.outputEnded(ctx, open, viewer)

				return
			}

			if !t.writeBinary(ctx, open, batch) {
				return
			}
		}
	}
}

func (t *Terminals) outputEnded(ctx context.Context, open *link, viewer pty.Viewer) {
	end := viewer.Ended()
	sendExit, code, reason := endOfOutput(end)

	if sendExit {
		if !t.writeText(ctx, open, exitText(end.ExitCode)) {
			return
		}
	}

	open.end(code, reason)
}

func endOfOutput(end pty.ViewerEnd) (bool, websocket.StatusCode, string) {
	if end.Ended {
		return true, websocket.StatusNormalClosure, reasonExited
	}

	if end.Dropped {
		return false, websocket.StatusTryAgainLater, reasonBehind
	}

	return false, websocket.StatusInternalError, reasonHostFailed
}

func (t *Terminals) writeBinary(ctx context.Context, open *link, output []byte) bool {
	for len(output) > 0 {
		if ctx.Err() != nil {
			return false
		}

		size := min(len(output), maxOutputFrameBytes)

		if !t.writeFrame(ctx, open, websocket.MessageBinary, output[:size]) {
			return false
		}

		output = output[size:]
	}

	return true
}

func (t *Terminals) writeText(ctx context.Context, open *link, text []byte) bool {
	return t.writeFrame(ctx, open, websocket.MessageText, text)
}

func (t *Terminals) writeFrame(
	ctx context.Context, open *link, kind websocket.MessageType, data []byte,
) bool {
	writeCtx, cancel := context.WithTimeout(ctx, t.times.frameWriteTimeout)
	defer cancel()

	err := open.conn.Write(writeCtx, kind, data)
	if err != nil {
		open.drop()

		return false
	}

	return true
}

type frameReader struct {
	sessionID pty.ID
	queue     chan<- []byte
	// A burst loses its tail, never its middle.
	dropping bool
}

func (t *Terminals) readFrames(
	ctx context.Context, open *link, sessionID pty.ID, queue chan<- []byte,
) {
	reader := &frameReader{sessionID: sessionID, queue: queue, dropping: false}

	for {
		kind, data, err := open.conn.Read(ctx)
		if err != nil {
			open.drop()

			return
		}

		code, reason, keep := t.takeFrame(reader, kind, data)
		if !keep {
			open.end(code, reason)

			return
		}
	}
}

func (t *Terminals) takeFrame(
	reader *frameReader, kind websocket.MessageType, data []byte,
) (websocket.StatusCode, string, bool) {
	if kind != websocket.MessageText {
		return websocket.StatusUnsupportedData, reasonTextOnly, false
	}

	frame, err := parseClientFrame(data)
	if err != nil {
		return websocket.StatusPolicyViolation, reasonMalformed, false
	}

	if !t.budgets.spend(reader.sessionID, frame.cost()) {
		return websocket.StatusPolicyViolation, reasonInputRate, false
	}

	switch frame.kind {
	case frameResize:
		return outcome(t.apply(reader.sessionID, frame))
	case frameInput:
		reader.queueInput(frame.data)

		return 0, "", true
	default:
		panic("server: a parsed frame of no kind")
	}
}

func (reader *frameReader) queueInput(data []byte) {
	if reader.dropping {
		if len(reader.queue) > 0 {
			return
		}

		reader.dropping = false
	}

	select {
	case reader.queue <- data:
	default:
		reader.dropping = true
	}
}

func (t *Terminals) typeFrames(
	ctx context.Context, open *link, sessionID pty.ID, queue <-chan []byte,
) {
	for {
		if ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case data := <-queue:
			typed := clientFrame{kind: frameInput, data: data, columns: 0, rows: 0}

			err := t.apply(sessionID, typed)
			if errors.Is(err, pty.ErrInputBlocked) {
				dropQueued(queue)
			}

			if errors.Is(err, pty.ErrPasteClosed) {
				// What was typed after a cut paste met a screen the person has not seen.
				dropQueued(queue)
				t.writeText(ctx, open, []byte(pasteClosedText))
			}

			code, reason, keep := outcome(err)
			if !keep {
				open.end(code, reason)

				return
			}
		}
	}
}

func dropQueued(queue <-chan []byte) {
	for range maxInputQueueFrames {
		select {
		case <-queue:
		default:
			return
		}
	}
}

func (t *Terminals) apply(sessionID pty.ID, frame clientFrame) error {
	switch frame.kind {
	case frameInput:
		err := t.host.Write(sessionID, frame.data)
		if err != nil {
			return fmt.Errorf("typing into a session: %w", err)
		}

		return nil
	case frameResize:
		err := t.host.Resize(sessionID, frame.columns, frame.rows)
		if err != nil {
			return fmt.Errorf("resizing a session: %w", err)
		}

		return nil
	default:
		panic("server: a parsed frame of no kind")
	}
}

func outcome(err error) (websocket.StatusCode, string, bool) {
	switch {
	case err == nil:
		return 0, "", true
	case errors.Is(err, pty.ErrEnded):
		return 0, "", true
	case errors.Is(err, pty.ErrNoSession):
		return 0, "", true
	case errors.Is(err, pty.ErrInputBlocked):
		return 0, "", true
	case errors.Is(err, pty.ErrPasteClosed):
		return 0, "", true
	case errors.Is(err, pty.ErrInvalidSize):
		return websocket.StatusPolicyViolation, reasonBadSize, false
	default:
		return websocket.StatusInternalError, reasonHostFailed, false
	}
}

func (t *Terminals) ping(ctx context.Context, open *link) {
	ticker := time.NewTicker(t.times.pingInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		pingCtx, cancel := context.WithTimeout(ctx, t.times.pingTimeout)
		err := open.conn.Ping(pingCtx)

		cancel()

		if err != nil {
			open.drop()

			return
		}
	}
}
