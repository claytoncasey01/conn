package reviews_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	cDMScanMs  = 600_000
	cDayMs     = 86_400_000
	cWindowMs  = 2 * cDayMs
	cOverlapMs = 15 * minuteMs
	cClone     = "/nowhere/clones/widgets"
	cConnector = "claude.ai Slack"
	cTS        = "1799999000.000100"
	cGitLimit  = 30 * time.Second
	cWaitStep  = time.Millisecond
	cSonnet    = "sonnet"
	cGadgets   = "acme/gadgets"
	cJaneTools = "jane/tools"
	cSignedOut = "Slack is signed out"
	cRateUntil = worldT0 + 2*hourMs
)

var (
	errCBoom        = errors.New("boom")
	errCPlain       = errors.New("plain")
	errCTimedOut    = errors.New("timed out")
	errCChannelBoom = errors.New("channel boom")
	errCHost        = errors.New("gh: could not resolve host")
)

func cIs[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()

	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func cSame[T comparable](t *testing.T, what string, got, want []T) {
	t.Helper()

	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func cPost(number int64) reviews.Post {
	return reviews.Post{
		Repo: worldRepo, Number: number, Key: keyOf(number), Channel: "#code-review", TS: cTS,
		Permalink: "https://acme.slack.com/archives/C1/p" + strconv.FormatInt(number, 10),
	}
}

func cDMLink(firstTS string) string {
	return "https://acme.slack.com/archives/D000/p" + strings.Replace(firstTS, ".", "", 1)
}

func cDM(number int64, firstTS, lastTS string, repo ...string) reviews.DMFind {
	name := worldRepo
	if len(repo) > 0 {
		name = repo[0]
	}

	return reviews.DMFind{
		Repo: name, Number: number, Key: keyOf(number, name), FirstTS: firstTS,
		Permalink: cDMLink(firstTS), LastTS: lastTS,
	}
}

func cDMOnly(finds ...reviews.DMFind) func() ([]reviews.DMFind, error) {
	return func() ([]reviews.DMFind, error) { return append([]reviews.DMFind{}, finds...), nil }
}

func cDMFails(err error) func() ([]reviews.DMFind, error) {
	return func() ([]reviews.DMFind, error) { return nil, err }
}

func cSlackOut(message string) error {
	return &reviews.ScanError{Message: message, NeedsAuth: []string{cConnector}}
}

func cScanErr(message string) error {
	return &reviews.ScanError{Message: message, NeedsAuth: []string{}}
}

func cEmptyScan() reviews.ScanResult {
	return reviews.ScanResult{Posts: []reviews.Post{}, Asks: []reviews.Ask{}, NeedsAuth: []string{}}
}

func cPosts(posts ...reviews.Post) func() (reviews.ScanResult, error) {
	return func() (reviews.ScanResult, error) {
		result := cEmptyScan()
		result.Posts = append(result.Posts, posts...)

		return result, nil
	}
}

func cScanFails(err error) func() (reviews.ScanResult, error) {
	return func() (reviews.ScanResult, error) { return reviews.ScanResult{}, err }
}

func cRefresh(t *testing.T, tab *reviews.Reviews) int {
	t.Helper()

	seq, err := tab.Refresh()
	if err != nil {
		t.Fatal(err)
	}

	return seq
}

func cPressIs(t *testing.T, tab *reviews.Reviews, done int, why string) {
	t.Helper()

	shown := view(t, tab).Refresh
	cIs(t, why+": refresh seq", shown.Seq, 1)
	cIs(t, why+": refresh done", shown.Done, done)
}

func cDMs(fakes *world) []dmCall { return fakes.snapshotCalls().dm }

func cScans(fakes *world) int { return len(fakes.snapshotCalls().scan) }

func cBumps(fakes *world) int { return fakes.snapshotCalls().bump }

func cText(value *string) string {
	if value == nil {
		return "<null>"
	}

	return *value
}

func cNum(value *float64) string {
	if value == nil {
		return "<null>"
	}

	return js.Number(*value)
}

func cEdit(t *testing.T, path string, change func(file *reviews.File)) {
	t.Helper()

	file := reviews.LoadFile(path)
	change(file)

	err := reviews.SaveFile(path, file, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func cEntry(path, key string) *reviews.Entry {
	entry, _ := reviews.LoadFile(path).PRs.Get(key)

	return entry
}

func cHas(path, key string) bool { return reviews.LoadFile(path).PRs.Has(key) }

func cWaitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(gateWait))
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}

		time.Sleep(cWaitStep)
	}
}

func cGated(t *testing.T) *gate {
	t.Helper()

	held := newGate()
	t.Cleanup(held.open)

	return held
}

func cStart(t *testing.T, tab *reviews.Reviews, repo, number string) reviews.Reply {
	t.Helper()

	reply, err := tab.Start(t.Context(), repo, number, cSonnet, nil)
	if err != nil {
		t.Fatal(err)
	}

	return reply
}

func cPlace(t *testing.T, tab *reviews.Reviews, number, repo any) reviews.Reply {
	t.Helper()

	reply, err := tab.PlaceLegacy(number, repo)
	if err != nil {
		t.Fatal(err)
	}

	return reply
}

func cReason(reply reviews.Reply) string {
	if reply.Body == nil {
		return ""
	}

	why, _ := reply.Body.Get("error")
	text, _ := why.(string)

	return text
}

func cRowKeys(t *testing.T, tab *reviews.Reviews) []string {
	t.Helper()

	shown := view(t, tab)
	keys := make([]string, 0, len(shown.Rows))

	for _, row := range shown.Rows {
		keys = append(keys, row.Key)
	}

	return keys
}

func cRow(t *testing.T, tab *reviews.Reviews, key string) *reviews.Row {
	t.Helper()

	for _, row := range view(t, tab).Rows {
		if row.Key == key {
			return row
		}
	}

	return nil
}

func cFetched(fakes *world) []string {
	keys := []string{}

	for _, call := range fakes.snapshotCalls().fetch {
		keys = append(keys, call...)
	}

	return keys
}

func cJSON(value any) string { return string(js.Marshal(value)) }

func cDecode(t *testing.T, data []byte, out any) {
	t.Helper()

	err := json.Unmarshal(data, out)
	if err != nil {
		t.Fatal(err)
	}
}

func cWt(fakes *world, number int64, repo ...string) string {
	name := worldRepo
	if len(repo) > 0 {
		name = repo[0]
	}

	return worktreeOf(fakes.dir, name, number)
}

func cOldWt(fakes *world, number int64) string {
	return filepath.Join(fakes.dir, "reviews", "pr-"+strconv.FormatInt(number, 10), "widgets")
}

func cSeededLaunch(t *testing.T, fakes *world, worktree, repo string, number int64) {
	t.Helper()

	at := float64(worldT0 - hourMs)

	cEdit(t, fakes.file, func(file *reviews.File) {
		file.PRs.Set(keyOf(number, repo), cRecord(at, number, worktree, worldT0-hourMs/2))
	})
}

func cRecord(seenAt float64, number int64, worktree string, closedAt float64) *reviews.Entry {
	session := "s"

	return &reviews.Entry{
		Slack: nil, SlackAskAt: nil, DM: nil, DMLastAt: nil, FirstSeenAt: seenAt, Requested: true,
		Ended: nil, SeenAt: seenAt, PlacedAt: nil,
		Launches: []*reviews.Launch{{
			At: seenAt, Model: cSonnet, Name: "pr-" + strconv.FormatInt(number, 10), HeadSha: "aaa",
			Worktree: worktree, SessionID: &session, ClosedAt: &closedAt, Clone: "",
		}},
		Scan:       reviews.Scan{Tries: 0, LastAt: 0},
		ThreadScan: reviews.ThreadScan{Tries: 0, LastAt: 0, HeadSha: ""},
	}
}

func cOldRecord(
	t *testing.T, fakes *world, number int64, days float64, change func(*reviews.Entry),
) {
	t.Helper()

	at := worldT0 - days*cDayMs

	cEdit(t, fakes.file, func(file *reviews.File) {
		entry := cRecord(at, number, cOldWt(fakes, number), at)
		if change != nil {
			change(entry)
		}

		file.PRs.Set(keyOf(number), entry)
	})
}

func cSession(fakes *world, number int64) sessions.LiveSession {
	return sessions.LiveSession{
		Name: "pr-" + strconv.FormatInt(number, 10) + "-acme--widgets", Cwd: cWt(fakes, number),
		Status: "idle", SessionID: "s-1", PID: 501,
	}
}

func cAt(tab *reviews.Reviews, fakes *world, minutes float64) {
	fakes.with(func(state *world) { state.now = worldT0 + minutes*minuteMs })
	tab.Tick()
	tab.Settle()
}

func cReady(t *testing.T, opts setupOpts) (*reviews.Reviews, *world) {
	t.Helper()

	tab, fakes := setup(t, opts)
	tickAndSettle(tab)

	return tab, fakes
}

func cClosedLaunch(t *testing.T) (*reviews.Reviews, *world) {
	t.Helper()

	tab, fakes := cReady(t, setupOpts{})

	if reply := cStart(t, tab, worldRepo, "7"); reply.Code != 200 {
		t.Fatalf("start %d %s", reply.Code, cReason(reply))
	}

	fakes.with(func(state *world) { state.sessions = []sessions.LiveSession{cSession(state, 7)} })
	cAt(tab, fakes, 1)
	fakes.with(func(state *world) { state.sessions = nil })
	cAt(tab, fakes, 2)

	entry := cEntry(fakes.file, keyOf(7))
	if entry == nil {
		t.Fatal("no record of PR 7")
	}

	if entry.Launches[0].ClosedAt == nil {
		t.Fatal("the launch is not closed")
	}

	return tab, fakes
}

func cLeaves(t *testing.T, tab *reviews.Reviews, fakes *world, minutes float64) {
	t.Helper()

	fakes.with(func(state *world) { state.open = []*reviews.PR{} })
	cRefresh(t, tab)
	cAt(tab, fakes, minutes)
	tab.Settle()
}

func cGitCalls(fakes *world) []gitCall {
	fakes.mu.Lock()
	defer fakes.mu.Unlock()

	return append([]gitCall{}, fakes.git...)
}

func cRecords(fakes *world) []string {
	fakes.mu.Lock()
	defer fakes.mu.Unlock()

	return append([]string{}, fakes.records...)
}

func cLastRecord(fakes *world, pick func(line string) bool) string {
	last := ""

	for _, line := range cRecords(fakes) {
		if pick(line) {
			last = line
		}
	}

	return last
}

func cSlackLine(line string) bool { return strings.HasPrefix(line, "slack") }

func cRequested(change func(pr *reviews.PR)) *reviews.PR {
	return prOf(func(pr *reviews.PR) {
		pr.Requested = []string{worldMe}

		if change != nil {
			change(pr)
		}
	})
}

func cPR(number int64, repo string) *reviews.PR {
	return prOf(func(pr *reviews.PR) { pr.Number, pr.Repo = number, repo })
}

type cGh struct {
	worldGh

	search func(queries []reviews.Query) ([]reviews.SearchResult, *ghbudget.RateInfo, error)
	fetch  func(prs []reviews.KeyParts) (*js.Map[*reviews.PR], error)
}

func (g cGh) Search(ctx context.Context, queries []reviews.Query) (
	[]reviews.SearchResult, *ghbudget.RateInfo, error,
) {
	if g.search == nil {
		return g.worldGh.Search(ctx, queries)
	}

	return g.search(queries)
}

func (g cGh) Fetch(ctx context.Context, prs []reviews.KeyParts,
	onRate func(*ghbudget.RateInfo),
) (*js.Map[*reviews.PR], error) {
	if g.fetch == nil {
		return g.worldGh.Fetch(ctx, prs, onRate)
	}

	return g.fetch(prs)
}

func cSwapGh(tab *reviews.Reviews, gh reviews.GitHub) {
	tab.SetDeps(func(deps *reviews.Deps) { deps.Gh = gh })
}

func cWriteV1(t *testing.T, path, body string) {
	t.Helper()

	err := os.WriteFile(path, []byte(body), 0o600)
	if err != nil {
		t.Fatal(err)
	}
}

func cSetupSettings() *settings.Settings { return cSettings(settingsOpts{setup: true}) }

func cSettings(opts settingsOpts) *settings.Settings {
	current := settingsOf(opts)

	return &current
}

func cChanged(tab *reviews.Reviews, fakes *world, opts settingsOpts) {
	fakes.setSettings(settingsOf(opts))
	tab.SettingsChanged()
}

func cRateLimited(resetAt float64) error { return &ghbudget.RateLimitError{ResetAt: &resetAt} }

func cReply(reply reviews.Reply) string {
	return strconv.Itoa(reply.Code) + " " + js.Stringify(reply.Body)
}

func cKeysSorted(keys []string) []string {
	sorted := append([]string{}, keys...)
	slices.Sort(sorted)

	return sorted
}
