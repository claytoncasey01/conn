package sessions_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	beatEvery   = 2 * time.Second
	quietPeriod = 1500 * time.Millisecond
)

// follower stands in for Rex's event stream: a test sends what the stream would.
type follower struct {
	mutex   sync.Mutex
	starts  int
	out     chan<- termapp.Event
	stopped <-chan struct{}
}

func newFollower() *follower {
	return &follower{mutex: sync.Mutex{}, starts: 0, out: nil, stopped: nil}
}

func (f *follower) follow(ctx context.Context, out chan<- termapp.Event) {
	f.mutex.Lock()
	f.starts++
	f.out, f.stopped = out, ctx.Done()
	f.mutex.Unlock()

	<-ctx.Done()
}

func (f *follower) started() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	return f.starts
}

func (f *follower) live() bool {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	if f.stopped == nil {
		return false
	}

	select {
	case <-f.stopped:
		return false
	default:
		return true
	}
}

func (f *follower) send(t *testing.T, event termapp.Event) {
	t.Helper()

	f.mutex.Lock()
	out, stopped := f.out, f.stopped
	f.mutex.Unlock()

	if out == nil {
		t.Fatal("no stream to send on")
	}

	select {
	case out <- event:
	case <-stopped:
		t.Fatal("the stream was stopped")
	case <-time.After(testtime.Scaled(5 * time.Second)):
		t.Fatal("the loop never took the event")
	}
}

func eventOf(kind termapp.EventKind) termapp.Event {
	return termapp.Event{Kind: kind, Block: "", Status: nil}
}

// beating sends a beat every beatEvery until the returned stop is called.
func (f *follower) beating(t *testing.T) func() {
	t.Helper()

	stop := make(chan struct{})
	finished := make(chan struct{})

	go func() {
		defer close(finished)

		ticker := time.NewTicker(beatEvery)
		defer ticker.Stop()

		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				f.mutex.Lock()
				out, stopped := f.out, f.stopped
				f.mutex.Unlock()

				select {
				case out <- eventOf(termapp.EventBeat):
				case <-stopped:
				case <-stop:
					return
				}
			}
		}
	}()

	var once sync.Once

	stopping := func() {
		once.Do(func() {
			close(stop)
			<-finished
		})
	}
	t.Cleanup(stopping)

	return stopping
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(25 * time.Second))
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func (r *rexTerm) statusCalls() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return r.calls
}

func streamWorld(t *testing.T, place func(w *world), term *rexTerm) (*follower, *sessions.Loop) {
	t.Helper()

	fake := newWorld(t)
	place(fake)
	fake.rex = term.ops()

	stream := newFollower()
	fake.follow = stream.follow

	return stream, start(t, fake)
}

// Another tool shows only through the stream, so a page follows it with no Claude session in Rex.
func TestTheFollowerRunsWhileAPageListens(t *testing.T) {
	t.Parallel()

	inRex := func(w *world) { w.rexAt(30, "s1", "") }

	tests := []struct {
		name        string
		place       func(w *world)
		listen      bool
		wantStarted bool
	}{
		{"no page", inRex, false, false},
		{"a page and a Rex session", inRex, true, true},
		{"a page and only a cmux session", func(w *world) {
			w.cmuxSession(31, "ws", "busy", "", "", 1)
		}, true, true},
		{"a page and no session", func(*world) {}, true, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream, loop := streamWorld(t, tt.place, newRexTerm(nil, idleBox))
			if tt.listen {
				listening(t, loop)
			}

			if tt.wantStarted {
				waitUntil(t, "the stream started", func() bool { return stream.started() == 1 })
			}

			time.Sleep(testtime.Scaled(quietPeriod))

			got := stream.started() == 1 && stream.live()
			if got != tt.wantStarted {
				t.Errorf("running = %v, want %v (started %d times)", got, tt.wantStarted,
					stream.started())
			}
		})
	}
}

func TestTheFollowerStopsWhenThePageLeaves(t *testing.T) {
	t.Parallel()

	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") },
		newRexTerm(nil, idleBox))
	client := loop.Hub().Join()

	waitUntil(t, "the stream started", stream.live)
	loop.Hub().Leave(client)
	waitUntil(t, "the stream stopped", func() bool { return !stream.live() })
}

// healthy brings the stream up and waits until a poll read after ready has been heard.
func healthy(t *testing.T, stream *follower, loop *sessions.Loop, term *rexTerm) func() {
	t.Helper()

	listening(t, loop)
	waitUntil(t, "the stream started", stream.live)
	stream.send(t, eventOf(termapp.EventReady))
	stopBeating := stream.beating(t)

	atReady := term.statusCalls()

	waitUntil(t, "a read after ready", func() bool { return term.statusCalls() > atReady })
	time.Sleep(testtime.Scaled(statusEvery))

	return stopBeating
}

const statusEvery = 2500 * time.Millisecond

func TestAHealthyStreamStopsThePoll(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(30, "working", "", "Running the Go tests"), idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	healthy(t, stream, loop, term)

	before := term.statusCalls()

	time.Sleep(testtime.Scaled(6 * time.Second))

	if got := term.statusCalls() - before; got != 0 {
		t.Errorf("status read %d more times while the stream was healthy, want none", got)
	}
}

func TestASilentStreamFallsBackToPolling(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(30, "working", "", "Running the Go tests"), idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	stopBeating := healthy(t, stream, loop, term)

	before := term.statusCalls()

	stopBeating()

	waitUntil(t, "a second stream", func() bool { return stream.started() == 2 })
	waitUntil(t, "the poll again", func() bool { return term.statusCalls() > before })
}

func TestAnEndedStreamKeepsReportsUntilThePollRefreshes(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(30, "blocked", "permission", ""), idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	healthy(t, stream, loop, term)

	// Older than any report outlives without a stream: only the stream keeps it.
	time.Sleep(sessions.MaxReportAge + time.Second)

	if card := cardOf(t, loop, 30); card.String() != "waiting/permission prompt" {
		t.Fatalf("a report the healthy stream keeps expired: %s", card)
	}

	term.set(nil, errNoStatus)
	stream.send(t, eventOf(termapp.EventEnded))

	held := time.Now().Add(sessions.MaxReportAge - 2*time.Second)
	for time.Now().Before(held) {
		if card := cardOf(t, loop, 30); card.String() != "waiting/permission prompt" {
			t.Fatalf("the report went at once: %s", card)
		}

		time.Sleep(100 * time.Millisecond)
	}

	waitForCard(t, loop, 30, showing("busy/nil"))
}

// A report only the poll kept is not the stream's to extend when the stream ends.
func TestAnEndedStreamExtendsOnlyTheReportsItKept(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(30, "blocked", "permission", ""), idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	listening(t, loop)
	waitUntil(t, "the stream started", stream.live)
	waitForCard(t, loop, 30, showing("waiting/permission prompt"))

	read := time.Now()

	term.set(nil, errNoStatus)
	stream.send(t, eventOf(termapp.EventReady))
	time.Sleep(time.Until(read.Add(sessions.MaxReportAge - 2*time.Second)))
	stream.send(t, eventOf(termapp.EventEnded))
	time.Sleep(time.Until(read.Add(sessions.MaxReportAge + 2*time.Second)))

	if card := cardOf(t, loop, 30); card.String() != "busy/nil" {
		t.Errorf("card = %s, want the registry's busy/nil once the polled report aged out", card)
	}
}

// Events can wait in the channel while a read settles; the newer updated_at wins.
func TestAnEventOlderThanTheLastReadIsIgnored(t *testing.T) {
	t.Parallel()

	newer := rexStatus(30, "working", "", "Running the Go tests")
	newer.UpdatedAt = rexReported + 1

	term := newRexTerm(newer, idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	healthy(t, stream, loop, term)

	stream.send(t, statusEvent(30, rexStatus(30, "blocked", "question", "")))
	time.Sleep(testtime.Scaled(quietPeriod))

	if card := cardOf(t, loop, 30); card.String() != "busy/nil" {
		t.Errorf("card = %s, want busy/nil: the older event won", card)
	}
}

// A /clear keeps the pid but starts another session, which the stream has not heard yet.
func TestAClearedSessionIsPolledAgain(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	fake.rexAt(30, "s1", "")

	term := newRexTerm(rexStatus(30, "working", "", "Running the Go tests"), idleBox)
	fake.rex = term.ops()

	stream := newFollower()
	fake.follow = stream.follow

	loop := start(t, fake)
	healthy(t, stream, loop, term)

	before := term.statusCalls()

	fake.register("30.json", map[string]any{
		"pid": 30, "sessionId": "s2", "cwd": fake.folder("rex-30", ""), "name": "n30",
		"status": "busy", "statusUpdatedAt": 1, "startedAt": rexStartedAt, "version": rexVersion,
	})

	waitUntil(t, "a poll of the new session", func() bool { return term.statusCalls() > before })
}

// Each failed reconnect sends another end; only the first one starts the grace.
func TestARepeatedEndDoesNotStretchTheGrace(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(30, "blocked", "permission", ""), idleBox)
	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	healthy(t, stream, loop, term)
	time.Sleep(sessions.MaxReportAge + time.Second)

	term.set(nil, errNoStatus)

	ended := time.Now()

	for range 3 {
		stream.send(t, eventOf(termapp.EventEnded))
		time.Sleep(2 * time.Second)
	}

	time.Sleep(time.Until(ended.Add(sessions.MaxReportAge + 2500*time.Millisecond)))

	if card := cardOf(t, loop, 30); card.String() != "busy/nil" {
		t.Errorf("card = %s past the grace of the first end, want the registry's busy/nil", card)
	}
}

func statusEvent(pid int, status *termapp.Status) termapp.Event {
	return termapp.Event{Kind: termapp.EventStatus, Block: rexBlockOf(pid), Status: status}
}

func clearedEvent(pid int) termapp.Event {
	return termapp.Event{Kind: termapp.EventCleared, Block: rexBlockOf(pid), Status: nil}
}

// readyStream is a page and a Rex session at pid 30 whose stream has said ready.
func readyStream(t *testing.T, term *rexTerm) (*follower, *sessions.Loop) {
	t.Helper()

	stream, loop := streamWorld(t, func(w *world) { w.rexAt(30, "s1", "") }, term)
	listening(t, loop)
	waitUntil(t, "the stream started", stream.live)
	stream.send(t, eventOf(termapp.EventReady))

	return stream, loop
}

func (r *rexTerm) reading() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return r.inFlight
}

func TestRexEventsDecideTheStatus(t *testing.T) {
	t.Parallel()

	changed := func(change func(status *termapp.Status)) *termapp.Status {
		status := rexStatus(30, "idle", "", "")
		change(status)

		return status
	}

	tests := []struct {
		name         string
		event        termapp.Event
		want         string
		wantActivity string
	}{
		{
			"working", statusEvent(30, rexStatus(30, "working", "", "Running the Go tests")),
			"busy/nil", "Running the Go tests",
		},
		{
			"a question", statusEvent(30, rexStatus(30, "blocked", "question", "")),
			"waiting/input needed", "",
		},
		{
			"a permission prompt", statusEvent(30, rexStatus(30, "blocked", "permission", "")),
			"waiting/permission prompt", "",
		},
		{"idle", statusEvent(30, rexStatus(30, "idle", "", "")), "idle/nil", ""},
		{
			"another program", statusEvent(30, changed(func(status *termapp.Status) {
				status.OwnerPID = 9999
			})), "busy/nil", "",
		},
		{"another block", statusEvent(31, rexStatus(30, "idle", "", "")), "busy/nil", ""},
		{
			"before the session started", statusEvent(30, changed(func(status *termapp.Status) {
				status.UpdatedAt = rexStartedAt - 1
			})), "busy/nil", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream, loop := readyStream(t, newRexTerm(nil, idleBox))
			stream.send(t, tt.event)
			time.Sleep(testtime.Scaled(quietPeriod))

			card := waitForCard(t, loop, 30, showing(tt.want))
			if card.Activity != tt.wantActivity {
				t.Errorf("activity = %q, want %q", card.Activity, tt.wantActivity)
			}
		})
	}
}

func TestAClearHandsTheStatusBackToTheRegistry(t *testing.T) {
	t.Parallel()

	stream, loop := readyStream(t, newRexTerm(nil, idleBox))
	stream.send(t, statusEvent(30, rexStatus(30, "blocked", "permission", "")))
	waitForCard(t, loop, 30, showing("waiting/permission prompt"))

	stream.send(t, clearedEvent(30))
	waitForCard(t, loop, 30, showing("busy/nil"))
}

// The newer updated_at wins; a clear has none, so a read begun before it is older news.
func TestAReadAndAnEventThatDisagree(t *testing.T) {
	t.Parallel()

	question := statusEvent(30, rexStatus(30, "blocked", "question", ""))

	tests := []struct {
		name      string
		readLater float64
		event     termapp.Event
		want      string
		whyWrong  string
	}{
		{"a status", 0, question, "waiting/input needed", "the older read won"},
		{"a clear", 0, clearedEvent(30), "busy/nil", "the older read won"},
		{"a status, the read newer", 1, question, "idle/nil", "the older event won"},
		{"a clear, the read newer", 1, clearedEvent(30), "busy/nil", "a read undid the clear"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			read := rexStatus(30, "idle", "", "")
			read.UpdatedAt += tt.readLater

			term := newRexTerm(read, idleBox)
			term.gate = make(chan struct{})
			stream, loop := readyStream(t, term)

			waitUntil(t, "a read in flight", func() bool { return term.reading() > 0 })
			stream.send(t, tt.event)
			time.Sleep(testtime.Scaled(quietPeriod))
			close(term.gate)
			time.Sleep(testtime.Scaled(quietPeriod))

			if card := cardOf(t, loop, 30); card.String() != tt.want {
				t.Errorf("card = %s, want %s: %s", card, tt.want, tt.whyWrong)
			}
		})
	}
}

// A first prompt is read on the next tick anyway; a second one would wait out the 2 s gap.
func TestASecondPromptIsReadAtOnce(t *testing.T) {
	t.Parallel()

	term := newRexTerm(nil, permissionScreen("ls"))
	stream, loop := readyStream(t, term)

	stream.send(t, statusEvent(30, rexStatus(30, "blocked", "permission", "")))
	waitForCard(t, loop, 30, func(card rexCard) bool { return card.Ask != nil })

	before := term.screenReads()
	next := rexStatus(30, "blocked", "permission", "")
	next.UpdatedAt = rexReported + 1
	stream.send(t, statusEvent(30, next))

	deadline := time.Now().Add(time.Second)
	for term.screenReads() == before {
		if time.Now().After(deadline) {
			t.Fatal("the new prompt waited for the next screen read")
		}

		time.Sleep(10 * time.Millisecond)
	}
}
