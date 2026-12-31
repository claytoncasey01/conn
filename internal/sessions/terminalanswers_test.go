package sessions_test

import (
	"bytes"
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

const terminalGolden = "../../testdata/answers/sessions/terminal.json"

const rexReplies = "../rex/testdata"

const rexTestBlock = "block:00000000-0000-4000-8000-000000000011"

const noAppClients = `{"clients":[]}`

type terminalAnswer struct {
	Status int `json:"status"`
	Body   any `json:"body"`
}

func (w *world) rexSession(pid int, status string) {
	w.t.Helper()

	w.procs = append(w.procs, "700 1 /Applications/Rex Server.app/Contents/MacOS/rex",
		"710 700 /bin/zsh", strconv.Itoa(pid)+" 710 claude")
	w.envs[float64(pid)] = "claude REX_BLOCK=" + rexTestBlock
	w.registerAt(pid, status, "rex-")
}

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

func broughtForward(context.Context) run.Result {
	return run.Result{
		Stdout: "", Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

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

	checkGolden(t, terminalGolden, append(got, '\n'))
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

func readRecorded(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(rexReplies, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()

	if os.Getenv("CONN_UPDATE_GOLDEN") == "1" {
		err := os.WriteFile(path, got, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		t.Errorf("%s changed:\n got  %s\n want %s", path, got, want)
	}
}
