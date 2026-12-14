package rex_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	agyBlock   = "block:01a25c3e-0000-7000-8000-000000000001"
	codexBlock = "block:01a25c3e-0000-7000-8000-000000000002"
	demoFolder = "/Users/someone/src/demo app"
)

// The lines of testdata/events_tools.jsonl, in order.
const (
	readyWithAgy = iota
	agyIdle
	codexByEffectiveApp
	readyAlone
	notAFileURL
	cwdAndPwd
	readyWithABadTerminal
)

func toolLines(t *testing.T) []string {
	t.Helper()

	data, err := os.ReadFile("testdata/events_tools.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func tooManyTerminals() string {
	terminal := `{"type":"status","block":"` + agyBlock + `","record":{"state":"idle",` +
		`"updated_at":"2026-12-07T12:08:25Z"}}`
	terminals := make([]string, rex.MaxTerminals+1)

	for index := range terminals {
		terminals[index] = terminal
	}

	return `{"type":"ready","terminals":[` + strings.Join(terminals, ",") + `]}`
}

func parseTool(t *testing.T, line int) termapp.Event {
	t.Helper()

	event, err := rex.ParseEvent([]byte(toolLines(t)[line]))
	if err != nil {
		t.Fatal(err)
	}

	return event
}

func TestParseToolEvents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		line       int
		wantKind   termapp.EventKind
		wantBlock  string
		wantApp    string
		wantFolder string
	}{
		{
			"a status with its folder", agyIdle, termapp.EventStatus, agyBlock, "antigravity",
			demoFolder,
		},
		{
			"the app from effective_app", codexByEffectiveApp, termapp.EventStatus, codexBlock,
			"codex", "",
		},
		{
			"a folder that is not a file URL", notAFileURL, termapp.EventStatus,
			"block:01a25c3e-0000-7000-8000-000000000003", "opencode", "",
		},
		{
			"the program's own folder before the shell's", cwdAndPwd, termapp.EventStatus,
			"block:01a25c3e-0000-7000-8000-000000000004", "codex", "/Users/someone/src/real",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := parseTool(t, tt.line)
			if got.Kind != tt.wantKind {
				t.Errorf("kind = %q, want %q", got.Kind, tt.wantKind)
			}

			if got.Block != tt.wantBlock {
				t.Errorf("block = %q, want %q", got.Block, tt.wantBlock)
			}

			if got.Status == nil || got.Status.App != tt.wantApp {
				t.Errorf("status = %+v, want the app %q", got.Status, tt.wantApp)
			}

			if got.Folder != tt.wantFolder {
				t.Errorf("folder = %q, want %q", got.Folder, tt.wantFolder)
			}
		})
	}
}

func TestReadyListsTheTerminalsRunningATool(t *testing.T) {
	t.Parallel()

	got := parseTool(t, readyWithAgy)
	if got.Kind != termapp.EventReady {
		t.Fatalf("kind = %q, want %q", got.Kind, termapp.EventReady)
	}

	if len(got.Terminals) != 1 {
		t.Fatalf("terminals = %d, want 1", len(got.Terminals))
	}

	terminal := got.Terminals[0]
	if terminal.Block != agyBlock {
		t.Errorf("block = %q, want %q", terminal.Block, agyBlock)
	}

	if terminal.Folder != demoFolder {
		t.Errorf("folder = %q, want %q", terminal.Folder, demoFolder)
	}

	want := &termapp.Status{
		State: "blocked", Kind: "permission", Message: "", App: "antigravity", OwnerPID: 4242,
		OwnerName: "agy", UpdatedAt: 1797249600000,
	}
	checkStatus(t, terminal.Status, want)
}

func TestReadyWithoutTerminals(t *testing.T) {
	t.Parallel()

	got := parseTool(t, readyAlone)
	if got.Kind != termapp.EventReady {
		t.Errorf("kind = %q, want %q", got.Kind, termapp.EventReady)
	}

	if len(got.Terminals) != 0 {
		t.Errorf("terminals = %+v, want none", got.Terminals)
	}
}

func TestReadyRefusesTooManyTerminals(t *testing.T) {
	t.Parallel()

	_, err := rex.ParseEvent([]byte(tooManyTerminals()))
	if !errors.Is(err, rex.ErrTooMany) {
		t.Errorf("error = %v, want %v", err, rex.ErrTooMany)
	}
}

func TestReadySkipsATerminalItCannotRead(t *testing.T) {
	t.Parallel()

	got := parseTool(t, readyWithABadTerminal)
	if len(got.Terminals) != 1 {
		t.Fatalf("terminals = %d, want 1", len(got.Terminals))
	}

	if got.Terminals[0].Block != agyBlock {
		t.Errorf("block = %q, want %q", got.Terminals[0].Block, agyBlock)
	}
}
