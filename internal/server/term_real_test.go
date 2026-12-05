package server_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/testtime"
)

// The program stays alive after its answer, since macOS drops unread output when it exits.
func TestARealProgramRoundTripsThroughTheTerminal(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{spawner: pty.Spawn})

	sessionID := rig.startSpec(t, pty.Spec{
		Argv: []string{
			"/bin/sh", "-c",
			`printf 'ready\n'; read line; printf 'got:%s:end\n' "$line"; read rest`,
		},
		Dir: t.TempDir(), Env: nil, Name: "round trip",
	})

	conn := rig.open(t, sessionID)

	replay, text := readOutputUntilText(t, conn)
	if text != replayEnd {
		t.Fatalf("text %s, want %s", text, replayEnd)
	}

	if !bytes.Contains(replay, []byte("ready")) {
		readOutputUntil(t, conn, "ready")
	}

	sendMessage(t, conn, websocket.MessageText, inputFrame(`hello\r`))
	readOutputUntil(t, conn, "got:hello:end")
}

const mouseMotion = `\u001b[<35;10;10M`

func TestARealProgramThatStopsReadingKeepsItsTerminal(t *testing.T) {
	t.Parallel()

	rig := newTerminalRig(t, rigSetup{spawner: pty.Spawn})
	folder := t.TempDir()
	sessionID := startNotReading(t, rig, folder)
	conn := rig.open(t, sessionID)

	replay, _ := readOutputUntilText(t, conn)
	if !bytes.Contains(replay, []byte("ready")) {
		readOutputUntil(t, conn, "ready")
	}

	for range 150 {
		sendMessage(t, conn, websocket.MessageText, inputFrame(mouseMotion))
		time.Sleep(time.Second / 60)
	}

	err := os.WriteFile(filepath.Join(folder, "go"), nil, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	typeUntilTaken(t, conn)
}

const (
	notReadingWaitLimit = 30 * time.Second
	notReadingPoll      = 50 * time.Millisecond
)

func startNotReading(t *testing.T, rig *terminalRig, folder string) pty.ID {
	t.Helper()

	waits := int(testtime.Scaled(notReadingWaitLimit) / notReadingPoll)

	return rig.startSpec(t, pty.Spec{
		Argv: []string{
			"/bin/sh", "-c",
			`stty raw -echo; printf 'ready\n'; ` +
				`for n in $(seq 1 "$1"); do if [ -e go ]; then break; fi; sleep 0.05; done; ` +
				`if [ ! -e go ]; then printf 'gave-up\n'; fi; printf 'reading\n'; ` +
				`stty -raw; while read line; do printf 'got:%s:end\n' "$line"; done`,
			"sh", strconv.Itoa(waits),
		},
		Dir: folder, Env: nil, Name: "not reading",
	})
}

func typeUntilTaken(t *testing.T, conn *websocket.Conn) {
	t.Helper()

	output := &lockedBuffer{}
	readErr := make(chan error, 1)

	go func() {
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				readErr <- err

				return
			}

			_, _ = output.Write(data)
		}
	}()

	deadline := time.Now().Add(testtime.Scaled(4 * waitLimit))

	for !strings.Contains(output.String(), "got:after:end") {
		select {
		case err := <-readErr:
			t.Fatalf("the terminal was closed: %v", err)
		case <-time.After(time.Second):
		}

		if strings.Contains(output.String(), "gave-up") {
			t.Fatal("the program read again before the test's motion was sent")
		}

		if time.Now().After(deadline) {
			t.Fatal("the terminal never took input again")
		}

		sendMessage(t, conn, websocket.MessageText, inputFrame(`\rafter\r`))
	}

	if strings.Contains(output.String(), "gave-up") {
		t.Fatal("the program read again before the test's motion was sent")
	}
}
