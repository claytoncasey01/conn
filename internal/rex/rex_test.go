package rex_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	// connSessionID is the session block_inspect.json puts the block in, labelled conn in
	// session_list.json.
	connSessionID = "session:00000000-0000-4000-8000-000000000002"
	// newSessionID is the session new.json made.
	newSessionID = "session:00000000-0000-4000-8000-000000000003"

	noAutostart = "--autostart=false"
	formatArgs  = `{"format":"text","trim":true,"max_bytes":1}`
	goneText    = "opened in the Rex session conn: the Rex session you picked is gone"

	// cutChar is what Rex gives for each byte of a character a read starts inside.
	cutChar = string(utf8.RuneError)

	// oneAppReply is a client.list reply with one Rex app, on this machine.
	oneAppReply = `{"clients":[{"connection_state":"connected","info":{"kind":"app"},` +
		`"principal":{"transport":"unix"}}]}`
)

// errRexFailed is the error of a rex call that failed.
var errRexFailed = errors.New("rex failed")

// call is one call of the rex runner: its arguments and what it was given on stdin.
type call struct {
	args  []string
	stdin string
}

// script is a rex runner that answers each call with the next of its replies, in order, and
// keeps every call. A call past the last reply fails, so an extra call shows in the test.
type script struct {
	mu      sync.Mutex
	replies []run.Result
	calls   []call
}

func newScript(replies ...run.Result) *script {
	return &script{mu: sync.Mutex{}, replies: replies, calls: nil}
}

func (s *script) run(_ context.Context, args []string, stdin string) run.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls = append(s.calls, call{args: slices.Clone(args), stdin: stdin})
	if len(s.calls) > len(s.replies) {
		return failed("no reply scripted for " + strings.Join(args, " "))
	}

	return s.replies[len(s.calls)-1]
}

// argv is the arguments of every call, in order.
func (s *script) argv() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()

	all := make([][]string, 0, len(s.calls))
	for _, each := range s.calls {
		all = append(all, each.args)
	}

	return all
}

// front is a stand-in for bringing Rex to the front that counts its calls.
type front struct {
	mu     sync.Mutex
	count  int
	result run.Result
}

func (f *front) bring(context.Context) run.Result {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.count++

	return f.result
}

func (f *front) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.count
}

// unexpectedFront is a stand-in for bringing Rex to the front where nothing may be: a call fails
// the test.
func unexpectedFront(t *testing.T) func(context.Context) run.Result {
	t.Helper()

	return func(context.Context) run.Result {
		t.Error("Rex was brought to the front")

		return answered("")
	}
}

// answered is a rex call that printed stdout and succeeded.
func answered(stdout string) run.Result {
	return run.Result{
		Stdout: stdout, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

// failed is a rex call that printed stderr and exited 1.
func failed(stderr string) run.Result {
	return run.Result{
		Stdout: "", Stderr: stderr, Code: 1, Err: errRexFailed, Spawn: "", Killed: false,
		Signal: "", Overflowed: "", OutputLeftOpen: false,
	}
}

// padded is a line of the blob_read fixtures: its number and four words of padding.
func padded(number string) string {
	return "line " + number + strings.Repeat(" padding", 4)
}

// fixture is the text of the fixture of that name.
func fixture(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}

	return string(data)
}

// blob is a blob_read reply.
func blob(t *testing.T, data string, total int, eof bool) run.Result {
	t.Helper()

	reply, err := json.Marshal(struct {
		ID    int    `json:"id"`
		Data  string `json:"data"`
		Total int    `json:"total"`
		EOF   bool   `json:"eof"`
	}{ID: 1, Data: data, Total: total, EOF: eof})
	if err != nil {
		t.Fatalf("encoding a blob_read reply: %v", err)
	}

	return answered(string(reply))
}

// blobArgs is the argv of a blob_read of the text with id 1 from offset.
func blobArgs(offset string) []string {
	return []string{
		noAutostart, "block", "call", "-s", blockID, "blob_read", "-b", blockID,
		`{"id":1,"offset":` + offset + `,"max_bytes":16384}`,
	}
}

// formatCall is the argv of the format call.
func formatCall() []string {
	return []string{
		noAutostart, "block", "call", "-s", blockID, "format", "-b", blockID, formatArgs,
	}
}

// at is the terminal the tests act on: a Rex block.
func at() termapp.Terminal {
	return termapp.Terminal{App: termapp.Rex, Group: blockID, Pane: blockID}
}

// opCall is one call of an op on the terminal at.
type opCall func(ctx context.Context, ops termapp.Ops) run.Result

// opOn is one call of an op on the terminal given.
type opOn func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result

func pasting(text string) opCall {
	return func(ctx context.Context, ops termapp.Ops) run.Result {
		return ops.Paste(ctx, at(), text)
	}
}

func typing(text string) opCall {
	return func(ctx context.Context, ops termapp.Ops) run.Result {
		return ops.Type(ctx, at(), text)
	}
}

func reading(lines int) opCall {
	return func(ctx context.Context, ops termapp.Ops) run.Result {
		return ops.Read(ctx, at(), lines)
	}
}

func pressingEnter(ctx context.Context, ops termapp.Ops) run.Result {
	return ops.Enter(ctx, at())
}

func focusing(ctx context.Context, ops termapp.Ops) run.Result {
	return ops.Focus(ctx, at())
}

func closing(ctx context.Context, ops termapp.Ops) run.Result {
	return ops.Close(ctx, at())
}

// inspectArgs is the argv of the block inspect call.
func inspectArgs() []string {
	return []string{noAutostart, "block", "inspect", "-s", blockID, blockID, "--json"}
}

func TestOpsArgv(t *testing.T) {
	t.Parallel()

	inspect := fixture(t, "block_inspect.json")

	tests := []struct {
		name    string
		do      opCall
		replies []run.Result
		want    [][]string
	}{
		{
			"paste", pasting("hi"),
			[]run.Result{answered(inspect), answered("{}")},
			[][]string{inspectArgs(), {
				noAutostart, "api", "call", "block.event", `{"session_id":"` + connSessionID +
					`","block_id":"` + blockID +
					`","event":{"type":"paste","payload":{"text":"hi"}}}`,
			}},
		},
		{
			"type", typing("2"),
			[]run.Result{answered("")},
			[][]string{{noAutostart, "send", "-s", blockID, "-b", blockID}},
		},
		{
			"enter", pressingEnter,
			[]run.Result{answered("")},
			[][]string{{noAutostart, "send-key", "-s", blockID, "-b", blockID, "enter"}},
		},
		{
			"read", reading(2),
			[]run.Result{
				answered(`{"content":"o","id":1,"total":13}`), blob(t, "one\ntwo\nthree", 13, true),
			},
			[][]string{formatCall(), blobArgs("0")},
		},
		{
			"focus", focusing,
			[]run.Result{
				answered(fixture(t, "client_list.json")), answered(inspect),
				answered(`{"revision":1}`), answered(fixture(t, "session_list.json")),
			},
			[][]string{
				{noAutostart, "api", "call", "client.list"},
				inspectArgs(),
				{
					noAutostart, "api", "call", "session.focus_block",
					`{"session_id":"` + connSessionID + `","block_id":"` + blockID + `"}`,
				},
				{noAutostart, "api", "call", "session.list"},
			},
		},
		{
			"close", closing,
			[]run.Result{answered("")},
			[][]string{{noAutostart, "block", "close", "-s", blockID, blockID}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.replies...)
			bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}

			got := tt.do(t.Context(), rex.OpsWith(rexCalls.run, bringing.bring))
			if got.Err != nil {
				t.Fatalf("Err = %v", got.Err)
			}

			if !slices.EqualFunc(rexCalls.argv(), tt.want, slices.Equal) {
				t.Errorf("argv\n%q\nwant\n%q", rexCalls.argv(), tt.want)
			}
		})
	}
}

// TestOpsRefuseATerminalThatIsNotABlock: rex falls back to Conn's own block, or the focused one,
// when no block is named, so an op whose terminal names no Rex block calls nothing.
func TestOpsRefuseATerminalThatIsNotABlock(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		do   opOn
	}{
		{"paste", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Paste(ctx, terminal, "hi")
		}},
		{"type", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Type(ctx, terminal, "2")
		}},
		{"enter", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Enter(ctx, terminal)
		}},
		{"read", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Read(ctx, terminal, 5)
		}},
		{"focus", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Focus(ctx, terminal)
		}},
		{"close", func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
			return ops.Close(ctx, terminal)
		}},
	}

	for _, tt := range tests {
		for _, pane := range []string{"", "conn", sessionID, " " + blockID, "-b"} {
			t.Run(tt.name+" "+pane, func(t *testing.T) {
				t.Parallel()

				rexCalls := newScript(answered(""))
				bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}
				terminal := termapp.Terminal{App: termapp.Rex, Group: pane, Pane: pane}

				got := tt.do(t.Context(), rex.OpsWith(rexCalls.run, bringing.bring), terminal)
				if !errors.Is(got.Err, rex.ErrNotBlock) {
					t.Errorf("Err = %v, want %v", got.Err, rex.ErrNotBlock)
				}

				if len(rexCalls.calls) != 0 {
					t.Errorf("calls %q, want none", rexCalls.argv())
				}
			})
		}
	}
}

func TestTypeSendsTextOnStdin(t *testing.T) {
	t.Parallel()

	rexCalls := newScript(answered(""))

	got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Type(t.Context(), at(), "-1")
	if got.Err != nil {
		t.Fatalf("Err = %v", got.Err)
	}

	if len(rexCalls.calls) != 1 {
		t.Fatalf("calls %q", rexCalls.argv())
	}

	if rexCalls.calls[0].stdin != "-1" {
		t.Errorf("stdin = %q, want %q", rexCalls.calls[0].stdin, "-1")
	}

	if slices.Contains(rexCalls.calls[0].args, "-1") {
		t.Errorf("the text is an argument: %q", rexCalls.calls[0].args)
	}
}

func TestReadReachesTheEnd(t *testing.T) {
	t.Parallel()

	middle, _, err := rex.ParseBlob([]byte(fixture(t, "blob_read_mid.json")))
	if err != nil {
		t.Fatalf("reading the mid fixture: %v", err)
	}

	end, _, err := rex.ParseBlob([]byte(fixture(t, "blob_read_eof.json")))
	if err != nil {
		t.Fatalf("reading the eof fixture: %v", err)
	}

	whole := len(middle) + len(end)
	big := rex.MaxReadBytes + 10
	keep := strings.Repeat("z", rex.MaxReadBytes-7) + "\nkeep"

	tests := []struct {
		name    string
		format  string
		replies []run.Result
		lines   int
		want    string
		// wantOffsets are the offsets each blob_read is asked for.
		wantOffsets []string
	}{
		{
			"a mid then an eof reply",
			`{"content":"a","id":1,"total":` + strconv.Itoa(whole) + `}`,
			[]run.Result{
				answered(fixture(t, "blob_read_mid.json")),
				answered(fixture(t, "blob_read_eof.json")),
			},
			3,
			padded("2997") + "\n" + padded("2998") + "\n" + padded("2999"),
			[]string{"0", strconv.Itoa(len(middle))},
		},
		{"the whole text in the format reply", fixture(t, "format_whole.json"), nil, 5, "x", nil},
		{"an empty screen", fixture(t, "format_empty.json"), nil, 5, "", nil},
		{
			"a start inside the text drops the cut line",
			`{"content":"a","id":1,"total":` + strconv.Itoa(big) + `}`,
			[]run.Result{blob(t, strings.Repeat("z", rex.MaxReadBytes-5)+"\nkeep", big, true)},
			5, "keep",
			[]string{"10"},
		},
		{
			"a start inside a character steps to the next character",
			`{"content":"a","id":1,"total":` + strconv.Itoa(big) + `}`,
			[]run.Result{
				blob(t, cutChar+cutChar+"€\nrest", big, false),
				blob(t, cutChar+"€\nrest", big, false),
				blob(t, keep, big, true),
			},
			5, "keep",
			[]string{"10", "11", "12"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(append([]run.Result{answered(tt.format)}, tt.replies...)...)

			got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Read(t.Context(), at(), tt.lines)
			if got.Err != nil {
				t.Fatalf("Err = %v", got.Err)
			}

			if got.Stdout != tt.want {
				t.Errorf("Stdout = %q, want %q", got.Stdout, tt.want)
			}

			want := [][]string{formatCall()}
			for _, offset := range tt.wantOffsets {
				want = append(want, blobArgs(offset))
			}

			if !slices.EqualFunc(rexCalls.argv(), want, slices.Equal) {
				t.Errorf("argv\n%q\nwant\n%q", rexCalls.argv(), want)
			}
		})
	}
}

func TestReadFailsShortOfTheEnd(t *testing.T) {
	t.Parallel()

	replies := make([]run.Result, 0, 1+rex.MaxReadCalls)

	replies = append(replies, answered(fixture(t, "format.json")))
	for range rex.MaxReadCalls {
		replies = append(replies, answered(fixture(t, "blob_read_mid.json")))
	}

	rexCalls := newScript(replies...)

	got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Read(t.Context(), at(), 5)
	if !errors.Is(got.Err, rex.ErrShortRead) {
		t.Fatalf("Err = %v, want %v", got.Err, rex.ErrShortRead)
	}

	if got.Stdout != "" {
		t.Errorf("a failed read gave text: %q", got.Stdout)
	}

	if got.Stderr != rex.ErrShortRead.Error() {
		t.Errorf("Stderr = %q, want the error's text", got.Stderr)
	}

	if len(rexCalls.calls) != 1+rex.MaxReadCalls {
		t.Errorf("%d calls, want %d", len(rexCalls.calls), 1+rex.MaxReadCalls)
	}
}

// TestReadFails: a read that cannot be trusted gives no text.
func TestReadFails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		replies []run.Result
		wantErr error
	}{
		{
			"a reply with nothing and no eof",
			[]run.Result{answered(`{"content":"a","id":1,"total":5}`), blob(t, "", 5, false)},
			rex.ErrShortRead,
		},
		{
			"an eof short of the total",
			[]run.Result{answered(`{"content":"a","id":1,"total":5}`), blob(t, "abc", 5, true)},
			rex.ErrShape,
		},
		{
			"an eof past the total",
			[]run.Result{answered(`{"content":"a","id":1,"total":2}`), blob(t, "abc", 2, true)},
			rex.ErrShape,
		},
		{"a format reply not in Rex's shape", []run.Result{answered(`{"id":"1"}`)}, rex.ErrShape},
		{
			"a blob reply not in Rex's shape",
			[]run.Result{answered(`{"content":"a","id":1,"total":5}`), answered(`{"data":1}`)},
			rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ops := rex.OpsWith(newScript(tt.replies...).run, unexpectedFront(t))

			got := ops.Read(t.Context(), at(), 5)
			if !errors.Is(got.Err, tt.wantErr) {
				t.Fatalf("Err = %v, want %v", got.Err, tt.wantErr)
			}

			if got.Stdout != "" {
				t.Errorf("a failed read gave text: %q", got.Stdout)
			}
		})
	}
}

// TestReadPassesOnRexsFailure: when rex fails, its own result, with what it said, is the read's.
func TestReadPassesOnRexsFailure(t *testing.T) {
	t.Parallel()

	ops := rex.OpsWith(newScript(failed("Error: no block")).run, unexpectedFront(t))

	got := ops.Read(t.Context(), at(), 5)
	if got.Err == nil {
		t.Fatal("a failed format call read")
	}

	if got.Stderr != "Error: no block" {
		t.Errorf("Stderr = %q", got.Stderr)
	}
}

func TestPasteJSONIsEncoded(t *testing.T) {
	t.Parallel()

	text := "say \"hi\"\nthen \\ </b> & go"
	rexCalls := newScript(answered(fixture(t, "block_inspect.json")), answered("{}"))

	got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Paste(t.Context(), at(), text)
	if got.Err != nil {
		t.Fatalf("Err = %v", got.Err)
	}

	if len(rexCalls.calls) != 2 {
		t.Fatalf("calls %q", rexCalls.argv())
	}

	args := rexCalls.calls[1].args

	var event struct {
		SessionID string `json:"session_id"`
		BlockID   string `json:"block_id"`
		Event     struct {
			Type    string `json:"type"`
			Payload struct {
				Text string `json:"text"`
			} `json:"payload"`
		} `json:"event"`
	}

	err := json.Unmarshal([]byte(args[len(args)-1]), &event)
	if err != nil {
		t.Fatalf("the call's JSON %q: %v", args[len(args)-1], err)
	}

	if event.Event.Payload.Text != text {
		t.Errorf("text = %q, want %q", event.Event.Payload.Text, text)
	}

	if event.SessionID != connSessionID {
		t.Errorf("session_id = %q, want %q", event.SessionID, connSessionID)
	}
}

// TestPasteRefusesTextThatIsNotUTF8: JSON would change such text, so nothing is pasted.
func TestPasteRefusesTextThatIsNotUTF8(t *testing.T) {
	t.Parallel()

	rexCalls := newScript(answered(fixture(t, "block_inspect.json")), answered("{}"))

	got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Paste(t.Context(), at(), "a\xffb")
	if !errors.Is(got.Err, rex.ErrPasteNotText) {
		t.Fatalf("Err = %v, want %v", got.Err, rex.ErrPasteNotText)
	}

	if len(rexCalls.calls) != 0 {
		t.Errorf("calls %q, want none", rexCalls.argv())
	}
}

// placed is the setting that asks for place, with picked as the session picked.
func placed(place, picked string) rex.Setting {
	return rex.Setting{Placement: place, Picked: picked}
}

// runArgs is the argv of the run call in session.
func runArgs(session string) []string {
	return []string{
		noAutostart, "run", "-s", session, "--focus=false", "--cwd", "/work", "--label", "my-name",
		"--json", "--", "claude", "--name", "my name!",
	}
}

// newTab is the block of the empty tab new.json made with the session.
const newTab = "block:00000000-0000-4000-8000-000000000013"

// tabNote starts the note of a new conn session whose empty tab was not closed.
const tabNote = "the new Rex session conn keeps an empty tab, which Conn could not close: "

func TestOpenPlaces(t *testing.T) {
	t.Parallel()

	sessionList := []string{noAutostart, "api", "call", "session.list"}
	noConn := `{"sessions":[{"session_id":"` + sessionID + `","label":"work"}]}`
	listed := answered(fixture(t, "session_list.json"))
	ran := answered(fixture(t, "run.json"))
	made := answered(fixture(t, "new.json"))
	newConn := []string{noAutostart, "new", "conn", "--json"}
	closeTab := []string{noAutostart, "block", "close", "-s", newTab, newTab}
	gone := placed(settings.PlaceSession, "session:00000000-0000-4000-8000-000000000009")

	tests := []struct {
		name      string
		placement rex.Setting
		replies   []run.Result
		want      [][]string
		wantNote  string
	}{
		{
			"in the conn session", placed(settings.PlaceConn, ""),
			[]run.Result{listed, ran},
			[][]string{sessionList, runArgs(connSessionID)},
			"",
		},
		{
			"in a new conn session, its empty tab closed", placed(settings.PlaceConn, ""),
			[]run.Result{answered(noConn), made, ran, answered("")},
			[][]string{sessionList, newConn, runArgs(newSessionID), closeTab},
			"",
		},
		{
			"in a new conn session whose empty tab will not close", placed(settings.PlaceConn, ""),
			[]run.Result{answered(noConn), made, ran, failed("Error: busy\nmore")},
			[][]string{sessionList, newConn, runArgs(newSessionID), closeTab},
			tabNote + "Error: busy",
		},
		{
			"in a new conn session whose reply names no tab", placed(settings.PlaceConn, ""),
			[]run.Result{answered(noConn), answered(`{"session_id":"` + newSessionID + `"}`), ran},
			[][]string{sessionList, newConn, runArgs(newSessionID)},
			tabNote + "rex new: " + rex.ErrShape.Error() +
				": initial_windows is missing or not a list",
		},
		{
			"in a new conn session when the session picked is gone, its tab not closed", gone,
			[]run.Result{answered(noConn), made, ran, failed("Error: busy")},
			[][]string{sessionList, newConn, runArgs(newSessionID), closeTab},
			goneText + "; " + tabNote + "Error: busy",
		},
		{
			"in the session picked", placed(settings.PlaceSession, sessionID),
			[]run.Result{listed, ran},
			[][]string{sessionList, runArgs(sessionID)},
			"",
		},
		{
			"in conn when the session picked is gone", gone,
			[]run.Result{listed, ran},
			[][]string{sessionList, runArgs(connSessionID)},
			goneText,
		},
		{
			"a run that exits 0 with a reply not in Rex's shape", placed(settings.PlaceConn, ""),
			[]run.Result{listed, answered(`{"block_ids":3}`)},
			[][]string{sessionList, runArgs(connSessionID)},
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.replies...)
			open := rex.OpenWith(rexCalls.run)

			got := open(t.Context(), tt.placement, "my name!", "/work",
				[]string{"claude", "--name", "my name!"})
			if !got.OK {
				t.Fatalf("not opened: %+v", got)
			}

			if got.Error != "" {
				t.Errorf("Error = %q, want none", got.Error)
			}

			if got.ManualCommand != "" {
				t.Errorf("ManualCommand = %q, want none", got.ManualCommand)
			}

			if got.Note != tt.wantNote {
				t.Errorf("Note = %q, want %q", got.Note, tt.wantNote)
			}

			if !slices.EqualFunc(rexCalls.argv(), tt.want, slices.Equal) {
				t.Errorf("argv\n%q\nwant\n%q", rexCalls.argv(), tt.want)
			}
		})
	}
}

// listWait is how long a session.list of connMaker waits for a second open to list too.
const listWait = 200 * time.Millisecond

// connMaker is a rex with no conn session until rex new makes one. Each session.list waits for a
// second one, at most listWait, so two opens that are not kept apart both list before either
// makes the conn session. It holds no lock while it waits, so it never keeps two opens apart
// itself.
type connMaker struct {
	mu     sync.Mutex
	lists  int
	both   chan struct{}
	made   bool
	news   int
	runs   [][]string
	closes int
}

func (m *connMaker) run(_ context.Context, args []string, _ string) run.Result {
	switch {
	case slices.Contains(args, "session.list"):
		return m.list()
	case slices.Contains(args, "new"):
		m.mu.Lock()
		defer m.mu.Unlock()

		m.made = true
		m.news++

		return answered(newReply)
	case slices.Contains(args, "run"):
		m.mu.Lock()
		defer m.mu.Unlock()

		m.runs = append(m.runs, slices.Clone(args))

		return answered(`{"block_ids":[]}`)
	case slices.Contains(args, "close"):
		m.mu.Lock()
		defer m.mu.Unlock()

		m.closes++

		return answered("")
	}

	return failed("no reply for " + strings.Join(args, " "))
}

// list answers session.list once a second list has come, or listWait has passed.
func (m *connMaker) list() run.Result {
	m.mu.Lock()
	m.lists++

	if m.lists == 2 {
		close(m.both)
	}
	m.mu.Unlock()

	select {
	case <-m.both:
	case <-time.After(testtime.Scaled(listWait)):
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.made {
		return answered(`{"sessions":[{"session_id":"` + newSessionID + `","label":"conn"}]}`)
	}

	return answered(`{"sessions":[]}`)
}

// newReply is what rex new answers: the session made, and its first tab.
const newReply = `{"session_id":"` + newSessionID + `","initial_windows":[{"block_ids":["` +
	newTab + `"]}]}`

// TestOpensAtOnceMakeOneConnSession: two opens at once with no conn session make it once, and
// both open in it.
func TestOpensAtOnceMakeOneConnSession(t *testing.T) {
	t.Parallel()

	maker := &connMaker{
		mu: sync.Mutex{}, lists: 0, both: make(chan struct{}), made: false, news: 0, runs: nil,
		closes: 0,
	}
	open := rex.OpenWith(maker.run)

	var (
		waiting sync.WaitGroup
		opened  [2]termapp.Opened
	)

	for index := range opened {
		waiting.Go(func() {
			opened[index] = open(t.Context(), placed(settings.PlaceConn, ""), "n", "/work",
				[]string{"claude", "--name", "n"})
		})
	}

	waiting.Wait()

	for index, each := range opened {
		if !each.OK || each.Note != "" {
			t.Errorf("open %d = %+v, want opened with no note", index, each)
		}
	}

	if maker.news != 1 {
		t.Errorf("rex new called %d times, want 1", maker.news)
	}

	if maker.closes != 1 {
		t.Errorf("empty tabs closed %d, want 1", maker.closes)
	}

	for _, args := range maker.runs {
		if !slices.Contains(args, newSessionID) {
			t.Errorf("run %q, want it in the conn session %s", args, newSessionID)
		}
	}

	if len(maker.runs) != len(opened) {
		t.Errorf("%d runs, want %d", len(maker.runs), len(opened))
	}
}

func TestOpenFailureOffersALine(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("e", 300)
	gone := placed(settings.PlaceSession, "session:00000000-0000-4000-8000-000000000009")
	pasteLine := `cd '/tmp/it'\''s here' && claude --continue`

	tests := []struct {
		name      string
		placement rex.Setting
		dir       string
		replies   []run.Result
		wantError string
		wantLine  string
	}{
		{
			"session.list fails", gone, "/tmp/it's here",
			[]run.Result{failed("  Error: no server\nmore detail")},
			"Error: no server", pasteLine,
		},
		{
			"new fails", placed(settings.PlaceConn, ""), "/tmp/it's here",
			[]run.Result{answered(`{"sessions":[]}`), failed("Error: cannot create")},
			"Error: cannot create", pasteLine,
		},
		{
			"run fails", gone, "/tmp/it's here",
			[]run.Result{answered(fixture(t, "session_list.json")), failed("Error: no cwd")},
			"Error: no cwd", pasteLine,
		},
		{
			"a reply not in Rex's shape", placed(settings.PlaceConn, ""), "/tmp/it's here",
			[]run.Result{answered(`{"sessions":[]}`), answered(`{"session_id":3}`)},
			"rex new: " + rex.ErrShape.Error() + ": session_id is missing or not text", pasteLine,
		},
		{
			"a long error is cut", placed(settings.PlaceConn, ""), "/tmp/it's here",
			[]run.Result{failed(long)},
			strings.Repeat("e", 200), pasteLine,
		},
		{
			"a folder beyond ASCII has no line", placed(settings.PlaceConn, ""), "/tmp/José",
			[]run.Result{failed("Error: down")},
			"Error: down; the folder or the command holds a character other than printable " +
				"ASCII, so there is no command to paste", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			open := rex.OpenWith(newScript(tt.replies...).run)

			got := open(t.Context(), tt.placement, "n", tt.dir, []string{"claude", "--continue"})
			if got.OK {
				t.Fatal("opened")
			}

			if got.Error != tt.wantError {
				t.Errorf("Error = %q, want %q", got.Error, tt.wantError)
			}

			if got.ManualCommand != tt.wantLine {
				t.Errorf("ManualCommand = %q, want %q", got.ManualCommand, tt.wantLine)
			}

			if got.Note != "" {
				t.Errorf("a failed open has a note: %q", got.Note)
			}
		})
	}
}

// TestAFailedRunClosesTheNewConnSessionsTab: a run that fails after rex new made the conn
// session still closes its empty tab, since a later open finds the session and makes no other.
func TestAFailedRunClosesTheNewConnSessionsTab(t *testing.T) {
	t.Parallel()

	rexCalls := newScript(
		answered(`{"sessions":[]}`), answered(newReply), failed("Error: no cwd"), answered("{}"),
	)

	got := rex.OpenWith(rexCalls.run)(t.Context(), placed(settings.PlaceConn, ""), "n", "/work",
		[]string{"claude"})
	if got.OK {
		t.Fatal("opened")
	}

	if got.Error != "Error: no cwd" {
		t.Errorf("Error = %q, want the run's", got.Error)
	}

	calls := rexCalls.argv()
	last := calls[len(calls)-1]

	want := []string{noAutostart, "block", "close", "-s", newTab, newTab}
	if !slices.Equal(last, want) {
		t.Errorf("last call %q, want %q", last, want)
	}
}

// TestAnOpenWaitsNoLongerThanItsRequest: an open that waits behind another and whose request
// ends first starts nothing, and says so with the line to paste.
func TestAnOpenWaitsNoLongerThanItsRequest(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})

	held := func(context.Context, []string, string) run.Result {
		close(started)
		<-release

		return failed("Error: down")
	}

	open := rex.OpenWith(held)
	first := make(chan termapp.Opened, 1)

	go func() {
		first <- open(t.Context(), placed(settings.PlaceConn, ""), "n", "/work", []string{"a"})
	}()

	<-started

	ended, cancel := context.WithCancel(t.Context())
	cancel()

	got := open(ended, placed(settings.PlaceConn, ""), "n", "/work", []string{"claude"})

	close(release)
	<-first

	want := termapp.Opened{
		OK: false, Error: rex.ErrOpenBusy.Error(), ManualCommand: "cd /work && claude", Note: "",
	}
	if got != want {
		t.Errorf("open = %+v, want %+v", got, want)
	}
}

func TestFocus(t *testing.T) {
	t.Parallel()

	inspect := answered(fixture(t, "block_inspect.json"))
	focused := answered(`{"revision":1}`)
	sessions := answered(fixture(t, "session_list.json"))
	oneApp := answered(oneAppReply)
	twoApps := answered(fixture(t, "client_list.json"))
	unlabelled := answered(`{"sessions":[{"session_id":"` + connSessionID + `"}]}`)

	tests := []struct {
		name      string
		replies   []run.Result
		want      string
		wantErr   error
		wantCalls int
		wantFront int
	}{
		{"no clients", []run.Result{answered(`{"clients":[]}`)}, "", rex.ErrNoApp, 1, 0},
		{
			"only the command line",
			[]run.Result{answered(
				`{"clients":[{"connection_state":"connected","info":{"kind":"cli"}}]}`)},
			"", rex.ErrNoApp, 1, 0,
		},
		{
			"an app that is gone",
			[]run.Result{answered(
				`{"clients":[{"connection_state":"lost","info":{"kind":"app"}}]}`)},
			"", rex.ErrNoApp, 1, 0,
		},
		{
			"only an app on another machine",
			[]run.Result{answered(`{"clients":[{"connection_state":"connected",` +
				`"info":{"kind":"app"},"principal":{"transport":"tcp"}}]}`)},
			"", rex.ErrNoApp, 1, 0,
		},
		{"one app", []run.Result{oneApp, inspect, focused, sessions}, "conn", nil, 4, 1},
		{"two apps", []run.Result{twoApps, inspect, focused, sessions}, "conn", nil, 4, 1},
		{
			"a session without a label is named by its id",
			[]run.Result{oneApp, inspect, focused, unlabelled},
			connSessionID, nil, 4, 1,
		},
		{
			"a session not listed is named by its id",
			[]run.Result{oneApp, inspect, focused, answered(`{"sessions":[]}`)},
			connSessionID, nil, 4, 1,
		},
		{
			"a session list that fails names the session by its id",
			[]run.Result{oneApp, inspect, focused, failed("Error: busy")},
			connSessionID, nil, 4, 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.replies...)
			bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}

			got := rex.OpsWith(rexCalls.run, bringing.bring).Focus(t.Context(), at())
			if !errors.Is(got.Err, tt.wantErr) {
				t.Fatalf("Err = %v, want %v", got.Err, tt.wantErr)
			}

			if got.Stdout != tt.want {
				t.Errorf("Stdout = %q, want %q", got.Stdout, tt.want)
			}

			checkFocusCalls(t, rexCalls, tt.wantCalls)

			if bringing.calls() != tt.wantFront {
				t.Errorf("brought to the front %d times, want %d", bringing.calls(), tt.wantFront)
			}
		})
	}
}

// checkFocusCalls checks the number of calls a focus made, and that none switched a window.
func checkFocusCalls(t *testing.T, rexCalls *script, want int) {
	t.Helper()

	if len(rexCalls.calls) != want {
		t.Errorf("%d calls, want %d: %q", len(rexCalls.calls), want, rexCalls.argv())
	}

	for _, args := range rexCalls.argv() {
		if slices.Contains(args, "session.select") {
			t.Errorf("a window was switched: %q", args)
		}
	}
}

// TestFocusFails: a focus that fails says so, and brings nothing to the front before the block
// is focused.
func TestFocusFails(t *testing.T) {
	t.Parallel()

	oneApp := answered(oneAppReply)
	inspect := answered(fixture(t, "block_inspect.json"))

	tests := []struct {
		name       string
		replies    []run.Result
		frontFails bool
		wantStderr string
		wantCalls  int
		wantFront  int
	}{
		{
			"client.list fails",
			[]run.Result{failed("Error: no server")},
			false, "Error: no server",
			1, 0,
		},
		{
			"block inspect fails",
			[]run.Result{oneApp, failed("Error: no block")},
			false,
			"Error: no block", 2, 0,
		},
		{
			"focus_block fails",
			[]run.Result{oneApp, inspect, failed("Error: refused")},
			false,
			"Error: refused", 3, 0,
		},
		{
			"the front fails",
			[]run.Result{oneApp, inspect, answered(`{"revision":1}`)},
			true,
			"open: no app", 3, 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.replies...)
			bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}

			if tt.frontFails {
				bringing.result = failed("open: no app")
			}

			got := rex.OpsWith(rexCalls.run, bringing.bring).Focus(t.Context(), at())
			if got.Err == nil {
				t.Fatal("the focus succeeded")
			}

			if got.Stderr != tt.wantStderr {
				t.Errorf("Stderr = %q, want %q", got.Stderr, tt.wantStderr)
			}

			checkFocusCalls(t, rexCalls, tt.wantCalls)

			if bringing.calls() != tt.wantFront {
				t.Errorf("brought to the front %d times, want %d", bringing.calls(), tt.wantFront)
			}
		})
	}
}

// TestFocusWithNoAppSaysSo: the text the page shows is the reason.
func TestFocusWithNoAppSaysSo(t *testing.T) {
	t.Parallel()

	rexCalls := newScript(answered(`{"clients":[]}`))

	got := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Focus(t.Context(), at())
	if got.Stderr != "the Rex app is not running" {
		t.Errorf("Stderr = %q", got.Stderr)
	}
}

// TestCommandRunsTheProgram: Command runs bin itself with the stdin it is given, so a missing
// program is a failed result and not a panic.
func TestCommandRunsTheProgram(t *testing.T) {
	t.Parallel()

	got := rex.Command("/bin/cat")(t.Context(), nil, "-1")
	if got.Err != nil {
		t.Fatalf("Err = %v", got.Err)
	}

	if got.Stdout != "-1" {
		t.Errorf("Stdout = %q, want the stdin given", got.Stdout)
	}

	// wantCode is the exit code: run.Result's -1 for a program that never started.
	tests := []struct {
		name     string
		bin      string
		wantCode int
	}{
		{"a program that succeeds", "/usr/bin/true", 0},
		{"a program that fails", "/usr/bin/false", 1},
		{"a missing program", "/nonexistent/rex", -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := rex.OpsWith(rex.Command(tt.bin), unexpectedFront(t)).Enter(t.Context(), at())
			if got.Code != tt.wantCode {
				t.Errorf("Code = %d, want %d (Err = %v)", got.Code, tt.wantCode, got.Err)
			}
		})
	}
}

func TestOpenRunsTheProgram(t *testing.T) {
	t.Parallel()

	open := rex.Open("/nonexistent/rex")

	got := open(t.Context(), placed(settings.PlaceConn, ""), "n", "/tmp",
		[]string{"claude", "--continue"})
	if got.OK {
		t.Fatal("a missing program opened")
	}

	if got.ManualCommand != "cd /tmp && claude --continue" {
		t.Errorf("ManualCommand = %q", got.ManualCommand)
	}
}

func TestListSessions(t *testing.T) {
	t.Parallel()

	rexCalls := newScript(answered(fixture(t, "session_list.json")))

	got, err := rex.ListSessions(t.Context(), rexCalls.run)
	if err != nil {
		t.Fatalf("err = %v", err)
	}

	want := []rex.Session{{ID: sessionID, Label: "work"}, {ID: connSessionID, Label: "conn"}}
	if !slices.Equal(got, want) {
		t.Errorf("sessions = %+v, want %+v", got, want)
	}

	wantArgv := [][]string{{noAutostart, "api", "call", "session.list"}}
	if !slices.EqualFunc(rexCalls.argv(), wantArgv, slices.Equal) {
		t.Errorf("argv %q, want %q", rexCalls.argv(), wantArgv)
	}
}

// errCommandFailed is the error run gives a program that exited with an error, naming the
// command.
var errCommandFailed = &run.Error{
	Message: "Command failed: rex --autostart=false api call session.list", Code: 1, Spawn: "",
	Killed: false,
}

// TestListSessionsFails: a failed list says why in rex's own first line, as an open's error
// does, not in the words that name the command; a reply not in Rex's shape says so.
func TestListSessionsFails(t *testing.T) {
	t.Parallel()

	commandFailed := failed("  Error: no Rex server is running\nstart Rex first\n")
	commandFailed.Err = errCommandFailed

	silent := failed("")
	silent.Err = errCommandFailed

	tests := []struct {
		name    string
		reply   run.Result
		want    string
		wantErr error
	}{
		{"rex fails", commandFailed, "Error: no Rex server is running", errCommandFailed},
		{
			"rex fails and says nothing", silent,
			"Command failed: rex --autostart=false api call session.list", errCommandFailed,
		},
		{
			"a reply not in Rex's shape", answered(`{"sessions":3}`),
			"rex api call session.list: " + rex.ErrShape.Error() +
				": sessions is missing or not a list",
			rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ListSessions(t.Context(), newScript(tt.reply).run)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if err.Error() != tt.want {
				t.Errorf("err says %q, want %q", err.Error(), tt.want)
			}

			if got != nil {
				t.Errorf("a failed list gave sessions: %+v", got)
			}
		})
	}
}

// TestRexIsNeverStarted: every call any op or the opener makes tells rex not to start a server.
func TestRexIsNeverStarted(t *testing.T) {
	t.Parallel()

	inspect := answered(fixture(t, "block_inspect.json"))
	replies := []run.Result{
		answered(""), answered(""), answered(""), inspect, answered("{}"),
		answered(fixture(t, "client_list.json")), inspect, answered(`{"revision":1}`),
		answered(fixture(t, "session_list.json")), answered(fixture(t, "format_whole.json")),
		answered(`{"sessions":[]}`), answered(fixture(t, "new.json")),
		answered(fixture(t, "run.json")), answered(""),
	}
	rexCalls := newScript(replies...)
	bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}
	ops := rex.OpsWith(rexCalls.run, bringing.bring)

	results := []run.Result{
		ops.Type(t.Context(), at(), "x"), ops.Enter(t.Context(), at()),
		ops.Close(t.Context(), at()), ops.Paste(t.Context(), at(), "x"),
		ops.Focus(t.Context(), at()), ops.Read(t.Context(), at(), 1),
	}
	for _, result := range results {
		if result.Err != nil {
			t.Errorf("Err = %v", result.Err)
		}
	}

	opened := rex.OpenWith(rexCalls.run)(
		t.Context(), placed(settings.PlaceConn, ""), "n", "/work", []string{"claude"})
	if !opened.OK {
		t.Errorf("not opened: %+v", opened)
	}

	// The new conn session's empty tab closed, so the open took its whole way.
	if opened.Note != "" {
		t.Errorf("Note = %q, want none", opened.Note)
	}

	if len(rexCalls.calls) != len(replies) {
		t.Errorf("%d calls, want one for each of the %d replies", len(rexCalls.calls), len(replies))
	}

	for _, args := range rexCalls.argv() {
		if args[0] != noAutostart || slices.Contains(args[1:], noAutostart) {
			t.Errorf("argv %q does not start with %s once", args, noAutostart)
		}
	}
}

// TestABlockInspectThatFailsStops: an op that needs the block's Rex session reads it first, and
// when that read fails, the call that needs it is never made and Rex is not brought forward.
func TestABlockInspectThatFailsStops(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		do      opCall
		replies []run.Result
		never   string
	}{
		{"paste", pasting("hi"), []run.Result{failed("Error: no block")}, "block.event"},
		{
			"focus", focusing,
			[]run.Result{answered(oneAppReply), failed("Error: no block")},
			"session.focus_block",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.replies...)
			bringing := &front{mu: sync.Mutex{}, count: 0, result: answered("")}

			got := tt.do(t.Context(), rex.OpsWith(rexCalls.run, bringing.bring))
			if got.Stderr != "Error: no block" {
				t.Errorf("Stderr = %q, want rex's own error", got.Stderr)
			}

			for _, args := range rexCalls.argv() {
				if slices.Contains(args, tt.never) {
					t.Errorf("%s was called after block inspect failed: %q", tt.never, args)
				}
			}

			if len(rexCalls.calls) != len(tt.replies) {
				t.Errorf("%d calls, want %d: %q", len(rexCalls.calls), len(tt.replies),
					rexCalls.argv())
			}

			if bringing.calls() != 0 {
				t.Errorf("brought to the front %d times, want none", bringing.calls())
			}
		})
	}
}
