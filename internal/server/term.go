package server

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/claytoncasey01/conn/internal/pty"
)

const (
	terminalPrefix = "/api/term/"

	maxInputFrameBytes    = 64 << 10
	maxFrameEnvelopeBytes = 256
	maxFrameBytes         = maxInputFrameBytes + maxFrameEnvelopeBytes
	maxOutputFrameBytes   = 64 << 10
	// maxConnections exceeds the host's sessions times their viewers, so it only refuses a flood.
	maxConnections         = 64
	replaysInFlightFull    = 8
	maxReplayBytesInFlight = replaysInFlightFull * pty.MaxReplayBytes
	maxInputQueueFrames    = 16

	frameWriteTimeout  = 5 * time.Second
	replayWriteTimeout = 30 * time.Second
	pingInterval       = 15 * time.Second
	pingTimeout        = 20 * time.Second

	websocketVersion = "13"
	keyBytes         = 16
)

// HandshakeTimeout is the terminal handshake's deadline, for the route and the header read.
const HandshakeTimeout = 5 * time.Second

// TerminalsCloseTimeout bounds how long quitting waits for open terminals to close.
const TerminalsCloseTimeout = 2 * time.Second

const (
	textUpgradeRequired = "this route takes a WebSocket handshake only"
	textTooManyViewers  = "the session has too many viewers"
	textTooManyOpen     = "too many terminals are open"
	textStopping        = "conn is stopping"
	textNoSession       = "no such session"
)

// TerminalHost is what the terminal route needs of the host of sessions; *pty.Host is one.
type TerminalHost interface {
	Subscribe(sessionID pty.ID) (pty.Viewer, error)
	Write(sessionID pty.ID, data []byte) error
	Resize(sessionID pty.ID, columns, rows uint16) error
}

type terminalTimes struct {
	replayWriteTimeout time.Duration
	handshakeTimeout   time.Duration
	frameWriteTimeout  time.Duration
	pingInterval       time.Duration
	pingTimeout        time.Duration
}

// Terminals answers the terminal route for a host's sessions.
type Terminals struct {
	host        TerminalHost
	times       terminalTimes
	budgets     *budgets
	interrupts  *interrupts
	ended       func(pty.ID)
	open        chan struct{}
	replayMu    sync.Mutex
	replayBytes int
	// A hijacked connection outlives the HTTP server's shutdown, so Close ends it.
	stopping      <-chan struct{}
	stop          context.CancelFunc
	activeMu      sync.Mutex
	active        int
	closing       bool
	drained       chan struct{}
	drainedClosed bool
}

// NewTerminals answers the terminal route for host's sessions until ctx ends or Close.
func NewTerminals(ctx context.Context, host TerminalHost) *Terminals {
	if host == nil {
		panic("server: NewTerminals needs a host")
	}

	lifetime, stop := context.WithCancel(ctx)

	return &Terminals{
		host: host,
		times: terminalTimes{
			replayWriteTimeout: replayWriteTimeout,
			handshakeTimeout:   HandshakeTimeout,
			frameWriteTimeout:  frameWriteTimeout,
			pingInterval:       pingInterval,
			pingTimeout:        pingTimeout,
		},
		budgets:     newBudgets(time.Now),
		interrupts:  newInterrupts(time.Now),
		ended:       nil,
		open:        make(chan struct{}, maxConnections),
		replayMu:    sync.Mutex{},
		replayBytes: 0,
		stopping:    lifetime.Done(),
		stop:        stop,
		activeMu:    sync.Mutex{},
		active:      0,
		closing:     false,
		drained:     make(chan struct{}),

		drainedClosed: false,
	}
}

// Close closes every open terminal as going away, waiting at most TerminalsCloseTimeout.
func (t *Terminals) Close() {
	t.stop()

	t.activeMu.Lock()
	t.closing = true
	t.drainIfIdle()
	t.activeMu.Unlock()

	wait := time.NewTimer(TerminalsCloseTimeout)
	defer wait.Stop()

	select {
	case <-t.drained:
	case <-wait.C:
	}
}

func (t *Terminals) enter() bool {
	t.activeMu.Lock()
	defer t.activeMu.Unlock()

	select {
	case <-t.stopping:
		return false
	default:
	}

	t.active++

	return true
}

func (t *Terminals) leave() {
	t.activeMu.Lock()
	defer t.activeMu.Unlock()

	t.active--
	t.drainIfIdle()
}

func (t *Terminals) drainIfIdle() {
	if !t.closing {
		return
	}

	if t.active > 0 {
		return
	}

	if t.drainedClosed {
		return
	}

	t.drainedClosed = true
	close(t.drained)
}

func terminalID(urlPath string) (pty.ID, bool) {
	text, found := strings.CutPrefix(urlPath, terminalPrefix)
	if !found {
		return "", false
	}

	sessionID, err := pty.ParseID(text)
	if err != nil {
		return "", false
	}

	return sessionID, true
}

func (s *Server) terminal(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if !strings.HasPrefix(urlPath, terminalPrefix) {
		return false
	}

	if urlPath == terminalBackgroundPath {
		s.terminalBackground(w, r)

		return true
	}

	if sessionID, isInterrupt := interruptID(urlPath); isInterrupt {
		if s.Terminals == nil {
			sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

			return true
		}

		s.Terminals.interrupt(w, r, sessionID)

		return true
	}

	sessionID, found := terminalID(urlPath)
	if !found {
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

		return true
	}

	if s.Terminals == nil {
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

		return true
	}

	s.Terminals.serve(w, r, sessionID)

	return true
}

func (t *Terminals) serve(w http.ResponseWriter, r *http.Request, sessionID pty.ID) {
	if !wellFormedHandshake(r) {
		w.Header().Set("Upgrade", "websocket")
		sendJSON(w, http.StatusUpgradeRequired, errorBody{Error: textUpgradeRequired})

		return
	}

	// Stopping is looked at on its own: a select with a free place beside it could pick either.
	if !t.enter() {
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: textStopping})

		return
	}

	defer t.leave()

	select {
	case t.open <- struct{}{}:
	default:
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: textTooManyOpen})

		return
	}

	defer func() { <-t.open }()

	viewer, err := t.host.Subscribe(sessionID)
	if err != nil {
		refuseViewer(w, err)

		return
	}

	replay := viewer.Replay
	viewer.Replay = nil

	defer func() { viewer.Close() }()

	t.serveViewer(w, r, viewer, replay, sessionID)
}

func (t *Terminals) serveViewer(
	w http.ResponseWriter, r *http.Request, viewer pty.Viewer, replay []byte, sessionID pty.ID,
) {
	replaySize := len(replay)
	if !t.takeReplay(replaySize) {
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: textTooManyOpen})

		return
	}

	replayWritten := sync.OnceFunc(func() { t.giveReplay(replaySize) })
	defer replayWritten()

	t.budgets.join(sessionID)
	defer t.budgets.leave(sessionID)

	conn := t.accept(w, r)
	if conn == nil {
		return
	}

	defer func() { _ = conn.CloseNow() }()

	t.run(conn, viewer, sessionID, replay, replayWritten)
}

func (t *Terminals) takeReplay(size int) bool {
	t.replayMu.Lock()
	defer t.replayMu.Unlock()

	if t.replayBytes+size > maxReplayBytesInFlight {
		return false
	}

	t.replayBytes += size

	return true
}

func (t *Terminals) giveReplay(size int) {
	t.replayMu.Lock()
	defer t.replayMu.Unlock()

	t.replayBytes -= size
}

func refuseViewer(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pty.ErrNoSession):
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNoSession})
	case errors.Is(err, pty.ErrViewersFull):
		sendJSON(w, http.StatusServiceUnavailable, errorBody{Error: textTooManyViewers})
	default:
		sendJSON(w, http.StatusInternalServerError, errorBody{Error: textFailed})
	}
}

// The library's refusals quote the request's headers, so refuse in the server's own words.
func wellFormedHandshake(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}

	if !asksForWebSocket(r.Header) {
		return false
	}

	versions := r.Header.Values("Sec-WebSocket-Version")
	if len(versions) != 1 {
		return false
	}

	if versions[0] != websocketVersion {
		return false
	}

	keys := r.Header.Values("Sec-WebSocket-Key")
	if len(keys) != 1 {
		return false
	}

	nonce, err := base64.StdEncoding.DecodeString(strings.TrimSpace(keys[0]))
	if err != nil {
		return false
	}

	return len(nonce) == keyBytes
}

// Taking the connection over clears the server's deadlines, so the terminal outlives them.
func (t *Terminals) accept(w http.ResponseWriter, r *http.Request) *websocket.Conn {
	err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(t.times.handshakeTimeout))
	if err != nil {
		sendJSON(w, http.StatusInternalServerError, errorBody{Error: textFailed})

		return nil
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Only the protocol's name is offered, so the secret's protocol is never echoed.
		Subprotocols:         []string{terminalProtocol},
		InsecureSkipVerify:   false,
		OriginPatterns:       nil,
		CompressionMode:      websocket.CompressionDisabled,
		CompressionThreshold: 0,
		OnPingReceived:       nil,
		OnPongReceived:       nil,
	})
	if err != nil {
		// Accept's error quotes the request, so it is not logged.
		return nil
	}

	if conn.Subprotocol() != terminalProtocol {
		_ = conn.Close(websocket.StatusPolicyViolation, reasonMalformed)

		return nil
	}

	conn.SetReadLimit(maxFrameBytes)

	return conn
}
