package server_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/testtime"
)

func drainInBackground(conn *websocket.Conn) {
	go func() {
		for {
			_, _, err := conn.Read(context.Background())
			if err != nil {
				return
			}
		}
	}()
}

func settled(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	err := conn.Ping(ctx)
	if err != nil {
		t.Fatalf("the terminal was closed: %v", err)
	}
}

func takeNext(t *testing.T, replies chan<- error) {
	t.Helper()

	select {
	case replies <- nil:
	case <-time.After(testtime.Scaled(waitLimit)):
		t.Fatal("the program was never given the next frame")
	}
}

func TestInputAfterADroppedFrameWaitsForTheQueueToEmpty(t *testing.T) {
	t.Parallel()

	replies := make(chan error)
	rig := newTerminalRig(t, rigSetup{programs: &fakePrograms{writeReplies: replies}})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)
	drainInBackground(conn)

	letters := "abcdefghijklmnopqrst"
	queueFull := server.MaxInputQueueFrames + 1

	sendMessage(t, conn, websocket.MessageText, inputFrame(letters[:1]))
	eventually(t, "the first frame never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	for _, letter := range letters[1 : queueFull+1] {
		sendMessage(t, conn, websocket.MessageText, inputFrame(string(letter)))
	}

	settled(t, conn)

	takeNext(t, replies)
	eventually(t, "the second frame never reached the program", func() bool {
		return program.attemptsSoFar() == 2
	})

	sendMessage(t, conn, websocket.MessageText, inputFrame(letters[queueFull+1:queueFull+2]))
	settled(t, conn)

	for range queueFull - 1 {
		takeNext(t, replies)
	}

	sendMessage(t, conn, websocket.MessageText, inputFrame(letters[queueFull+2:queueFull+3]))
	takeNext(t, replies)

	want := letters[:queueFull] + letters[queueFull+2:queueFull+3]

	eventually(t, "the input after the gap never reached the program", func() bool {
		return len(program.writtenSoFar()) == len(want)
	})

	if got := string(program.writtenSoFar()); got != want {
		t.Fatalf("typed %q, want %q", got, want)
	}
}

func TestAResizeIsNeverLost(t *testing.T) {
	t.Parallel()

	gate := held(t)
	rig := newTerminalRig(t, rigSetup{programs: &fakePrograms{writeGate: gate}})
	sessionID, program := rig.start(t)
	conn := rig.open(t, sessionID)
	readOutputUntilText(t, conn)
	drainInBackground(conn)

	sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	eventually(t, "the first frame never reached the program", func() bool {
		return program.attemptsSoFar() == 1
	})

	for range server.MaxInputQueueFrames + 2 {
		sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	}

	sendMessage(t, conn, websocket.MessageText, `{"t":"resize","cols":100,"rows":30}`)
	sendMessage(t, conn, websocket.MessageText, inputFrame("x"))
	sendMessage(t, conn, websocket.MessageText, `{"t":"resize","cols":120,"rows":40}`)
	settled(t, conn)

	want := pty.Size{Columns: 120, Rows: 40}

	eventually(t, "the last resize never reached the program", func() bool {
		sizes := program.sizesSoFar()
		if len(sizes) == 0 {
			return false
		}

		return sizes[len(sizes)-1] == want
	})
}

const typistRounds = 8

func TestATypistStopsWhenItsTerminalEnds(t *testing.T) {
	t.Parallel()

	replies := make(chan error)

	t.Cleanup(func() { close(replies) })

	rig := newTerminalRig(t, rigSetup{programs: &fakePrograms{writeReplies: replies}})
	ended := make(chan pty.ID, typistRounds)

	server.SetTerminalEnded(rig.terminals, func(sessionID pty.ID) { ended <- sessionID })

	for round := range typistRounds {
		sessionID, program := rig.start(t)
		conn := rig.open(t, sessionID)
		readOutputUntilText(t, conn)

		sendMessage(t, conn, websocket.MessageText, inputFrame("a"))
		eventually(t, "the first frame never reached the program", func() bool {
			return program.attemptsSoFar() == 1
		})

		for range server.MaxInputQueueFrames {
			sendMessage(t, conn, websocket.MessageText, inputFrame("b"))
		}

		_ = conn.CloseNow()

		waitEnded(t, ended, sessionID)
		takeNext(t, replies)
		eventually(t, "the terminal was never done", func() bool {
			return server.ActiveTerminals(rig.terminals) == 0
		})

		if attempts := program.attemptsSoFar(); attempts != 1 {
			t.Fatalf("round %d: %d frames given to the program after its terminal ended, want 0",
				round, attempts-1)
		}
	}
}

func waitEnded(t *testing.T, ended <-chan pty.ID, sessionID pty.ID) {
	t.Helper()

	select {
	case got := <-ended:
		if got != sessionID {
			t.Fatalf("the terminal of %s ended, want %s", got, sessionID)
		}
	case <-time.After(testtime.Scaled(waitLimit)):
		t.Fatal("the terminal was never told to end")
	}
}

func TestAReplayOutOfTimeGivesItsBytesBackAtOnce(t *testing.T) {
	t.Parallel()

	host := &scriptedHost{replay: []byte(strings.Repeat("r", server.MaxReplayBytesInFlight))}
	rig := newTerminalRig(t, rigSetup{
		host:  host,
		times: server.TerminalTimes{ReplayWriteTimeout: time.Nanosecond},
	})

	rig.open(t, sessionShape)

	deadline := time.Now().Add(testtime.Scaled(2 * time.Second))

	for rig.dial(t, sessionShape, nil).err != nil {
		if time.Now().After(deadline) {
			t.Fatal("the replay's bytes were held while its close waited for the peer")
		}

		time.Sleep(waitPoll)
	}
}
