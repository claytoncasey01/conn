package rex

import (
	"context"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// MaxSessions is maxSessions for the tests.
const MaxSessions = maxSessions

// MaxClients is maxClients for the tests.
const MaxClients = maxClients

// MaxReadCalls is maxReadCalls for the tests.
const MaxReadCalls = maxReadCalls

// ReadBytes is readBytes for the tests.
const ReadBytes = readBytes

// OpsWithFront is OpsWith with bring in place of bringing the Rex app to the front, so the tests
// do not activate an app.
func OpsWithFront(rex Runner, bring func(ctx context.Context) run.Result) termapp.Ops {
	return opsWith(rex, bring)
}
