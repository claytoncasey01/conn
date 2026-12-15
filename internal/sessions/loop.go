package sessions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	tickEvery = 600 * time.Millisecond
	pushGapMs = 250
	// Agent status moves with the clock, and the push is the stream's keepalive.
	pushEveryMs = 5000
)

// ErrStopped is the answer to a request made after the loop has stopped.
var ErrStopped = errors.New("the session list has stopped")

// Loop owns the session list: one goroutine tails transcripts and serves the pages.
type Loop struct {
	store    *store
	bumps    atomic.Int64
	requests chan func(*store)
	hub      *Hub
	done     chan struct{}
	live     atomic.Pointer[[]LiveSession]
	ticked   chan struct{}
}

// NewLoop is a loop over the machine deps describe; it does nothing until Run.
func NewLoop(deps Deps) *Loop {
	loop := &Loop{
		store: nil, requests: make(chan func(*store)), hub: newHub(),
		done: make(chan struct{}), live: atomic.Pointer[[]LiveSession]{},
		ticked: make(chan struct{}),
	}
	loop.store = newStore(deps, loop.bumps.Load, loop.done)

	return loop
}

// Hub is where the pages listening for live updates are.
func (l *Loop) Hub() *Hub { return l.hub }

// Bump moves the snapshot's version: something it shows changed outside the session list.
func (l *Loop) Bump() { l.bumps.Add(1) }

// Run ticks until ctx ends, then closes every live-update stream.
func (l *Loop) Run(ctx context.Context) {
	defer close(l.done)
	defer l.hub.Close()

	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	pusher := pusher{lastSent: -1, lastSentAt: 0}

	l.store.tick(ctx)
	l.publish()
	close(l.ticked)

	for {
		select {
		case <-ctx.Done():
			return
		case request := <-l.requests:
			request(l.store)
		case result := <-l.store.prDone:
			l.store.settlePR(result)
		case read := <-l.store.askDone:
			l.store.screenRead(read)
		case read := <-l.store.statuses.done:
			l.store.settleStatus(read, l.hub.Count() > 0)
		case event := <-l.store.stream.events:
			l.store.heardEvent(ctx, event)
			l.publish()

			pusher.push(ctx, l.store, l.hub)
		case <-ticker.C:
			l.store.tick(ctx)
			l.publish()
			l.store.follow(ctx, l.hub.Count() > 0)
			l.readTerminals(ctx)

			pusher.push(ctx, l.store, l.hub)
		}
	}
}

type pusher struct {
	lastSent   int64
	lastSentAt float64
}

func (p *pusher) push(ctx context.Context, state *store, hub *Hub) {
	if hub.Count() == 0 {
		return
	}

	now := state.now()
	version := state.currentVersion()
	due := now-p.lastSentAt >= pushEveryMs

	if version != p.lastSent {
		if now-p.lastSentAt >= pushGapMs {
			due = true
		}
	}

	if !due {
		return
	}

	p.lastSent = version
	p.lastSentAt = now

	hub.send(frame(state.snapshotBytes(ctx)))
}

func frame(snapshot []byte) []byte {
	return append(append([]byte("data: "), snapshot...), '\n', '\n')
}

// Snapshot is the snapshot as JSON: the cached one while unchanged and under 5 s old.
func (l *Loop) Snapshot(ctx context.Context) ([]byte, error) {
	var out []byte

	err := l.do(ctx, func(state *store) { out = state.snapshotBytes(ctx) })

	return out, err
}

// AgentDetail is one agent page of a live session, and false when there is none.
func (l *Loop) AgentDetail(ctx context.Context, pid, agentID string) ([]byte, bool, error) {
	var (
		out   []byte
		found bool
	)

	err := l.do(ctx, func(state *store) {
		session, live := state.liveSession(pid)
		if live {
			out, found = state.agentPage(session, agentID)
		}
	})

	return out, found, err
}

// Conversation is the lead's messages numbered past after, and false when there is no session.
func (l *Loop) Conversation(ctx context.Context, pid string, after int) ([]byte, bool, error) {
	var (
		out   []byte
		found bool
	)

	err := l.do(ctx, func(state *store) {
		session, live := state.liveSession(pid)
		if live {
			out, found = marshal(session.parts().Lead.Conversation.After(after)), true
		}
	})

	return out, found, err
}

// LiveSessions are the live sessions as plain fields; none once the loop has stopped.
func (l *Loop) LiveSessions(ctx context.Context) []LiveSession {
	var out []LiveSession

	err := l.do(ctx, func(state *store) { out = state.liveSessions() })
	if err != nil {
		return nil
	}

	return out
}

// Live is the last tick's live sessions, the one read safe from a hook or under its lock.
func (l *Loop) Live() []LiveSession {
	live := l.live.Load()
	if live == nil {
		return nil
	}

	return slices.Clone(*live)
}

// Ticked is closed once Live holds what the first tick read; before it Live is none.
func (l *Loop) Ticked() <-chan struct{} { return l.ticked }

// Without a page, the registry decides each status, so nothing Rex said goes stale.
func (l *Loop) readTerminals(ctx context.Context) {
	if l.hub.Count() == 0 {
		l.store.dropReports()

		return
	}

	now := l.store.now()
	l.store.readStatuses(ctx, now)
	l.store.readAsks(ctx, now)
}

func (l *Loop) publish() {
	live := l.store.liveSessions()
	l.live.Store(&live)
}

func (l *Loop) do(ctx context.Context, request func(*store)) error {
	finished := make(chan struct{})
	wrapped := func(state *store) {
		defer close(finished)

		request(state)
	}

	select {
	case l.requests <- wrapped:
	case <-l.done:
		return ErrStopped
	case <-ctx.Done():
		return fmt.Errorf("waiting for the session list: %w", ctx.Err())
	}

	<-finished

	return nil
}

// Hub is the pages listening for live updates.
type Hub struct {
	mutex   sync.Mutex
	clients map[*Client]bool
	closed  chan struct{}
	once    sync.Once
}

// Client is one page listening: the frames it has not written yet.
type Client struct {
	frames chan []byte
}

func newHub() *Hub {
	return &Hub{mutex: sync.Mutex{}, clients: map[*Client]bool{}, closed: make(chan struct{})}
}

// Frames are the frames to write, newest kept when the page falls behind.
func (c *Client) Frames() <-chan []byte { return c.frames }

// Join adds a page.
func (h *Hub) Join() *Client {
	client := &Client{frames: make(chan []byte, 1)}

	h.mutex.Lock()
	h.clients[client] = true
	h.mutex.Unlock()

	return client
}

// Leave removes a page.
func (h *Hub) Leave(client *Client) {
	h.mutex.Lock()
	delete(h.clients, client)
	h.mutex.Unlock()
}

// Count is how many pages listen.
func (h *Hub) Count() int {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	return len(h.clients)
}

// Closed is closed when the server stops: every stream ends.
func (h *Hub) Closed() <-chan struct{} { return h.closed }

// Close ends every stream.
func (h *Hub) Close() { h.once.Do(func() { close(h.closed) }) }

func (h *Hub) send(data []byte) {
	h.mutex.Lock()
	defer h.mutex.Unlock()

	for client := range h.clients {
		select {
		case client.frames <- data:
			continue
		default:
		}

		select {
		case <-client.frames:
		default:
		}

		select {
		case client.frames <- data:
		default:
		}
	}
}
