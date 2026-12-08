package rex

import (
	"context"
	"fmt"
	"os/exec"
	"time"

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
)

// eventScriptFormat prints Conn's own line for each root status change and clear, from every
// session. The beat is a server call, as a timer keeps ticking without the server, and a failed
// call returns nil rather than raising.
const eventScriptFormat = `local function hasRoot(ids)
  local found = false
  for _, id in ipairs(ids or {}) do found = found or id == "" end
  return found
end

rex.on("terminal.program_status_changed", function(ctx, ev)
  if (ev.payload.id or "") ~= "" then return end
  print(rex.json.encode({type = "status", block = ev.block_id, record = ev.payload.record}))
end)

rex.on("terminal.program_status_removed", function(ctx, ev)
  if not hasRoot(ev.payload.ids) then return end
  print(rex.json.encode({type = "cleared", block = ev.block_id}))
end)

rex.after(0, function()
  print('{"type":"ready"}')
end)

rex.every(%d, function()
  local called, version = pcall(rex.call, "server.version")
  if not called or version == nil then return end
  print('{"type":"beat"}')
end)
`

func eventScript() string {
	return fmt.Sprintf(eventScriptFormat, int(termapp.BeatEvery/time.Second))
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
	case termapp.EventReady, termapp.EventBeat:
		return event, nil
	case termapp.EventStatus:
		return statusEvent(object, event)
	case termapp.EventCleared:
		event.Block, err = blockField(object)

		return event, err
	case termapp.EventEnded:
		return event, shapeError("the script never prints %q", kind)
	default:
		return event, shapeError("%q is not an event Conn reads", kind)
	}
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

	event.Block, event.Status = block, status

	return event, nil
}

func blockField(object *js.Object) (string, error) {
	block, err := stringField(object, "block")
	if err != nil {
		return "", err
	}

	return block, checkID(block, termapp.RexBlockPrefix)
}
