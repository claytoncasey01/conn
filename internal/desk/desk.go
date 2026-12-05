// Package desk is the rules for opening a window on a Conn server.
package desk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/claytoncasey01/conn/internal/app"
	"github.com/claytoncasey01/conn/internal/instance"
	"github.com/claytoncasey01/conn/internal/secret"
)

const (
	probeEvery = 2 * time.Second

	// ProbeTimeout bounds one probe of the server.
	ProbeTimeout = 2 * time.Second

	maxProbeFailures = 3

	// A Conn writes its address a moment after it takes the lock.
	maxAddressWait = app.HolderWait

	// A count, not a rate: a Conn that hangs makes each restart slow.
	maxRestartsInARow = 5
)

const addressPolls = int((maxAddressWait + probeEvery - 1) / probeEvery)

var errGaveUp = errors.New("conn keeps stopping")

type action int

// The three things a window does, by who holds the data folder.
const (
	ownAction action = iota
	attachAction
	waitForAddressAction
)

func decide(running bool, holderURL string) action {
	if !running {
		return ownAction
	}

	if holderURL == "" {
		return waitForAddressAction
	}

	return attachAction
}

// Deps is everything Run touches outside itself.
type Deps struct {
	Start  func(ctx context.Context) (*app.Server, error)
	Holder func() (instance.Holder, bool, error)
	Probe  func(ctx context.Context, url string, key secret.Secret) error
	Open   func(page string)
	Fail   func(message string)
	After  func(d time.Duration) <-chan time.Time
}

type result int

const (
	finished result = iota
	restarted
)

type session struct {
	deps           Deps
	lastURL        string
	restartsInARow int
	serverErr      error
}

// Run opens the window and keeps it on a live server until ctx ends.
func Run(ctx context.Context, deps Deps) error {
	requireDeps(deps)

	running := &session{deps: deps, lastURL: "", restartsInARow: 0, serverErr: nil}

	for {
		outcome, err := running.pass(ctx)
		if err != nil {
			return err
		}

		if outcome == finished {
			return nil
		}

		running.restartsInARow++
		if running.restartsInARow > maxRestartsInARow {
			return running.giveUp()
		}
	}
}

func ended(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

func requireDeps(deps Deps) {
	missing := []struct {
		name string
		nil  bool
	}{
		{"Start", deps.Start == nil},
		{"Holder", deps.Holder == nil},
		{"Probe", deps.Probe == nil},
		{"Open", deps.Open == nil},
		{"Fail", deps.Fail == nil},
		{"After", deps.After == nil},
	}

	for _, dep := range missing {
		if dep.nil {
			panic("desk.Run: Deps." + dep.name + " is not set")
		}
	}
}

func (s *session) pass(ctx context.Context) (result, error) {
	if ended(ctx) {
		return finished, nil
	}

	s.serverErr = nil

	holder, running, err := s.deps.Holder()
	if err != nil {
		return finished, s.failWith("Conn could not check its data folder", err)
	}

	switch decide(running, holder.URL) {
	case ownAction:
		return s.own(ctx)
	case attachAction:
		return s.attach(ctx, holder.URL, holder.Secret)
	case waitForAddressAction:
		return s.waitForAddress(ctx)
	}

	panic("desk.pass: decide gave an action this switch does not know")
}

func (s *session) own(ctx context.Context) (result, error) {
	serverCtx, stop := context.WithCancel(ctx)
	defer stop()

	server, err := s.deps.Start(serverCtx)
	if err != nil {
		return s.startFailed(err)
	}

	s.lastURL = server.URL
	s.deps.Open(PageURL(server.URL, server.Secret))

	select {
	case <-ctx.Done():
		stop()
		// The server shuts down within the time app gives it, so this wait has an end.
		<-server.Done()

		return finished, nil
	case <-server.Done():
		if ended(ctx) {
			return finished, nil
		}

		s.serverErr = server.Err()

		return restarted, nil
	}
}

func (s *session) startFailed(err error) (result, error) {
	if errors.Is(err, instance.ErrHeld) {
		return restarted, nil
	}

	return finished, s.failWith("Conn could not start", err)
}

func (s *session) attach(ctx context.Context, url string, key secret.Secret) (result, error) {
	s.lastURL = url
	s.deps.Open(PageURL(url, key))

	failures := 0

	for failures < maxProbeFailures {
		select {
		case <-ctx.Done():
			return finished, nil
		case <-s.deps.After(probeEvery):
		}

		if ended(ctx) {
			return finished, nil
		}

		if s.probe(ctx, url, key) == nil {
			failures = 0
			s.restartsInARow = 0

			continue
		}

		failures++
	}

	if ended(ctx) {
		return finished, nil
	}

	return restarted, nil
}

func (s *session) probe(ctx context.Context, url string, key secret.Secret) error {
	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()

	return s.deps.Probe(probeCtx, url, key)
}

// PageURL is the page of the server at url with key in its fragment, which a server never sees.
func PageURL(url string, key secret.Secret) string {
	if key.IsZero() {
		return url
	}

	return url + "/#k=" + key.String()
}

func (s *session) waitForAddress(ctx context.Context) (result, error) {
	for range addressPolls {
		select {
		case <-ctx.Done():
			return finished, nil
		case <-s.deps.After(probeEvery):
		}

		holder, running, err := s.deps.Holder()
		if err != nil {
			return finished, s.failWith("Conn could not check its data folder", err)
		}

		if decide(running, holder.URL) != waitForAddressAction {
			return restarted, nil
		}
	}

	return restarted, nil
}

func (s *session) failWith(what string, err error) error {
	s.deps.Fail(what + ": " + err.Error())

	return fmt.Errorf("%s: %w", what, err)
}

func (s *session) giveUp() error {
	last := s.lastURL
	if last == "" {
		last = "no address yet"
	}

	sentence, clause := "", ""

	if s.serverErr != nil {
		ended := shortReason(s.serverErr.Error())
		sentence = " The Conn it started last ended with: " + ended + "."
		clause = ", the last Conn ended with: " + ended
	}

	s.deps.Fail(fmt.Sprintf(
		"Conn could not be kept open: this window started over %d times in a row without an "+
			"answer from Conn, so it gave up. It was last on %s.%s",
		s.restartsInARow, last, sentence))

	return fmt.Errorf("%w: %d restarts in a row with no answer, last on %s%s",
		errGaveUp, s.restartsInARow, last, clause)
}
