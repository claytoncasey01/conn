package rex

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/codingtool"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	maxEventBytes       = 64 << 10
	maxEventStderrBytes = 4 << 10
	minRetryWait        = time.Second
	maxRetryWait        = time.Minute
	retryWaitGrowth     = 2
	// Ready lists at most maxTerminals running a tool, looking at no more than maxSessions and
	// maxBlocks in all, and at most maxRecords of a terminal's statuses.
	maxTerminals = 16
	maxSessions  = 64
	maxBlocks    = 256
	maxRecords   = 64
	// A status message is clipped in Rex; ready counts its bytes to stay under maxEventBytes.
	maxMessageBytes = 512
	// At connection, at most maxServerTerminals are listed, each with at most maxServers.
	maxServers         = 16
	maxPorts           = 64
	maxServerTerminals = 32
	maxPort            = 65535
)

// eventScriptBody is the script Rex runs for the event stream, below the values Conn sets.
//
//go:embed events.lua
var eventScriptBody string

func eventScript() string {
	apps := make([]string, 0, len(codingtool.Listed()))
	for _, app := range codingtool.Listed() {
		apps = append(apps, fmt.Sprintf("[%q] = true", app))
	}

	values := fmt.Sprintf("local listed = {%s}\n", strings.Join(apps, ", ")) +
		fmt.Sprintf("local maxTerminals, maxSessions, maxBlocks, maxRecords = %d, %d, %d, %d\n",
			maxTerminals, maxSessions, maxBlocks, maxRecords) +
		fmt.Sprintf("local maxServers, maxPorts, maxServerTerminals = %d, %d, %d\n",
			maxServers, maxPorts, maxServerTerminals) +
		fmt.Sprintf("local maxMessageBytes, maxLineBytes, beatSeconds = %d, %d, %d\n",
			maxMessageBytes, maxEventBytes, int(termapp.BeatEvery/time.Second))

	return values + eventScriptBody
}

// Streamer runs rex with args until it or ctx ends, handing onLine each line it prints; the line
// is valid only during the call.
type Streamer func(ctx context.Context, args []string, onLine func(line []byte)) run.Result

func streamCommand(program Program) Streamer {
	return func(ctx context.Context, args []string, onLine func(line []byte)) run.Result {
		bin, err := locate(program, exec.LookPath, isExecutable)
		if err != nil {
			return failure(err)
		}

		return run.Lines(ctx, bin, args, run.LinesOpts{
			MaxLineBytes: maxEventBytes, MaxStderrBytes: maxEventStderrBytes,
		}, onLine)
	}
}

// Follow follows Rex's events through the rex program, never starting a Rex server.
func Follow(program Program) termapp.Follow {
	return FollowWith(streamCommand(program), pause)
}

// FollowWith follows Rex's events through stream, waiting between connections with pause.
func FollowWith(
	stream Streamer, pause func(ctx context.Context, wait time.Duration) bool,
) termapp.Follow {
	args := []string{noAutostart, "do", "-e", eventScript(), "--all"}

	return func(ctx context.Context, out chan<- termapp.Event) {
		wait := minRetryWait

		for ctx.Err() == nil {
			if connect(ctx, stream, args, out) {
				wait = minRetryWait
			}

			ended := termapp.Event{Kind: termapp.EventEnded, Block: "", Status: nil}
			if !send(ctx, out, ended) {
				return
			}

			if !pause(ctx, wait) {
				return
			}

			wait = min(retryWaitGrowth*wait, maxRetryWait)
		}
	}
}

// connect is one run of the script; it says whether the server answered a beat in it.
// A change the loop has no room for ends the run, so the loop polls rather than Rex waiting.
func connect(
	ctx context.Context, stream Streamer, args []string, out chan<- termapp.Event,
) bool {
	connection, cut := context.WithCancel(ctx)
	defer cut()

	beat := false

	// How the run ended changes nothing: the next one waits either way.
	_ = stream(connection, args, func(line []byte) {
		event, err := parseEvent(line)
		if err != nil || connection.Err() != nil {
			return
		}

		select {
		case out <- event:
			beat = beat || event.Kind == termapp.EventBeat
		default:
			cut()
		}
	})

	return beat
}

func send(ctx context.Context, out chan<- termapp.Event, event termapp.Event) bool {
	select {
	case out <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func pause(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func parseEvent(line []byte) (termapp.Event, error) {
	event := termapp.Event{Kind: "", Block: "", Status: nil}

	object, err := readObject(line)
	if err != nil {
		return event, err
	}

	kind, err := stringField(object, "type")
	if err != nil {
		return event, err
	}

	event.Kind = termapp.EventKind(kind)

	switch event.Kind {
	case termapp.EventReady:
		event.Terminals, err = terminalsField(object)

		return event, err
	case termapp.EventBeat:
		return event, nil
	case termapp.EventStatus:
		return statusEvent(object, event)
	case termapp.EventCleared, termapp.EventProgram:
		event.Block, err = blockField(object)

		return event, err
	case termapp.EventServers:
		return serversEvent(object, event)
	case termapp.EventEnded:
		return event, shapeError("the script never prints %q", kind)
	default:
		return event, shapeError("%q is not an event Conn reads", kind)
	}
}

func serversEvent(object *js.Object, event termapp.Event) (termapp.Event, error) {
	block, err := blockField(object)
	if err != nil {
		return event, err
	}

	event.Block = block

	// Rex's encoder writes an empty list as {}, so the script leaves it out.
	if _, present := object.Get("servers"); !present {
		return event, nil
	}

	list, err := listField(object, "servers")
	if err != nil {
		return event, err
	}

	if len(list) > maxServers {
		return event, fmt.Errorf("%w: %d servers, at most %d", ErrTooMany, len(list), maxServers)
	}

	for _, entry := range list {
		server, err := serverOf(entry)
		if err != nil {
			return event, err
		}

		event.Servers = append(event.Servers, server)
	}

	return event, nil
}

func serverOf(entry any) (termapp.Server, error) {
	object, isObject := entry.(*js.Object)
	if !isObject {
		return termapp.Server{}, shapeError("a server is not an object")
	}

	port, err := countField(object, "port")
	if err != nil {
		return termapp.Server{}, err
	}

	if port < 1 || port > maxPort {
		return termapp.Server{}, shapeError("%d is not a port", port)
	}

	pid, err := countField(object, "pid")
	if err != nil {
		return termapp.Server{}, err
	}

	return termapp.Server{Port: port, PID: float64(pid)}, nil
}

func statusEvent(object *js.Object, event termapp.Event) (termapp.Event, error) {
	block, err := blockField(object)
	if err != nil {
		return event, err
	}

	record, isObject := member(object, "record").(*js.Object)
	if !isObject {
		return event, shapeError("record is missing or not an object")
	}

	status, err := readStatus(record)
	if err != nil {
		return event, err
	}

	folder, err := folderField(object)
	if err != nil {
		return event, err
	}

	event.Block, event.Status, event.Folder = block, status, folder

	return event, nil
}

// The program's own folder is where it works; the shell's last report is the fallback.
func folderField(object *js.Object) (string, error) {
	cwd, err := optionalString(object, "cwd")
	if err != nil {
		return "", err
	}

	pwd, err := optionalString(object, "pwd")
	if err != nil {
		return "", err
	}

	if filepath.IsAbs(cwd) {
		return cwd, nil
	}

	return folderOf(pwd), nil
}

// Rex says a shell's folder as a file URL; anything else names no folder here.
func folderOf(pwd string) string {
	parsed, err := url.Parse(pwd)
	if err != nil || parsed.Scheme != "file" {
		return ""
	}

	return parsed.Path
}

func terminalsField(object *js.Object) ([]termapp.Event, error) {
	if _, present := object.Get("terminals"); !present {
		return nil, nil
	}

	list, err := listField(object, "terminals")
	if err != nil {
		return nil, err
	}

	if len(list) > maxTerminals {
		return nil, fmt.Errorf("%w: %d terminals, at most %d", ErrTooMany, len(list), maxTerminals)
	}

	terminals := make([]termapp.Event, 0, len(list))

	// One terminal Conn cannot read is left out rather than losing ready, which the stream needs.
	for _, entry := range list {
		terminal, isObject := entry.(*js.Object)
		if !isObject {
			continue
		}

		event, err := statusEvent(terminal, termapp.Event{Kind: termapp.EventStatus})
		if err != nil {
			continue
		}

		terminals = append(terminals, event)
	}

	return terminals, nil
}

func blockField(object *js.Object) (string, error) {
	block, err := stringField(object, "block")
	if err != nil {
		return "", err
	}

	return block, checkID(block, termapp.RexBlockPrefix)
}
