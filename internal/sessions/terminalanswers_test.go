package sessions_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// terminalGolden is what the routes that act on a session's terminal answer, case by case, as
// the page reads it: src/lib/ask.test.ts reads the same file. CONN_UPDATE_GOLDEN=1 rewrites it.
const terminalGolden = "../../testdata/answers/sessions/terminal.json"

// rexReplies is where Rex's own replies are kept, as rex prints them.
const rexReplies = "../rex/testdata"

// rexTestBlock is the block of the Rex fixtures' block inspect, in the session labelled conn.
const rexTestBlock = "block:00000000-0000-4000-8000-000000000011"

// noAppClients is client.list with no Rex app connected.
const noAppClients = `{"clients":[]}`

// terminalAnswer is one answer: its status and its body.
type terminalAnswer struct {
	Status int `json:"status"`
	Body   any `json:"body"`
}

// rexSession is a Claude session running in the Rex block rexTestBlock.
func (w *world) rexSession(pid int, status string) {
	w.t.Helper()

	w.procs = append(w.procs, "700 1 /Applications/Rex Server.app/Contents/MacOS/rex",
		"710 700 /bin/zsh", strconv.Itoa(pid)+" 710 claude")
	w.envs[float64(pid)] = "claude REX_BLOCK=" + rexTestBlock
	w.registerAt(pid, status, "rex-")
}

// plainSession is a Claude session in no terminal Conn can find.
func (w *world) plainSession(pid int, status string) {
	w.t.Helper()

	w.procs = append(w.procs, strconv.Itoa(pid)+" 1 claude")
	w.registerAt(pid, status, "plain-")
}

func (w *world) registerAt(pid int, status, prefix string) {
	w.t.Helper()

	folder := w.folder(prefix+strconv.Itoa(pid), "")
	w.register(strconv.Itoa(pid)+".json", map[string]any{
		"pid": pid, "sessionId": "s-" + strconv.Itoa(pid), "cwd": folder,
		"name": "n" + strconv.Itoa(pid), "status": status, "statusUpdatedAt": 1,
	})
}

// fakeRex answers rex's calls with Rex's recorded replies, clients as client.list's reply.
func fakeRex(t *testing.T, clients string) rex.Runner {
	t.Helper()

	replies := map[string]string{
		"client.list":         clients,
		"inspect":             readRecorded(t, "block_inspect.json"),
		"session.focus_block": "{}",
		"session.list":        readRecorded(t, "session_list.json"),
	}

	return func(_ context.Context, args []string, _ string) run.Result {
		for word, reply := range replies {
			if slices.Contains(args, word) {
				return run.Result{
					Stdout: reply, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false,
					Signal: "", Overflowed: "", OutputLeftOpen: false,
				}
			}
		}

		t.Errorf("rex %v was not expected", args)

		return run.Result{
			Stdout: "", Stderr: "unexpected", Code: 1, Err: os.ErrInvalid, Spawn: "",
			Killed: false, Signal: "", Overflowed: "", OutputLeftOpen: false,
		}
	}
}

// broughtForward is a Rex app brought to the front.
func broughtForward(context.Context) run.Result {
	return run.Result{
		Stdout: "", Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

// terminalWorld is a world with a cmux session 80, a Rex session 81, and sessions 82 (waiting)
// and 83 (idle) in no terminal, its Rex answering client.list with clients.
func terminalWorld(t *testing.T, clients string) *sessions.Loop {
	t.Helper()

	fake := newWorld(t)
	fake.cmuxSession(80, "w80", "idle", "", idleBox, 1)
	fake.rexSession(81, "idle")
	fake.plainSession(82, "waiting")
	fake.plainSession(83, "idle")
	fake.rex = rex.OpsWith(fakeRex(t, clients), broughtForward)

	loop := start(t, fake)
	read(t, loop)

	return loop
}

func TestTheTerminalAnswersThePageReadsAreGolden(t *testing.T) {
	t.Parallel()

	withApp := terminalWorld(t, readRecorded(t, "client_list.json"))
	noApp := terminalWorld(t, noAppClients)
	ctx := t.Context()
	answer := sessions.AnswerBody{
		AskID: "a", Choice: "1", Text: nil, HasChoice: true, HasText: false,
	}

	replies := map[string]sessions.Reply{
		"openedCmux":       withApp.OpenTerminal(ctx, "80"),
		"openedRex":        withApp.OpenTerminal(ctx, "81"),
		"rexNotRunning":    noApp.OpenTerminal(ctx, "81"),
		"noTerminalOpen":   withApp.OpenTerminal(ctx, "83"),
		"noTerminalReply":  withApp.Reply(ctx, "83", "hello"),
		"noTerminalAnswer": withApp.Answer(ctx, "82", answer),
		"noTerminalClose":  withApp.CloseWorkspace(ctx, "83"),
	}

	cases := map[string]terminalAnswer{}
	for name, reply := range replies {
		cases[name] = terminalAnswer{Status: reply.Code, Body: reply.Body}
	}

	got, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	got = append(got, '\n')

	if os.Getenv("CONN_UPDATE_GOLDEN") == "1" {
		err = os.WriteFile(terminalGolden, got, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(terminalGolden)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(want) {
		t.Errorf("the answers are\n%s\nwant\n%s", got, want)
	}
}

func TestAFocusSaysWhatItSelected(t *testing.T) {
	t.Parallel()

	rexSaid := "Rex: the tab is selected in the Rex session "
	long := strings.Repeat("n", sessions.MaxRexSessionUnits+1)

	tests := []struct {
		name    string
		app     termapp.App
		printed string
		want    string
	}{
		{"cmux, whatever it printed", termapp.Cmux, "OK workspace:1", "cmux workspace selected"},
		{"a Rex session's label", termapp.Rex, "conn\n", rexSaid + "conn"},
		{"a Rex session's id", termapp.Rex, "session:01", rexSaid + "session:01"},
		{"only the first line", termapp.Rex, "work\nmore", rexSaid + "work"},
		{"a long label is cut", termapp.Rex, long, rexSaid + long[:sessions.MaxRexSessionUnits]},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := sessions.FocusedText(test.app, test.printed)
			if got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

// readRecorded is one of Rex's recorded replies.
func readRecorded(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(rexReplies, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}
