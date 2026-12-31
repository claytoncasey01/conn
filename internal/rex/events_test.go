package rex_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	probeBlock = "block:01a2517a-62fc-7c8e-96b8-918d34bf0741"
	probePID   = 71800
	noServer   = 4
	maxEvents  = 64
)

func fixtureLines(t *testing.T) [][]byte {
	t.Helper()

	data, err := os.ReadFile("testdata/events.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	return bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
}

func TestParseEvent(t *testing.T) {
	t.Parallel()

	status := func(state, kind string, updated float64) *termapp.Status {
		return &termapp.Status{
			State: state, Kind: kind, Message: "", App: "claude-code", OwnerPID: probePID,
			OwnerName: "2.1.337", UpdatedAt: updated,
		}
	}

	tests := []struct {
		name string
		line int
		want termapp.Event
	}{
		{"ready", 0, termapp.Event{Kind: termapp.EventReady, Block: "", Status: nil}},
		{"idle", 1, termapp.Event{
			Kind: termapp.EventStatus, Block: probeBlock,
			Status: status("idle", "", 1796663305727),
		}},
		{"working", 2, termapp.Event{
			Kind: termapp.EventStatus, Block: probeBlock,
			Status: status("working", "", 1796663307729),
		}},
		{"beat", 3, termapp.Event{Kind: termapp.EventBeat, Block: "", Status: nil}},
		{"a question", 4, termapp.Event{
			Kind: termapp.EventStatus, Block: probeBlock,
			Status: status("blocked", "question", 1796663309571),
		}},
		{"done", 5, termapp.Event{
			Kind: termapp.EventStatus, Block: probeBlock,
			Status: status("done", "", 1796663314557),
		}},
		{"cleared", 6, termapp.Event{Kind: termapp.EventCleared, Block: probeBlock, Status: nil}},
		{"claude started or quit", 7, termapp.Event{
			Kind: termapp.EventProgram, Block: probeBlock, Status: nil,
		}},
		{"a server started", 8, termapp.Event{
			Kind: termapp.EventServers, Block: probeBlock, Status: nil,
			Servers: []termapp.Server{{Port: 5173, PID: 31}},
		}},
	}

	lines := fixtureLines(t)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseEvent(lines[tt.line])
			if err != nil {
				t.Fatal(err)
			}

			if got.Kind != tt.want.Kind {
				t.Errorf("kind = %q, want %q", got.Kind, tt.want.Kind)
			}

			if got.Block != tt.want.Block {
				t.Errorf("block = %q, want %q", got.Block, tt.want.Block)
			}

			checkStatus(t, got.Status, tt.want.Status)
		})
	}
}

// The message is Claude Code's own words, so it is not compared.
func checkStatus(t *testing.T, got, want *termapp.Status) {
	t.Helper()

	if want == nil || got == nil {
		if got != want {
			t.Errorf("status = %v, want %v", got, want)
		}

		return
	}

	if got.State != want.State {
		t.Errorf("state = %q, want %q", got.State, want.State)
	}

	if got.Kind != want.Kind {
		t.Errorf("kind = %q, want %q", got.Kind, want.Kind)
	}

	if got.App != want.App {
		t.Errorf("app = %q, want %q", got.App, want.App)
	}

	if got.OwnerPID != want.OwnerPID {
		t.Errorf("owner pid = %v, want %v", got.OwnerPID, want.OwnerPID)
	}

	if got.OwnerName != want.OwnerName {
		t.Errorf("owner name = %q, want %q", got.OwnerName, want.OwnerName)
	}

	if got.UpdatedAt != want.UpdatedAt {
		t.Errorf("updated at = %v, want %v", got.UpdatedAt, want.UpdatedAt)
	}
}

func TestParseEventRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		line string
	}{
		{"not JSON", "not json"},
		{"a status without a record", `{"type":"status","block":"block:x"}`},
		{"a status without a block", `{"type":"status","record":{"state":"idle",` +
			`"updated_at":"2026-12-07T12:08:25Z"}}`},
		{"a cleared without a block", `{"type":"cleared"}`},
		{"an unknown type", `{"type":"later"}`},
		{"terminals that are not a list", `{"type":"ready","terminals":{}}`},
		{"a folder that is not text", `{"type":"status","block":"` + probeBlock + `","pwd":7,` +
			`"record":{"state":"idle","updated_at":"2026-12-07T12:08:25Z"}}`},
		{"a working folder that is not text", `{"type":"status","block":"` + probeBlock +
			`","cwd":7,"record":{"state":"idle","updated_at":"2026-12-07T12:08:25Z"}}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := rex.ParseEvent([]byte(tt.line))
			if !errors.Is(err, rex.ErrShape) {
				t.Errorf("error = %v, want %v", err, rex.ErrShape)
			}
		})
	}
}

type connections struct {
	mutex   sync.Mutex
	scripts [][]string
	args    [][]string
}

func newConnections(scripts ...[]string) *connections {
	return &connections{mutex: sync.Mutex{}, scripts: scripts, args: nil}
}

// Past its scripts, a connection lasts until it is stopped.
func (c *connections) stream(ctx context.Context, args []string, onLine func([]byte)) run.Result {
	c.mutex.Lock()
	c.args = append(c.args, args)

	if len(c.scripts) == 0 {
		c.mutex.Unlock()
		<-ctx.Done()

		return run.Result{Code: -1}
	}

	script := c.scripts[0]
	c.scripts = c.scripts[1:]
	c.mutex.Unlock()

	for _, line := range script {
		onLine([]byte(line))
	}

	return run.Result{Code: noServer}
}

type pauses struct {
	waits []time.Duration
	limit int
}

func (p *pauses) pause(ctx context.Context, wait time.Duration) bool {
	p.waits = append(p.waits, wait)

	return len(p.waits) < p.limit && ctx.Err() == nil
}

func follow(t *testing.T, conns *connections, limit int) ([]time.Duration, []termapp.Event) {
	t.Helper()

	waited := &pauses{waits: nil, limit: limit}
	out := make(chan termapp.Event, maxEvents)

	rex.FollowWith(conns.stream, waited.pause)(t.Context(), out)
	close(out)

	events := []termapp.Event{}
	for event := range out {
		events = append(events, event)
	}

	return waited.waits, events
}

func TestFollowRetriesWithBackoff(t *testing.T) {
	t.Parallel()

	failing := make([][]string, 9)
	for index := range failing {
		failing[index] = []string{}
	}

	waits, _ := follow(t, newConnections(failing...), len(failing))

	second, minute := time.Second, time.Minute
	want := []time.Duration{
		second, 2 * second, 4 * second, 8 * second, 16 * second, 32 * second, minute, minute,
		minute,
	}

	if !slices.Equal(waits, want) {
		t.Errorf("waits = %v, want %v", waits, want)
	}
}

// Ready needs no server; a beat is the server answering, so only then has a connection lasted.
func TestFollowResetsItsWaitOnlyAfterABeat(t *testing.T) {
	t.Parallel()

	ready, beat := `{"type":"ready"}`, `{"type":"beat"}`
	second := time.Second

	tests := []struct {
		name   string
		middle []string
		want   []time.Duration
	}{
		{
			"a connection that beat",
			[]string{ready, beat},
			[]time.Duration{second, second, 2 * second},
		},
		{
			"one that only got ready",
			[]string{ready},
			[]time.Duration{second, 2 * second, 4 * second},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			waits, _ := follow(t, newConnections([]string{}, tt.middle, []string{}), 3)
			if !slices.Equal(waits, tt.want) {
				t.Errorf("waits = %v, want %v", waits, tt.want)
			}
		})
	}
}

// The loop being behind never holds up Rex: the change is dropped and the connection ends.
func TestFollowEndsAConnectionTheLoopHasNoRoomFor(t *testing.T) {
	t.Parallel()

	lines := fixtureLines(t)
	cut := make(chan bool, 1)
	stream := func(ctx context.Context, _ []string, onLine func([]byte)) run.Result {
		for _, line := range lines[:3] {
			onLine(line)
		}

		cut <- ctx.Err() != nil

		return run.Result{Code: noServer}
	}

	out := make(chan termapp.Event, 1)
	waited := &pauses{waits: nil, limit: 1}

	go rex.FollowWith(stream, waited.pause)(t.Context(), out)

	if !receive(t, cut) {
		t.Error("the connection went on after an event was dropped")
	}

	got := []termapp.EventKind{receive(t, out).Kind, receive(t, out).Kind}

	want := []termapp.EventKind{termapp.EventReady, termapp.EventEnded}
	if !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func receive[T any](t *testing.T, from <-chan T) T {
	t.Helper()

	select {
	case value := <-from:
		return value
	case <-time.After(testtime.Scaled(5 * time.Second)):
		t.Fatal("nothing arrived")

		var none T

		return none
	}
}

func TestFollowSendsEachEventThenEnded(t *testing.T) {
	t.Parallel()

	lines := fixtureLines(t)
	script := []string{string(lines[0]), string(lines[1]), "broken", string(lines[3])}

	_, events := follow(t, newConnections(script), 1)

	kinds := make([]termapp.EventKind, 0, len(events))
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}

	want := []termapp.EventKind{
		termapp.EventReady, termapp.EventStatus, termapp.EventBeat, termapp.EventEnded,
	}
	if !slices.Equal(kinds, want) {
		t.Errorf("events = %v, want %v", kinds, want)
	}
}

func TestFollowRunsTheScriptWithoutStartingRex(t *testing.T) {
	t.Parallel()

	conns := newConnections([]string{})
	follow(t, conns, 1)

	want := []string{"--autostart=false", "do", "-e", rex.EventScript(), "--all"}
	if !slices.Equal(conns.args[0], want) {
		t.Errorf("args = %q, want %q", conns.args[0], want)
	}
}

func TestFollowStopsWithItsContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	unread := make(chan termapp.Event)
	finished := make(chan struct{})
	waited := &pauses{waits: nil, limit: maxEvents}

	go func() {
		defer close(finished)

		rex.FollowWith(newConnections().stream, waited.pause)(ctx, unread)
	}()

	cancel()

	select {
	case <-finished:
	case <-time.After(testtime.Scaled(5 * time.Second)):
		t.Fatal("Follow kept running after its context ended")
	}
}
