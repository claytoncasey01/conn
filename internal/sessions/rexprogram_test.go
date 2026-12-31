package sessions_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	// Well under the 3 s between two ordinary reads of the process table.
	hurriedGap = 1500 * time.Millisecond
	settling   = 8 * time.Second
)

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

// The fake clock makes the seconds between reads pass at once.
func TestClaudeStartingInRexIsLookedForAtOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		fake := newWorld(t)
		stream := newFollower()
		fake.follow = stream.follow

		listening(t, start(t, fake))
		waitUntil(t, "the stream started", stream.live)
		stream.send(t, eventOf(termapp.EventReady))
		time.Sleep(settling)

		if got := hurried(fake.procReads()); got != 0 {
			t.Fatalf("%d hurried reads before any event, want none", got)
		}

		stream.send(t, termapp.Event{Kind: termapp.EventProgram, Block: toolBlockOf(1)})
		time.Sleep(settling)

		settled := hurried(fake.procReads())
		if settled < 2 {
			t.Errorf("%d hurried reads after Claude Code started, want several", settled)
		}

		time.Sleep(settling)

		if got := hurried(fake.procReads()); got != settled {
			t.Errorf("%d hurried reads, then %d: the hurry never ended", settled, got)
		}
	})
}
