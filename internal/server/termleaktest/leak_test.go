//go:build unix

package termleaktest_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/sys/unix"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	rounds             = 5
	maxViewers         = 4
	maxDescriptorsScan = 4096
	waitLimit          = 5 * time.Second
	settlePoll         = 10 * time.Millisecond
	handshakeKey       = "dGhlIHNhbXBsZSBub25jZQ=="
)

type rig struct {
	key       secret.Secret
	address   string
	sessionID pty.ID
}

func TestOpeningAndClosingTerminalsLeavesNothingBehind(t *testing.T) {
	t.Parallel()

	previous := debug.SetGCPercent(-1)
	defer debug.SetGCPercent(previous)

	served := newRig(t)

	leaveEveryWay(t, served)
	waitPlacesFree(t, served)

	descriptors := descriptorsOpen()
	goroutines := runtime.NumGoroutine()

	for range rounds {
		leaveEveryWay(t, served)
	}

	waitPlacesFree(t, served)
	waitSettled(t, "goroutines", goroutines, runtime.NumGoroutine)
	waitSettled(t, "descriptors", descriptors, descriptorsOpen)
}

func newRig(t *testing.T) rig {
	t.Helper()

	key, err := secret.New()
	if err != nil {
		t.Fatal(err)
	}

	host := pty.NewHost(pty.Config{
		Spawner: pty.Spawn, Limits: pty.DefaultLimits(), Answers: pty.Answers{},
	})

	sessionID, err := host.Start(t.Context(), pty.Spec{
		Argv: []string{"/bin/sh", "-c", "exec cat"}, Dir: t.TempDir(), Env: nil, Name: "leak",
	})
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("terminals are not supported here")
	}

	if err != nil {
		t.Fatal(err)
	}

	lifetime, stop := context.WithCancel(context.Background())
	test := httptest.NewServer(&server.Server{
		UI:        fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
		Secret:    key,
		Terminals: server.NewTerminals(lifetime, host),
	})

	t.Cleanup(func() {
		stop()
		test.Close()

		_ = host.StopAll(context.Background())
	})

	return rig{key: key, address: strings.TrimPrefix(test.URL, "http://"), sessionID: sessionID}
}

func leaveEveryWay(t *testing.T, served rig) {
	t.Helper()

	conn := dial(t, served)
	_ = conn.Close(websocket.StatusNormalClosure, "")

	_ = dial(t, served).CloseNow()

	conn = dial(t, served)

	_, replayed, err := conn.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if string(replayed) != `{"t":"replay-end"}` {
		t.Fatal("the replay of a program that printed nothing was not just its end")
	}

	_ = conn.Write(t.Context(), websocket.MessageText, []byte(`{"t":"exec"}`))

	_, _, err = conn.Read(t.Context())
	if err == nil {
		t.Fatal("a frame of an unknown type was taken")
	}

	_ = conn.CloseNow()

	request := handshake(served)
	rawSend(t, served, request[:len(request)/2])
	rawSend(t, served, request)
}

func dial(t *testing.T, served rig) *websocket.Conn {
	t.Helper()

	header := http.Header{}
	header.Set("Origin", "http://"+served.address)

	conn, err := tryDial(t, served)
	if err != nil {
		t.Fatalf("the page's handshake was refused: %v", err)
	}

	return conn
}

func tryDial(t *testing.T, served rig) (*websocket.Conn, error) {
	t.Helper()

	header := http.Header{}
	header.Set("Origin", "http://"+served.address)

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	conn, response, err := websocket.Dial(ctx,
		"ws://"+served.address+"/api/term/"+string(served.sessionID),
		&websocket.DialOptions{
			HTTPClient: nil, HTTPHeader: header, Host: "",
			Subprotocols:    []string{"conn.term.v1", "conn.key." + served.key.String()},
			CompressionMode: websocket.CompressionDisabled, CompressionThreshold: 0,
			OnPingReceived: nil, OnPongReceived: nil,
		})
	if response != nil {
		if response.Body != nil {
			_ = response.Body.Close()
		}
	}

	if err != nil {
		return nil, fmt.Errorf("dialing the terminal: %w", err)
	}

	return conn, nil
}

func handshake(served rig) string {
	return "GET /api/term/" + string(served.sessionID) + " HTTP/1.1\r\n" +
		"Host: " + served.address + "\r\n" +
		"Origin: http://" + served.address + "\r\n" +
		"Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + handshakeKey + "\r\n" +
		"Sec-WebSocket-Protocol: conn.term.v1, conn.key." + served.key.String() + "\r\n\r\n"
}

func rawSend(t *testing.T, served rig, text string) {
	t.Helper()

	var dialer net.Dialer

	conn, err := dialer.DialContext(t.Context(), "tcp", served.address)
	if err != nil {
		t.Fatal(err)
	}

	_, err = conn.Write([]byte(text))
	if err != nil {
		t.Fatal(err)
	}

	_ = conn.Close()
}

func waitPlacesFree(t *testing.T, served rig) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		if openAtOnce(t, served) {
			return
		}

		time.Sleep(settlePoll)
	}

	t.Fatal("the places of viewers that left were never freed")
}

func openAtOnce(t *testing.T, served rig) bool {
	t.Helper()

	opened := make([]*websocket.Conn, 0, maxViewers)

	defer func() {
		for _, conn := range opened {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}
	}()

	for range maxViewers {
		conn, err := tryDial(t, served)
		if err != nil {
			return false
		}

		opened = append(opened, conn)
	}

	return true
}

func descriptorsOpen() int {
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

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		if count() <= baseline {
			return
		}

		time.Sleep(settlePoll)
	}

	t.Fatalf("%s: %d after the terminals were left, %d before", what, count(), baseline)
}
