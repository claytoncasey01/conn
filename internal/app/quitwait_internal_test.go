package app

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/claytoncasey01/conn/internal/server"
)

func TestTheQuitStopsTheSessionsOnlyOnceTheResumeHasEnded(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		resumed, hold := make(chan struct{}), make(chan struct{})
		stopped := false

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go func() {
			<-ctx.Done()
			<-hold
			close(resumed)
		}()

		none := func() {}
		life := hostedLife{
			recorder: openedRecorder(t), checks: nil, resumed: nil, bump: none, ticked: nil,
			tickTimeout: 0, settle: newResumeSettle(),
		}
		steps := quitStepsOf(life, resumed, none, cancel, func() { stopped = true }, none)
		quitted := make(chan struct{})

		go func() {
			defer close(quitted)

			quit(steps)
		}()

		released := false
		defer func() {
			if !released {
				close(hold)
			}
		}()

		synctest.Wait()

		if stopped {
			t.Fatal("the sessions stopped while the resume still ran")
		}

		released = true

		close(hold)
		<-quitted

		if !stopped {
			t.Error("the sessions never stopped")
		}
	})
}

func TestQuitTimeoutCoversEveryStep(t *testing.T) {
	t.Parallel()

	steps := []time.Duration{
		ShutdownTimeout, server.TerminalsCloseTimeout, quitResumeTimeout, quitStopTimeout,
	}

	var total time.Duration
	for _, step := range steps {
		total += step
	}

	if QuitTimeout < total {
		t.Errorf("QuitTimeout is %v, less than its steps' %v", QuitTimeout, total)
	}
}
