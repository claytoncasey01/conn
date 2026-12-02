package settingsapi_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/claytoncasey01/conn/internal/answers"
	"github.com/claytoncasey01/conn/internal/js"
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
		return make([]rex.Session, rex.MaxSessions+50), nil
	}

	_, body := rexSessionsReply(t, world)
	if got := strings.Count(body, `"id"`); got != rex.MaxSessions {
		t.Errorf("sessions = %d, want %d", got, rex.MaxSessions)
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

// TestRexSessionsRunOnceAtATime: requests that arrive while Rex is asked share that answer, and
// the next request after it asks again.
func TestRexSessionsRunOnceAtATime(t *testing.T) {
	t.Parallel()

	var (
		guard sync.Mutex
		asked int
	)

	release := make(chan struct{})
	world := newWorld(withAllow("acme/*"))
	world.rex = func(context.Context) ([]rex.Session, error) {
		guard.Lock()
		asked++
		guard.Unlock()

		<-release

		return []rex.Session{{ID: idOne, Label: "conn"}}, nil
	}

	api := world.api()
	route := settingsapi.Route{Kind: settingsapi.KindRexSessions}
	bodies := make(chan string, 2)

	for range 2 {
		go func() {
			_, body := handle(t, api, route, "")
			bodies <- body
		}()
	}

	waitFor(t, func() bool { return api.RexSessionsWaiting() == 2 })
	close(release)

	first, second := <-bodies, <-bodies
	if first != second {
		t.Errorf("answers differ:\n%s\n%s", first, second)
	}

	handle(t, api, route, "")

	guard.Lock()
	defer guard.Unlock()

	if asked != 2 {
		t.Errorf("Rex asked %d times, want one shared run and one for the later request", asked)
	}
}

// TestRecordedRexSessionsAnswers: what the route answers for each list Rex gives, or its error
// (testdata/answers/settings.json, rexSessions), which the page's tests read as the server's
// own bodies.
func TestRecordedRexSessionsAnswers(t *testing.T) {
	t.Parallel()

	for _, recorded := range answers.Load(t, "settings.json", "rexSessions") {
		listed := recordedSessions(t, recorded)
		failure := answers.String(t, recorded, 1)

		world := newWorld(withAllow("acme/*"))
		world.rex = func(context.Context) ([]rex.Session, error) {
			if failure != "" {
				return nil, ghSaidError(failure)
			}

			return listed, nil
		}

		_, body := rexSessionsReply(t, world)

		parsed, err := js.Parse([]byte(body))
		if err != nil {
			t.Fatalf("body %s: %v", body, err)
		}

		answers.Check(t, recorded, parsed)
	}
}

// recordedSessions is a case's first argument: the sessions Rex lists, as id and label.
func recordedSessions(t *testing.T, recorded answers.Case) []rex.Session {
	t.Helper()

	rows, isList := recorded.Args[0].([]any)
	if !isList {
		t.Fatalf("%s: the sessions are not a list", js.Stringify(recorded.Args))
	}

	listed := make([]rex.Session, 0, len(rows))

	for _, row := range rows {
		object, isObject := row.(*js.Object)
		if !isObject {
			t.Fatalf("%s: a session is not an object", js.Stringify(recorded.Args))
		}

		identifier, idIsText := member(object, "id").(string)
		label, labelIsText := member(object, "label").(string)

		if !idIsText || !labelIsText {
			t.Fatalf("%s: a session's id or label is not text", js.Stringify(recorded.Args))
		}

		listed = append(listed, rex.Session{ID: identifier, Label: label})
	}

	return listed
}

// member is the value at key, nil when the key is absent.
func member(object *js.Object, key string) any {
	value, _ := object.Get(key)

	return value
}
