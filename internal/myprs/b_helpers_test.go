package myprs_test

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	bMin      = 60_000
	bSecond   = 1000
	bDay      = 86_400_000
	bRepo     = "org/repo"
	bSonnet   = "sonnet"
	bWT       = "/data/myprs/org-repo-7/clone"
	bAWT      = "/data/myprs/org-repo-7/self-repo-7"
	bWaitMax  = 10 * time.Second
	bWaitStep = time.Millisecond
)

func bEqual(t *testing.T, label string, got, want any) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %#v, want %#v", label, got, want)
	}
}

func bContains(t *testing.T, label, text, part string) {
	t.Helper()

	if !strings.Contains(text, part) {
		t.Errorf("%s: %q does not contain %q", label, text, part)
	}
}

func bOpt(value *string) any {
	if value == nil {
		return nil
	}

	return *value
}

func bLive(name, cwd, status string) sessions.LiveSession {
	return sessions.LiveSession{Name: name, Cwd: cwd, Status: status, SessionID: "s1", PID: 1}
}

func bSessions(world *World, live ...sessions.LiveSession) {
	world.Change(func(w *World) { w.Sessions = live })
}

func bPolled(t *testing.T, clones map[string]string, prs ...*myprs.PR) (
	*World, *myprs.MyPrs, string,
) {
	t.Helper()

	world := newWorld(t, prs...)
	if clones != nil {
		world.Clones = clones
	}

	tab, file := world.New()
	tick(tab)

	return world, tab, file
}

func bStart(t *testing.T, tab *myprs.MyPrs, repo string, number float64, model string,
) reviews.Reply {
	t.Helper()

	return tab.Start(t.Context(), repo, number, model, nil)
}

func bBody(reply reviews.Reply) string { return js.Stringify(reply.Body) }

func bError(reply reviews.Reply) string {
	why, _ := reply.Body.Get("error")
	text, _ := why.(string)

	return text
}

func bLaunches(file, repo string, number float64) []*myprs.Launch {
	entry, found := myprs.LoadFile(file).PRs.Get(myprs.EntryKey(repo, number))
	if !found {
		return nil
	}

	return entry.Launches
}

func bRow(t *testing.T, tab *myprs.MyPrs) *myprs.Row {
	t.Helper()

	rows := tab.Snapshot().Rows
	if len(rows) == 0 {
		t.Fatal("no row")
	}

	return rows[0]
}

func bRowOf(t *testing.T, tab *myprs.MyPrs, repo string) *myprs.Row {
	t.Helper()

	for _, row := range tab.Snapshot().Rows {
		if row.Repo == repo {
			return row
		}
	}

	t.Fatalf("no row of %s", repo)

	return nil
}

func bCounts(world *World) [2]int {
	counts := [2]int{}

	world.Change(func(w *World) { counts = [2]int{len(w.Launched), len(w.Matched)} })

	return counts
}

func bLaunched(world *World) []myprs.LaunchOpts {
	out := []myprs.LaunchOpts{}

	world.Change(func(w *World) { out = append(out, w.Launched...) })

	return out
}

func bAnswer(world *World, result myprs.LaunchResult) {
	world.Change(func(w *World) {
		w.LaunchResult = func(myprs.LaunchOpts) myprs.LaunchResult { return result }
	})
}

type bLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *bLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.lines = append(l.lines, strings.TrimSuffix(string(data), "\n"))

	return len(data), nil
}

func (l *bLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]string{}, l.lines...)
}

func bWait(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(bWaitMax))

	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}

		time.Sleep(bWaitStep)
	}
}

func bReceive(t *testing.T, what string, signal <-chan struct{}) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(testtime.Scaled(bWaitMax)):
		t.Fatalf("waited too long for %s", what)
	}
}

func bNew(deps myprs.Deps) *myprs.MyPrs { return myprs.New(context.Background(), deps) }

func bFile(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "myprs.json")
}

func bSeed(t *testing.T, file, key string, seenAt float64, launches ...*myprs.Launch) {
	t.Helper()

	seeded := myprs.LoadFile(file)
	entry := myprs.TrackOf(seeded, key, seenAt)
	entry.Launches = append(entry.Launches, launches...)

	err := myprs.SaveFile(file, seeded, nil)
	if err != nil {
		t.Fatal(err)
	}
}
