package server_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const sessionShape = "0123456789abcdef0123456789abcdef"

func TestTypingWhileTheProgramExitsEndsWithTheExit(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	program.exit(3)

	for range 5 {
		sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
		time.Sleep(10 * time.Millisecond)
	}

	if _, text := readOutputUntilText(t, conn); text != `{"t":"exit","code":3}` {
		t.Fatalf("text %s, want the exit", text)
	}

	if code := closeCode(t, conn); code != websocket.StatusNormalClosure {
		t.Fatalf("closed with %v, want %v", code, websocket.StatusNormalClosure)
	}
}

func TestAProgramNotTakingInputKeepsTheTerminal(t *testing.T) {
	t.Parallel()

	programs := &fakePrograms{writeErr: fmt.Errorf("write: %w", os.ErrDeadlineExceeded)}
	rig := newTerminalRig(t, rigSetup{programs: programs})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	sendMessage(t, conn, websocket.MessageText, inputFrame("lost"))
	eventually(t, "the input never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	sendMessage(t, conn, websocket.MessageText, `{"t":"resize","cols":100,"rows":30}`)
	eventually(t, "the resize after it never arrived", func() bool {
		return len(program.sizesSoFar()) == 1
	})

	program.feed(t, []byte("still open"))
	readOutputUntil(t, conn, "still open")
}

func held(t *testing.T) chan struct{} {
	t.Helper()

	gate := make(chan struct{})

	t.Cleanup(func() { close(gate) })

	return gate
}

func TestPingsAreAnsweredWhileInputWaits(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{
		programs: &fakePrograms{writeGate: held(t)},
		times: server.TerminalTimes{
			PingInterval: serverPingInterval, PingTimeout: testtime.Scaled(waitLimit),
		},
	})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	output := make(chan []byte, 1)

	go func() {
		_, data, err := conn.Read(context.Background())
		if err == nil {
			output <- data
		}

		close(output)
	}()

	for range 3 {
		sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	}

	eventually(t, "the first frame never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	for index := range pingsWhileInputWaits {
		pingCtx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
		err := conn.Ping(pingCtx)

		cancel()

		if err != nil {
			t.Fatalf("ping %d while the input waited: %v", index+1, err)
		}
	}

	program.feed(t, []byte("alive"))

	select {
	case data, open := <-output:
		if !open {
			t.Fatal("the terminal was dropped while its input waited")
		}

		if string(data) != "alive" {
			t.Fatalf("output %q", data)
		}
	case <-time.After(testtime.Scaled(waitLimit)):
		t.Fatal("no output came")
	}
}

const (
	serverPingInterval   = 10 * time.Millisecond
	pingsWhileInputWaits = 20
)

func TestInputBackedUpPastTheQueueIsDropped(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})
	rig := newTerminalRig(t, rigSetup{programs: &fakePrograms{writeGate: gate}})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	eventually(t, "the first frame never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	for range server.MaxInputQueueFrames + 4 {
		sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	}

	output := readOutputs(conn)
	pingRead(t, conn)
	close(gate)

	eventually(t, "the queued input never reached the program", func() bool {
		return len(program.writtenSoFar()) == server.MaxInputQueueFrames+1
	})

	program.feed(t, []byte("still open"))

	if got := <-output; string(got) != "still open" {
		t.Fatalf("output %q, want %q", got, "still open")
	}

	sendMessage(t, conn, websocket.MessageText, inputFrame("y"))
	eventually(t, "input after the backlog never reached the program", func() bool {
		return strings.HasSuffix(string(program.writtenSoFar()), "y")
	})
}

func TestABlockedWriteDropsWhatIsQueuedBehindIt(t *testing.T) {
	t.Parallel()

	replies := make(chan error)
	rig := newTerminalRig(t, rigSetup{programs: &fakePrograms{writeReplies: replies}})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	sendMessage(t, conn, websocket.MessageText, inputFrame("a"))
	eventually(t, "the first frame never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	for _, queued := range []string{"b", "c", "d"} {
		sendMessage(t, conn, websocket.MessageText, inputFrame(queued))
	}

	readOutputs(conn)
	pingRead(t, conn)

	t.Cleanup(func() { close(replies) })

	replies <- fmt.Errorf("write: %w", os.ErrDeadlineExceeded)

	sendUntilAttempted(t, conn, program, inputFrame("e"), 2)

	replies <- nil

	eventually(t, "the input after the gap was not typed", func() bool {
		return len(program.writtenSoFar()) > 0
	})

	if got := string(program.writtenSoFar()); got != "e" {
		t.Fatalf("typed %q, want only %q: input queued behind a refused frame was typed", got, "e")
	}
}

func readOutputs(conn *websocket.Conn) <-chan []byte {
	output := make(chan []byte, 1)

	go func() {
		defer close(output)

		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}

			output <- data
		}
	}()

	return output
}

func pingRead(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	pingCtx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	err := conn.Ping(pingCtx)
	if err != nil {
		t.Fatalf("the terminal was closed: %v", err)
	}
}

func sendUntilAttempted(
	t *testing.T, conn *websocket.Conn, program *fakeProgram, frame string, attempts int,
) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		sendMessage(t, conn, websocket.MessageText, frame)

		resend := time.Now().Add(testtime.Scaled(resendAfter))
		for time.Now().Before(resend) {
			if program.attemptsSoFar() >= attempts {
				return
			}

			time.Sleep(waitPoll)
		}
	}

	t.Fatalf("the program was given %d writes, want %d", program.attemptsSoFar(), attempts)
}

const resendAfter = 200 * time.Millisecond

func TestATerminalEndsAsTheHostSays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		end  pty.ViewerEnd
		exit string
		want websocket.StatusCode
	}{
		{
			"dropped",
			pty.ViewerEnd{Dropped: true, Ended: false, ExitCode: 0},
			"",
			websocket.StatusTryAgainLater,
		},
		{
			"ended",
			pty.ViewerEnd{Dropped: false, Ended: true, ExitCode: 7},
			`{"t":"exit","code":7}`, websocket.StatusNormalClosure,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			host := &scriptedHost{}
			rig := newTerminalRig(t, rigSetup{host: host})
			conn := rig.open(t, sessionShape)
			readOutputUntilText(t, conn)

			host.closeAll(tt.end)

			if tt.exit != "" {
				if _, text := readOutputUntilText(t, conn); text != tt.exit {
					t.Fatalf("text %s, want %s", text, tt.exit)
				}
			}

			if code := closeCode(t, conn); code != tt.want {
				t.Fatalf("closed with %v, want %v", code, tt.want)
			}
		})
	}
}

func TestAStoppingServerRefusesNewTerminals(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{})
	sessionID, _ := rig.start(t)
	before := rig.counted.calls.Load()

	rig.stop()

	refused := rig.dial(t, string(sessionID), nil)
	if refused.status != 503 {
		t.Fatalf("status %d, want 503", refused.status)
	}

	if rig.counted.calls.Load() != before {
		t.Fatal("the route asked the host while stopping")
	}
}

const bigReplayBytes = 16 << 20

func TestStoppingInterruptsAReplay(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{replay: bytes.Repeat([]byte{'r'}, bigReplayBytes)}
	rig := newTerminalRig(t, rigSetup{
		host:  host,
		times: server.TerminalTimes{FrameWriteTimeout: testtime.Scaled(time.Minute)},
	})
	conn := rig.open(t, sessionShape)

	time.Sleep(testtime.Scaled(200 * time.Millisecond))
	rig.stop()

	received := 0

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			break
		}

		received += len(data)
	}

	if ctx.Err() != nil {
		t.Fatal("the terminal was not closed in time")
	}

	if received >= bigReplayBytes {
		t.Fatalf("the whole replay of %d bytes was written after the stop", received)
	}
}

func TestReplaysInFlightAreBounded(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{replay: bytes.Repeat([]byte{'r'}, server.MaxReplayBytesInFlight)}
	rig := newTerminalRig(t, rigSetup{
		host:  host,
		times: server.TerminalTimes{FrameWriteTimeout: testtime.Scaled(time.Minute)},
	})

	rig.open(t, sessionShape)

	refused := rig.dial(t, sessionShape, nil)
	if refused.err == nil {
		t.Fatal("a replay past the bound was started")
	}

	if refused.status != 503 {
		t.Fatalf("status %d, want 503", refused.status)
	}
}

func TestResizesHaveTheirOwnRate(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{times: server.TerminalTimes{Now: stoppedClock}})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)

	for index := range server.InputResizesBurst + 1 {
		sendMessage(t, conn, websocket.MessageText,
			fmt.Sprintf(`{"t":"resize","cols":%d,"rows":24}`, 80+index))

		if index == server.InputResizesBurst {
			break
		}

		eventually(t, "a resize within the rate never arrived", func() bool {
			return len(program.sizesSoFar()) == index+1
		})
	}

	if _, reason := closeReason(t, conn); reason != reasonInputRate {
		t.Fatalf("closed because %q, want %q", reason, reasonInputRate)
	}

	if got := len(program.sizesSoFar()); got != server.InputResizesBurst {
		t.Fatalf("%d resizes reached the program, want exactly %d", got, server.InputResizesBurst)
	}
}

func TestReconnectingDoesNotRefillTheBudget(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{times: server.TerminalTimes{Now: stoppedClock}})
	sessionID, program := rig.start(t)

	first := rig.open(t, sessionID)
	readOutputUntilText(t, first)

	for index := range server.InputFramesBurst {
		sendTyped(t, first, program, inputFrame("a"), index+1)
	}

	sendMessage(t, first, websocket.MessageText, inputFrame("a"))

	if _, reason := closeReason(t, first); reason != reasonInputRate {
		t.Fatalf("the first viewer closed because %q, want %q", reason, reasonInputRate)
	}

	second := rig.open(t, sessionID)
	readOutputUntilText(t, second)
	sendMessage(t, second, websocket.MessageText, inputFrame("b"))

	if _, reason := closeReason(t, second); reason != reasonInputRate {
		t.Fatalf("closed because %q, want %q", reason, reasonInputRate)
	}

	if strings.Contains(string(program.writtenSoFar()), "b") {
		t.Fatal("input past the budget reached the program after a reconnect")
	}
}

func TestAWrittenReplayNoLongerCounts(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{replay: bytes.Repeat([]byte{'r'}, bigReplayBytes)}
	rig := newTerminalRig(t, rigSetup{host: host})

	for range 2 * server.MaxReplayBytesInFlight / bigReplayBytes {
		conn := rig.open(t, sessionShape)

		replay, text := readOutputUntilText(t, conn)
		if len(replay) != bigReplayBytes {
			t.Fatalf("replay of %d bytes, want %d", len(replay), bigReplayBytes)
		}

		if text != replayEnd {
			t.Fatalf("text %s, want %s", text, replayEnd)
		}
	}
}

func TestAReplayIsCollectedOnceWritten(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{freshReplayBytes: 4 << 20}
	rig := newTerminalRig(t, rigSetup{host: host})
	conn := rig.open(t, sessionShape)

	replay, text := readOutputUntilText(t, conn)
	if len(replay) != 4<<20 {
		t.Fatalf("replay of %d bytes", len(replay))
	}

	if text != replayEnd {
		t.Fatalf("text %s", text)
	}

	eventually(t, "the written replay was still held while the terminal was open", func() bool {
		runtime.GC()

		return host.replayCollected(0)
	})

	pingCtx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	go func() { _, _, _ = conn.Read(pingCtx) }()

	err := conn.Ping(pingCtx)
	if err != nil {
		t.Fatalf("the terminal was closed: %v", err)
	}
}

const slowReadPause = 900 * time.Millisecond

func TestASlowReplayIsBounded(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{replay: bytes.Repeat([]byte{'r'}, server.MaxReplayBytesInFlight)}
	rig := newTerminalRig(t, rigSetup{
		host: host,
		times: server.TerminalTimes{
			FrameWriteTimeout:  testtime.Scaled(30 * time.Second),
			ReplayWriteTimeout: testtime.Scaled(3 * time.Second),
		},
	})

	{
		conn := rig.open(t, sessionShape)

		go func() {
			for {
				_, _, err := conn.Read(context.Background())
				if err != nil {
					return
				}

				time.Sleep(testtime.Scaled(slowReadPause))
			}
		}()
	}

	if refused := rig.dial(t, sessionShape, nil); refused.status != 503 {
		t.Fatalf("status %d while the slow replays hold the bound, want 503", refused.status)
	}

	eventually(t, "slow replays kept new terminals out", func() bool {
		return rig.dial(t, sessionShape, nil).err == nil
	})
}

func TestCloseReturnsOnceEveryTerminalHasClosed(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{})
	sessionID, _ := rig.start(t)
	conns := []*websocket.Conn{rig.open(t, sessionID), rig.open(t, sessionID)}
	closed := watchClosed(t, conns)

	rig.terminals.Close()

	for range pty.DefaultLimits().MaxViewers {
		viewer, err := rig.host.Subscribe(sessionID)
		if err != nil {
			t.Fatalf("Close returned before a terminal had closed: %v", err)
		}

		t.Cleanup(viewer.Close)
	}

	for range conns {
		select {
		case status := <-closed:
			if status != websocket.StatusGoingAway {
				t.Errorf("a terminal was closed with %v, want going away", status)
			}
		case <-time.After(testtime.Scaled(5 * time.Second)):
			t.Fatal("a viewer was never told of the close")
		}
	}

	before := rig.counted.calls.Load()

	refused := rig.dial(t, string(sessionID), nil)
	if refused.status != 503 {
		t.Errorf("status %d after Close, want 503", refused.status)
	}

	if rig.counted.calls.Load() != before {
		t.Error("the route asked the host after Close")
	}
}

func watchClosed(t *testing.T, conns []*websocket.Conn) <-chan websocket.StatusCode {
	t.Helper()

	closed := make(chan websocket.StatusCode, len(conns))

	for _, conn := range conns {
		if _, data := read(t, conn); string(data) != replayEnd {
			t.Fatalf("the replay of a session that printed nothing ended with %q", data)
		}

		go func() {
			for {
				_, _, err := conn.Read(context.WithoutCancel(t.Context()))
				if err != nil {
					closed <- websocket.CloseStatus(err)

					return
				}
			}
		}()
	}

	return closed
}

func TestCloseWithNoTerminalReturnsAtOnce(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{})
	started := time.Now()

	rig.terminals.Close()

	if waited := time.Since(started); waited > server.TerminalsCloseTimeout/2 {
		t.Errorf("Close waited %v with no terminal open", waited)
	}
}

func TestReplayBoundHoldsEightFullReplays(t *testing.T) {
	t.Parallel()

	full := pty.DefaultLimits().MaxScrollbackBytes + pty.MaxPreambleBytes
	if pty.MaxReplayBytes != full {
		t.Fatalf("ReplayBytesMax = %d, want the scrollback and the preamble, %d",
			pty.MaxReplayBytes, full)
	}

	if server.MaxReplayBytesInFlight != 8*full {
		t.Fatalf("ReplayBytesInFlightMax = %d, want eight full replays, %d",
			server.MaxReplayBytesInFlight, 8*full)
	}
}

func TestAClosedPasteIsToldToThePage(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{writeErr: fmt.Errorf("typing: %w", pty.ErrPasteClosed)}
	rig := newTerminalRig(t, rigSetup{host: host})
	conn := rig.open(t, sessionShape)
	readOutputUntilText(t, conn)

	sendMessage(t, conn, websocket.MessageText, `{"t":"input","d":"\r"}`)

	if _, text := readOutputUntilText(t, conn); text != `{"t":"paste-closed"}` {
		t.Fatalf("text %s, want the paste-closed frame", text)
	}

	sendMessage(t, conn, websocket.MessageText, `{"t":"input","d":"x"}`)

	if _, text := readOutputUntilText(t, conn); text != `{"t":"paste-closed"}` {
		t.Fatalf("text %s after a second input, want the terminal still open", text)
	}
}

func TestFramesQueuedBehindAClosedPasteAreDropped(t *testing.T) {
	t.Parallel()

	gate := make(chan struct{})
	host := &scriptedHost{firstGate: gate, firstErr: fmt.Errorf("typing: %w", pty.ErrPasteClosed)}
	rig := newTerminalRig(t, rigSetup{host: host})
	conn := rig.open(t, sessionShape)
	readOutputUntilText(t, conn)
	drainInBackground(conn)

	sendMessage(t, conn, websocket.MessageText, inputFrame("a"))
	eventually(t, "the first frame never reached the host", func() bool {
		return len(host.writtenSoFar()) == 1
	})

	for _, letter := range []string{"b", "c", "d"} {
		sendMessage(t, conn, websocket.MessageText, inputFrame(letter))
	}

	settled(t, conn)
	close(gate)

	eventually(t, "the queue was not looked at after the closed paste", func() bool {
		sendMessage(t, conn, websocket.MessageText, inputFrame("e"))
		settled(t, conn)

		written := host.writtenSoFar()

		return len(written) > 1
	})

	written := host.writtenSoFar()
	if written[0] != "a" {
		t.Fatalf("the host was given %q first", written)
	}

	for _, frame := range written[1:] {
		if frame != "e" {
			t.Fatalf("a frame queued behind the closed paste was typed: %q", written)
		}
	}
}
