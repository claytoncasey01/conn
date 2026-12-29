package sessions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

// Well under the 3 s between two ordinary reads of the process table.
const hurriedGap = 1500 * time.Millisecond

func (w *world) procReads() []time.Time {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	return slices.Clone(w.procsAt)
}

func hurried(reads []time.Time) int {
	count := 0

	for index := 1; index < len(reads); index++ {
		if reads[index].Sub(reads[index-1]) < hurriedGap {
			count++
		}
	}

	return count
}

func programWorld(t *testing.T) (*world, *follower, *sessions.Loop) {
	t.Helper()

	fake := newWorld(t)
	stream := newFollower()
	fake.follow = stream.follow

	loop := start(t, fake)
	listening(t, loop)
	waitUntil(t, "the stream started", stream.live)
	stream.send(t, eventOf(termapp.EventReady))

	return fake, stream, loop
}

func TestClaudeStartingInRexIsLookedForAtOnce(t *testing.T) {
	t.Parallel()

	fake, stream, _ := programWorld(t)

	time.Sleep(testtime.Scaled(4 * time.Second))

	if got := hurried(fake.procReads()); got != 0 {
		t.Fatalf("%d hurried reads before any event, want none", got)
	}

	stream.send(t, termapp.Event{Kind: termapp.EventProgram, Block: toolBlockOf(1)})
	waitUntil(t, "hurried reads", func() bool { return hurried(fake.procReads()) >= 2 })
	time.Sleep(testtime.Scaled(4 * time.Second))

	settled := hurried(fake.procReads())

	time.Sleep(testtime.Scaled(4 * time.Second))

	if got := hurried(fake.procReads()); got != settled {
		t.Errorf("%d hurried reads, then %d: the hurry never ended", settled, got)
	}
}
