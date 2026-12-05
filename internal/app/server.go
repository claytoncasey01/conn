package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/claytoncasey01/conn"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/drysession"
	"github.com/claytoncasey01/conn/internal/hosted"
	"github.com/claytoncasey01/conn/internal/instance"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/secret"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	defaultPort = 7777
	maxPort     = 65535
)

// ShutdownTimeout is how long a stopping server gives open requests to finish.
const ShutdownTimeout = 2 * time.Second

// quitStopTimeout is above the host's 5 s grace for a polite stop.
const quitStopTimeout = 7 * time.Second

// quitResumeTimeout is above the longest git read of a review's origin (10 s).
const quitResumeTimeout = 10 * time.Second

// QuitTimeout is the most a stopping server takes to let its data folder go.
const QuitTimeout = ShutdownTimeout + server.TerminalsCloseTimeout + quitResumeTimeout +
	quitStopTimeout

// writeTimeout is 0 on purpose: a page's live-update stream stays open.
const (
	readHeaderTimeout = server.HandshakeTimeout
	readTimeout       = 30 * time.Second
	writeTimeout      = 0
	idleTimeout       = 60 * time.Second

	maxHeaderBytes = 1 << 20
)

var errNotPort = errors.New("CONN_PORT is not a port")

// PortTakenError is a port another program holds.
type PortTakenError struct {
	Port int

	err error
}

func (e PortTakenError) Error() string {
	return "port " + strconv.Itoa(e.Port) +
		" is in use by another program: set CONN_PORT to a free port"
}

func (e PortTakenError) Unwrap() error { return e.err }

// Server is a Conn serving on a data folder, started by Start.
type Server struct {
	// URL is where it answers; it never holds the secret.
	URL    string
	Secret secret.Secret

	done         chan struct{}
	err          error
	resumed      chan struct{}
	recorded     chan struct{}
	recordedOnce sync.Once
}

// Done is closed after the server has shut down and let the data folder go.
func (s *Server) Done() <-chan struct{} { return s.done }

// Recorded is closed once the quit has written the record of the hosted sessions that run.
func (s *Server) Recorded() <-chan struct{} { return s.recorded }

// Resumed is closed once the launch has resumed the last quit's hosted sessions.
func (s *Server) Resumed() <-chan struct{} { return s.resumed }

// Err is why the server ended: nil after a clean shutdown, and nil while it still runs.
func (s *Server) Err() error {
	select {
	case <-s.done:
		return s.err
	default:
		return nil
	}
}

// Ended is a Server at url that has already shut down with err (nil for a clean shutdown).
func Ended(url string, err error) *Server {
	done := make(chan struct{})
	close(done)

	return &Server{
		URL: url, Secret: secret.Secret{}, done: done, err: err, resumed: done, recorded: done,
		recordedOnce: sync.Once{},
	}
}

// Start takes the data folder's lock and serves until ctx ends, then shuts down.
func Start(ctx context.Context, lookup config.LookupFunc, stderr io.Writer) (*Server, error) {
	return StartWith(ctx, lookup, stderr, pty.NewHost(pty.Config{
		Spawner: drysession.Spawner(pty.Spawn), Limits: pty.DefaultLimits(),
		Answers: pty.Answers{Background: defaultBackground()}, TurnWaited: nil,
	}))
}

// StartWith is Start with host running the hosted sessions.
func StartWith(
	ctx context.Context, lookup config.LookupFunc, stderr io.Writer, host *pty.Host,
) (*Server, error) {
	portNumber, err := port(lookup)
	if err != nil {
		return nil, err
	}

	cfg := config.FromEnv(lookup)

	key, err := secret.New()
	if err != nil {
		return nil, fmt.Errorf("starting conn: %w", err)
	}

	held, err := instance.Acquire(cfg.DataDir)
	if err != nil {
		return nil, err
	}

	logger := log.New(stderr, "", 0)
	store := loadSettings(cfg.DataDir, logger, stderr)

	cfg, removeSeed := seedDry(cfg, store, stderr)
	release := func() {
		removeSeed()

		_ = held.Release()
	}

	listener, address, err := listenAndPublish(ctx, held, portNumber, key)
	if err != nil {
		release()

		return nil, err
	}

	recorded := lastRecord(cfg.DataDir, store, stderr)

	serveCtx, cancel := context.WithCancel(ctx)
	running := newServer(address, key)
	handler, life := newHandler(serveCtx, cfg, store, logger, ui(lookup), host)
	terminals := server.NewTerminals(context.WithoutCancel(ctx), host)
	completeHandler(handler, key, host, terminals)

	running.serveAndResume(serveCtx, launched{
		handler: handler, listener: listener, life: life, host: host, recorded: recorded,
		steps: quitStepsOf(life, running.resumed, terminals.Close, cancel, func() {
			stopHosted(context.WithoutCancel(ctx), host, stderr)
		}, release),
	})

	return running, nil
}

func newServer(address string, key secret.Secret) *Server {
	return &Server{
		URL: address, Secret: key, done: make(chan struct{}), err: nil,
		resumed: make(chan struct{}), recorded: make(chan struct{}), recordedOnce: sync.Once{},
	}
}

type launched struct {
	handler  *server.Server
	listener net.Listener
	life     hostedLife
	host     *pty.Host
	recorded launchResume
	steps    quitSteps
}

func (s *Server) serveAndResume(ctx context.Context, launch launched) {
	launch.life.recorder.Carry(launch.recorded.records)
	launch.life.settle.recordedFrom(launch.recorded.records)

	steps := launch.steps
	record := steps.record
	steps.record = func() {
		record()
		s.recordedOnce.Do(func() { close(s.recorded) })
	}

	go s.serve(ctx, newHTTPServer(launch.handler), launch.listener, steps)

	go func() {
		defer close(s.resumed)

		resumeRecorded(ctx, launch.life, launch.host, launch.recorded)
	}()
}

func waitForResume(resumed <-chan struct{}, timeout time.Duration) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-resumed:
	case <-timer.C:
	}
}

func completeHandler(
	handler *server.Server, key secret.Secret, host *pty.Host, terminals *server.Terminals,
) {
	handler.Secret = key
	handler.TerminalBackground = func(colour pty.RGB) {
		host.SetAnswers(pty.Answers{Background: colour})
	}
	handler.Terminals = terminals
}

func lastRecord(dataDir string, store *settings.Store, stderr io.Writer) launchResume {
	err := hosted.RemoveTemporaries(dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "conn: %v\n", err)
	}

	records, readErr := hosted.Read(dataDir)
	if readErr != nil {
		err = hosted.SetAside(dataDir)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "conn: %v\n", err)
		}
	}

	return launchResume{
		sessions: store.Get().Sessions, records: records, readErr: readErr, checks: nil,
		start: nil, ready: nil, stderr: stderr,
	}
}

func resumeRecorded(ctx context.Context, life hostedLife, host *pty.Host, plan launchResume) {
	plan.checks = life.checks
	plan.start = resumeStart(insideOpener(host), life.recorder)
	plan.ready = func(ctx context.Context) error {
		return waitForFirstTick(ctx, life.ticked, life.tickTimeout)
	}
	outcome := resumeAtLaunch(ctx, plan)
	life.recorder.Carry(outcome.Unreached)
	life.resumed.set(outcome.Resumed)
	life.bump()
	life.recorder.Sync()
	life.settle.finish(nowMs())

	go life.recorder.Run(ctx)
}

type quitSteps struct {
	record         func()
	closeTerminals func()
	cancel         func()
	waitResume     func()
	stopSessions   func()
	release        func()
}

func quitStepsOf(life hostedLife, resumed <-chan struct{},
	closeTerminals, cancel, stopSessions, release func(),
) quitSteps {
	return quitSteps{
		record: life.recorder.Freeze, closeTerminals: closeTerminals, cancel: cancel,
		waitResume:   func() { waitForResume(resumed, quitResumeTimeout) },
		stopSessions: stopSessions, release: release,
	}
}

func quit(steps quitSteps) {
	steps.record()
	steps.closeTerminals()
	steps.cancel()
	steps.waitResume()
	steps.stopSessions()
	steps.release()
}

func stopHosted(ctx context.Context, host *pty.Host, stderr io.Writer) {
	ctx, cancel := context.WithTimeout(ctx, quitStopTimeout)
	defer cancel()

	err := host.StopAll(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "conn: hosted sessions did not all stop: %v\n", err)
	}
}

func listenAndPublish(
	ctx context.Context, held *instance.Lock, portNumber int, key secret.Secret,
) (net.Listener, string, error) {
	listener, err := listen(ctx, portNumber)
	if err != nil {
		return nil, "", err
	}

	address := "http://" + listener.Addr().String()

	err = held.Publish(instance.Holder{PID: os.Getpid(), URL: address, Secret: key})
	if err != nil {
		_ = listener.Close()

		return nil, "", err
	}

	return listener, address, nil
}

func (s *Server) serve(
	ctx context.Context, httpServer *http.Server, listener net.Listener, steps quitSteps,
) {
	defer close(s.done)
	defer quit(steps)

	served := make(chan error, 1)

	go func() { served <- httpServer.Serve(listener) }()

	select {
	case err := <-served:
		_ = httpServer.Close()

		if !errors.Is(err, http.ErrServerClosed) {
			s.err = err
		}

		return
	case <-ctx.Done():
	}

	steps.record()

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
	defer cancel()

	err := httpServer.Shutdown(shutdownCtx)
	if err != nil {
		_ = httpServer.Close()
	}
}

func listen(ctx context.Context, portNumber int) (net.Listener, error) {
	var listenConfig net.ListenConfig

	address := net.JoinHostPort(server.Host, strconv.Itoa(portNumber))

	listener, err := listenConfig.Listen(ctx, "tcp", address)
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, PortTakenError{Port: portNumber, err: err}
	}

	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", address, err)
	}

	return listener, nil
}

func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

func port(lookup config.LookupFunc) (int, error) {
	value, _ := lookup("CONN_PORT")
	value = strings.TrimSpace(value)

	if value == "" {
		return defaultPort, nil
	}

	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", errNotPort, value)
	}

	if number < 0 {
		return 0, fmt.Errorf("%w: %q", errNotPort, value)
	}

	if number > maxPort {
		return 0, fmt.Errorf("%w: %q", errNotPort, value)
	}

	return number, nil
}

func ui(lookup config.LookupFunc) fs.FS {
	folder, _ := lookup("CONN_DIST")
	folder = strings.TrimSpace(folder)

	if folder == "" {
		return conn.UI()
	}

	absolute, err := filepath.Abs(folder)
	if err == nil {
		folder = absolute
	}

	return os.DirFS(folder)
}
