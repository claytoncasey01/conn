package server_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const replayEnd = `{"t":"replay-end"}`

type terminalRig struct {
	key       secret.Secret
	programs  *fakePrograms
	host      *pty.Host
	counted   *countedHost
	address   string
	stop      context.CancelFunc
	terminals *server.Terminals
}

type rigSetup struct {
	times       server.TerminalTimes
	spawner     pty.Spawner
	readTimeout time.Duration
	logger      *lockedBuffer
	host        server.TerminalHost
	programs    *fakePrograms
}

func newTerminalRig(t *testing.T, setup rigSetup) *terminalRig {
	t.Helper()

	key, err := secret.New()
	if err != nil {
		t.Fatal(err)
	}

	programs, host := rigHost(setup)
	counted := &countedHost{host: host}
	lifetime, stop := context.WithCancel(context.Background())

	var behind server.TerminalHost = counted
	if setup.host != nil {
		behind = setup.host
	}

	terminals := server.NewTerminalsTimed(lifetime, behind, rigTimes(setup))
	handler := &server.Server{UI: bundle(), Secret: key, Terminals: terminals}

	if setup.logger != nil {
		handler.Logger = newLogger(setup.logger)
	}

	test := httptest.NewUnstartedServer(handler)
	test.Config.ReadTimeout = setup.readTimeout
	test.Start()

	t.Cleanup(func() {
		stop()
		test.Close()

		_ = host.StopAll(context.Background())
	})

	return &terminalRig{
		key: key, programs: programs, host: host, counted: counted,
		address: strings.TrimPrefix(test.URL, "http://"), stop: stop, terminals: terminals,
	}
}

func rigHost(setup rigSetup) (*fakePrograms, *pty.Host) {
	programs := setup.programs
	if programs == nil {
		programs = &fakePrograms{}
	}

	spawner := setup.spawner
	if spawner == nil {
		spawner = programs.spawn
	}

	return programs, pty.NewHost(pty.Config{
		Spawner: spawner, Limits: pty.DefaultLimits(), Answers: pty.Answers{},
	})
}

func rigTimes(setup rigSetup) server.TerminalTimes {
	times := setup.times
	if times.PingInterval == 0 {
		times.PingInterval = rigPingInterval
	}

	return times
}

func (rig *terminalRig) start(t *testing.T) (pty.ID, *fakeProgram) {
	t.Helper()

	sessionID := rig.startSpec(t, pty.Spec{
		Argv: []string{"/bin/true"}, Dir: "/", Env: nil, Name: "terminal test",
	})

	return sessionID, rig.programs.lastStarted()
}

func (rig *terminalRig) startSpec(t *testing.T, spec pty.Spec) pty.ID {
	t.Helper()

	sessionID, err := rig.host.Start(t.Context(), spec)
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("terminals are not supported here")
	}

	if err != nil {
		t.Fatal(err)
	}

	return sessionID
}

func (rig *terminalRig) options() *websocket.DialOptions {
	header := http.Header{}
	header.Set("Origin", "http://"+rig.address)

	return &websocket.DialOptions{
		HTTPClient: nil, HTTPHeader: header, Host: "",
		Subprotocols:    []string{terminalProtocol, keyProtocol + rig.key.String()},
		CompressionMode: websocket.CompressionDisabled, CompressionThreshold: 0,
		OnPingReceived: nil, OnPongReceived: nil,
	}
}

type handshake struct {
	conn   *websocket.Conn
	status int
	header http.Header
	body   string
	err    error
}

func (rig *terminalRig) dial(
	t *testing.T, path string, change func(*websocket.DialOptions) string,
) handshake {
	t.Helper()

	options := rig.options()
	if change != nil {
		path += change(options)
	}

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	conn, response, err := websocket.Dial(ctx, "ws://"+rig.address+"/api/term/"+path, options)

	got := handshake{conn: conn, status: 0, header: nil, body: "", err: err}

	if conn != nil {
		conn.SetReadLimit(maxClientReadBytes)
		t.Cleanup(func() { _ = conn.CloseNow() })
	}

	if response == nil {
		return got
	}

	if response.Body != nil {
		defer func() { _ = response.Body.Close() }()
	}

	got.status = response.StatusCode
	got.header = response.Header

	got.body = takeBody(t, response)

	return got
}

func takeBody(t *testing.T, response *http.Response) string {
	t.Helper()

	if response.Body == nil {
		return ""
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}

	return string(body)
}

func (rig *terminalRig) open(t *testing.T, sessionID pty.ID) *websocket.Conn {
	t.Helper()

	got := rig.dial(t, string(sessionID), nil)
	if got.err != nil {
		t.Fatalf("the page's handshake was refused: status %d: %v", got.status, got.err)
	}

	return got.conn
}

func read(t *testing.T, conn *websocket.Conn) (websocket.MessageType, []byte) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	kind, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading the terminal: %v", err)
	}

	return kind, data
}

func readOutputUntilText(t *testing.T, conn *websocket.Conn) ([]byte, string) {
	t.Helper()

	var output []byte

	for range maxMessages {
		kind, data := read(t, conn)
		if kind == websocket.MessageText {
			return output, string(data)
		}

		output = append(output, data...)
	}

	t.Fatalf("no text message in %d messages", maxMessages)

	return nil, ""
}

const maxMessages = 100_000

const maxClientReadBytes = 1 << 20

const screenLinesRead = 100

func readOutputUntil(t *testing.T, conn *websocket.Conn, want string) {
	t.Helper()

	var output []byte

	for range maxMessages {
		kind, data := read(t, conn)
		if kind == websocket.MessageText {
			t.Fatalf("a text message before the output: %s", data)
		}

		output = append(output, data...)
		if bytes.Contains(output, []byte(want)) {
			return
		}
	}

	t.Fatalf("the output never held %q", want)
}

func closeCode(t *testing.T, conn *websocket.Conn) websocket.StatusCode {
	t.Helper()

	code, _ := closeReason(t, conn)

	return code
}

func closeReason(t *testing.T, conn *websocket.Conn) (websocket.StatusCode, string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	for range maxMessages {
		_, _, err := conn.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal("the connection was not closed in time")
			}

			closed, isClose := errors.AsType[websocket.CloseError](err)
			if isClose {
				return closed.Code, closed.Reason
			}

			return websocket.CloseStatus(err), ""
		}
	}

	t.Fatalf("the connection was still open after %d messages", maxMessages)

	return 0, ""
}

const reasonInputRate = "input over the session's rate"

func sendTyped(t *testing.T, conn *websocket.Conn, program *fakeProgram, frame string, typed int) {
	t.Helper()

	sendMessage(t, conn, websocket.MessageText, frame)

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for len(program.writtenSoFar()) < typed {
		if time.Now().After(deadline) {
			t.Fatalf("the program was given %d bytes, want %d", len(program.writtenSoFar()), typed)
		}

		time.Sleep(typedPoll)
	}
}

const rigPingInterval = 24 * time.Hour

const typedPoll = 100 * time.Microsecond

func sendMessage(t *testing.T, conn *websocket.Conn, kind websocket.MessageType, data string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), testtime.Scaled(waitLimit))
	defer cancel()

	err := conn.Write(ctx, kind, []byte(data))
	if err != nil {
		t.Fatalf("writing to the terminal: %v", err)
	}
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(waitLimit))

	for time.Now().Before(deadline) {
		if check() {
			return
		}

		time.Sleep(waitPoll)
	}

	t.Fatal(what)
}

func waitShown(t *testing.T, host *pty.Host, sessionID pty.ID, text string) {
	t.Helper()

	eventually(t, "the screen never showed the output", func() bool {
		lines, _, err := host.ScreenLines(sessionID, screenLinesRead)
		if err != nil {
			t.Fatal(err)
		}

		return strings.Contains(strings.Join(lines, "\n"), text)
	})
}
