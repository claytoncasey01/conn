package settingsapi_test

import (
	"context"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/settingsapi"
)

const (
	idOne = "session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
	idTwo = "session:11111111-2222-4333-8444-555555555555"
)

func rexSessionsReply(t *testing.T, world *world) (int, string) {
	t.Helper()

	return handle(t, world.api(), settingsapi.Route{Kind: settingsapi.KindRexSessions}, "")
}

func TestRexSessionsAnswerTheList(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) {
		return []rex.Session{{ID: idOne, Label: "conn"}, {ID: idTwo, Label: "personal"}}, nil
	}

	code, body := rexSessionsReply(t, world)
	if code != 200 {
		t.Errorf("code = %d, want 200", code)
	}

	want := `{"sessions":[{"id":"` + idOne + `","label":"conn"},` +
		`{"id":"` + idTwo + `","label":"personal"}]}`
	if body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

func TestRexSessionsAnswerAnEmptyListAsAnArray(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) { return nil, nil }

	code, body := rexSessionsReply(t, world)
	if code != 200 || body != `{"sessions":[]}` {
		t.Errorf("reply = %d %s, want 200 and an empty list", code, body)
	}
}

func TestRexSessionsThatFailAnswer200WithTheError(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) { return nil, errRexNotUp }

	code, body := rexSessionsReply(t, world)
	if code != 200 {
		t.Errorf("code = %d, want 200", code)
	}

	if body != `{"sessions":[],"error":"rex: Rex is not running"}` {
		t.Errorf("body = %s", body)
	}
}

func TestRexSessionsCutALongError(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) {
		return nil, ghSaidError(strings.Repeat("x", 5000))
	}

	_, body := rexSessionsReply(t, world)

	const framing = len(`{"sessions":[],"error":""}`)
	if len(body) > framing+settingsapi.MaxRexErrorUnits*3 {
		t.Errorf("body is %d bytes, want the error cut to %d units",
			len(body), settingsapi.MaxRexErrorUnits)
	}

	if !strings.Contains(body, "…") {
		t.Errorf("a cut error says so: %s", body)
	}
}

func TestRexSessionsAreCapped(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) {
		return make([]rex.Session, settingsapi.MaxRexSessions+50), nil
	}

	_, body := rexSessionsReply(t, world)
	if got := strings.Count(body, `"id"`); got != settingsapi.MaxRexSessions {
		t.Errorf("sessions = %d, want %d", got, settingsapi.MaxRexSessions)
	}
}

func TestRexSessionsWithNoSourceAreNotFound(t *testing.T) {
	t.Parallel()

	code, _ := rexSessionsReply(t, newWorld(withAllow("acme/*")))
	if code != 404 {
		t.Errorf("code = %d, want 404", code)
	}
}

func TestRexIsNotAskedForTheSettingsDocument(t *testing.T) {
	t.Parallel()

	world := newWorld(withAllow("acme/*"))
	asked := 0
	world.rex = func(context.Context) ([]rex.Session, error) {
		asked++

		return nil, nil
	}

	get(t, world.api())

	if asked != 0 {
		t.Errorf("rex was asked %d times for the settings document, want 0", asked)
	}
}
