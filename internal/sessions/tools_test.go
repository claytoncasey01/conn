package sessions_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	agyPID = 4242
	// sameFolder in a table row stands for the test's own folder in acme/widgets.
	sameFolder = "<the folder>"
)

type toolRow struct {
	ID         string  `json:"id"`
	Tool       string  `json:"tool"`
	ToolName   string  `json:"toolName"`
	Cwd        string  `json:"cwd"`
	Project    string  `json:"project"`
	Repo       *string `json:"repo"`
	Status     string  `json:"status"`
	WaitingFor *string `json:"waitingFor"`
	Failed     bool    `json:"failed"`
	Activity   string  `json:"activity"`
}

func (r toolRow) String() string {
	waiting := "nil"
	if r.WaitingFor != nil {
		waiting = *r.WaitingFor
	}

	return r.Tool + "/" + r.Status + "/" + waiting + "/" + r.Activity
}

func toolBlockOf(index int) string {
	return fmt.Sprintf("block:00000000-0000-4000-9000-%012d", index)
}

func toolStatus(app, state, kind, message string, pid int, name string) *termapp.Status {
	return &termapp.Status{
		State: state, Kind: kind, Message: message, App: app, OwnerPID: float64(pid),
		OwnerName: name, UpdatedAt: rexReported,
	}
}

func agyStatus(state, kind, message string) *termapp.Status {
	return toolStatus("antigravity", state, kind, message, agyPID, "agy")
}

func toolEvent(index int, folder string, status *termapp.Status) termapp.Event {
	return termapp.Event{
		Kind: termapp.EventStatus, Block: toolBlockOf(index), Status: status, Folder: folder,
		Terminals: nil,
	}
}

func readyWith(terminals ...termapp.Event) termapp.Event {
	return termapp.Event{
		Kind: termapp.EventReady, Block: "", Status: nil, Folder: "", Terminals: terminals,
	}
}

func (w *world) setProcs(procs ...string) {
	w.mutex.Lock()
	defer w.mutex.Unlock()

	w.procs = procs
}

type toolWorld struct {
	fake   *world
	stream *follower
	loop   *sessions.Loop
	// folder is in acme/widgets, hidden in acme/hidden.
	folder string
	hidden string
}

// toolStream is a page, no Claude session, agy running as agyPID, and a started stream.
func toolStream(t *testing.T) toolWorld {
	t.Helper()

	fake := newWorld(t)
	fake.procs = append(fake.procs, strconv.Itoa(agyPID)+" 1 agy")
	folder := fake.folder("demo", "acme/widgets")
	hidden := fake.folder("secret", "acme/hidden")

	stream := newFollower()
	fake.follow = stream.follow

	loop := start(t, fake)
	listening(t, loop)
	waitUntil(t, "the stream started", stream.live)

	return toolWorld{fake: fake, stream: stream, loop: loop, folder: folder, hidden: hidden}
}

func toolsOf(t *testing.T, loop *sessions.Loop) []toolRow {
	t.Helper()

	data, err := loop.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var got struct {
		Tools []toolRow `json:"otherTools"`
	}

	err = json.Unmarshal(data, &got)
	if err != nil {
		t.Fatal(err)
	}

	return got.Tools
}

func waitForTools(t *testing.T, loop *sessions.Loop, want ...string) []toolRow {
	t.Helper()

	var rows []toolRow

	waitUntil(t, fmt.Sprintf("the tools %q", want), func() bool {
		rows = toolsOf(t, loop)

		shown := make([]string, 0, len(rows))
		for _, row := range rows {
			shown = append(shown, row.String())
		}

		return slices.Equal(shown, want)
	})

	return rows
}

func TestReadyListsTheTerminalsRunningATool(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)
	tools.stream.send(t, readyWith(toolEvent(1, tools.folder,
		agyStatus("blocked", "permission", "Trust this folder?"))))

	rows := waitForTools(t, tools.loop,
		"antigravity/waiting/permission prompt/Trust this folder?")
	row := rows[0]

	if row.ID != toolBlockOf(1) {
		t.Errorf("id = %q, want %q", row.ID, toolBlockOf(1))
	}

	if row.ToolName != "Antigravity" {
		t.Errorf("tool name = %q, want Antigravity", row.ToolName)
	}

	if row.Failed {
		t.Error("failed = true, want false")
	}

	if row.Cwd != tools.folder {
		t.Errorf("cwd = %q, want %q", row.Cwd, tools.folder)
	}

	if row.Project != "demo" {
		t.Errorf("project = %q, want demo", row.Project)
	}

	if row.Repo == nil || *row.Repo != "acme/widgets" {
		t.Errorf("repo = %v, want acme/widgets", row.Repo)
	}
}

func TestAToolStatusChangesItsRow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		event termapp.Event
		want  []string
	}{
		{
			"working", toolEvent(1, "", agyStatus("working", "", "Editing main.go")),
			[]string{"antigravity/busy/nil/Editing main.go"},
		},
		{
			"a question", toolEvent(1, "", agyStatus("blocked", "question", "")),
			[]string{"antigravity/waiting/input needed/"},
		},
		{
			"blocked for no stated reason", toolEvent(1, "", agyStatus("blocked", "", "")),
			[]string{"antigravity/waiting/input needed/"},
		},
		{
			"done", toolEvent(1, "", agyStatus("done", "", "")),
			[]string{"antigravity/idle/nil/"},
		},
		{"a program that is no listed tool", toolEvent(1, "",
			toolStatus("cargo", "working", "", "", agyPID, "agy")), []string{}},
		{"cleared", termapp.Event{
			Kind: termapp.EventCleared, Block: toolBlockOf(1), Status: nil, Folder: "",
			Terminals: nil,
		}, []string{}},
		{"a second tool", toolEvent(2, sameFolder, agyStatus("working", "", "")), []string{
			"antigravity/idle/nil/", "antigravity/busy/nil/",
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tools := toolStream(t)
			tools.stream.send(t, readyWith(toolEvent(1, tools.folder,
				agyStatus("idle", "", ""))))
			waitForTools(t, tools.loop, "antigravity/idle/nil/")

			event := tt.event
			if event.Folder == sameFolder {
				event.Folder = tools.folder
			}

			tools.stream.send(t, event)
			waitForTools(t, tools.loop, tt.want...)
		})
	}
}

func TestAToolKeepsItsFolderWhenAStatusSaysNone(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)
	tools.stream.send(t, readyWith(toolEvent(1, tools.folder, agyStatus("idle", "", ""))))
	waitForTools(t, tools.loop, "antigravity/idle/nil/")

	tools.stream.send(t, toolEvent(1, "", agyStatus("working", "", "")))

	rows := waitForTools(t, tools.loop, "antigravity/busy/nil/")
	if rows[0].Cwd != tools.folder {
		t.Errorf("cwd = %q, want %q", rows[0].Cwd, tools.folder)
	}
}

func TestReadyReplacesTheToolRows(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)
	tools.stream.send(t, readyWith(toolEvent(1, tools.folder, agyStatus("idle", "", ""))))
	waitForTools(t, tools.loop, "antigravity/idle/nil/")

	tools.stream.send(t, readyWith())
	waitForTools(t, tools.loop)
}

// Rex and ps can name one program differently, as for a link to a versioned file.
func TestAToolIsListedOnlyWhileItsProgramRuns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		procs []string
		want  []string
	}{
		{"it quits", []string{"1 0 /sbin/launchd"}, []string{}},
		{"its pid becomes another program's", []string{
			"1 0 /sbin/launchd", strconv.Itoa(agyPID) + " 1 /bin/zsh",
		}, []string{}},
		{"it keeps running", []string{
			"1 0 /sbin/launchd", strconv.Itoa(agyPID) + " 1 agy",
		}, []string{"antigravity/busy/nil/"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tools := toolStream(t)
			tools.stream.send(t, toolEvent(1, tools.folder,
				toolStatus("antigravity", "working", "", "", agyPID, "1.5.30")))
			tools.stream.send(t, toolEvent(2, tools.folder,
				toolStatus("antigravity", "idle", "", "", agyPID+1, "agy")))
			waitForTools(t, tools.loop, "antigravity/busy/nil/")

			tools.fake.setProcs(tt.procs...)
			time.Sleep(testtime.Scaled(quietPeriod))
			waitForTools(t, tools.loop, tt.want...)
		})
	}
}

func TestALostStreamDropsTheToolRows(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)
	tools.stream.send(t, readyWith(toolEvent(1, tools.folder, agyStatus("idle", "", ""))))
	waitForTools(t, tools.loop, "antigravity/idle/nil/")

	tools.stream.send(t, eventOf(termapp.EventEnded))
	waitForTools(t, tools.loop)
}

func TestATerminalOfAClaudeSessionIsNoToolRow(t *testing.T) {
	t.Parallel()

	claudes := termapp.Event{
		Kind: termapp.EventStatus, Block: rexBlockOf(30),
		Status: toolStatus("codex", "working", "", "", 30, "claude"), Folder: "/tmp",
		Terminals: nil,
	}

	tests := []struct {
		name  string
		event termapp.Event
	}{
		{"in a status", claudes},
		{"in ready", readyWith(claudes)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream, loop := readyStream(t, newRexTerm(nil, idleBox))
			stream.send(t, tt.event)
			time.Sleep(testtime.Scaled(quietPeriod))

			if rows := toolsOf(t, loop); len(rows) != 0 {
				t.Errorf("tools = %v, want none", rows)
			}
		})
	}
}

func TestToolRowsAreLimited(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)

	terminals := make([]termapp.Event, 0, sessions.MaxToolTerminals)
	for index := range sessions.MaxToolTerminals {
		terminals = append(terminals, toolEvent(index, tools.folder, agyStatus("idle", "", "")))
	}

	tools.stream.send(t, readyWith(terminals...))
	tools.stream.send(t, toolEvent(sessions.MaxToolTerminals, tools.folder,
		agyStatus("idle", "", "")))
	time.Sleep(testtime.Scaled(quietPeriod))

	if rows := toolsOf(t, tools.loop); len(rows) != sessions.MaxToolTerminals {
		t.Errorf("tools = %d, want %d", len(rows), sessions.MaxToolTerminals)
	}
}

// A folder Conn cannot place could be in a repository the allowlist leaves out.
func TestAToolConnMayNotShowIsNotListed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		folder func(tools toolWorld) string
	}{
		{"an unknown folder", func(toolWorld) string { return "" }},
		{"a hidden repository", func(tools toolWorld) string { return tools.hidden }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tools := toolStream(t)
			tools.stream.send(t, readyWith(
				toolEvent(1, tt.folder(tools), agyStatus("blocked", "permission", "rm -rf build")),
				toolEvent(2, tools.folder, agyStatus("idle", "", "")),
			))

			rows := waitForTools(t, tools.loop, "antigravity/idle/nil/")
			if rows[0].ID != toolBlockOf(2) {
				t.Errorf("id = %q, want %q", rows[0].ID, toolBlockOf(2))
			}
		})
	}
}

func TestAToolThatEndsInAnErrorIsIdleAndFailed(t *testing.T) {
	t.Parallel()

	tools := toolStream(t)
	tools.stream.send(t, readyWith(toolEvent(1, tools.folder,
		agyStatus("error", "", "Request failed")),
	))

	rows := waitForTools(t, tools.loop, "antigravity/idle/nil/Request failed")
	if !rows[0].Failed {
		t.Error("failed = false, want true")
	}
}

// A Claude session read before it quit still claims its terminal until the next read.
func TestAToolInTheTerminalOfAQuitClaudeSessionIsListed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		inReady bool
	}{
		{"in a status", false},
		{"in ready", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			folder := ""
			stream, loop := streamWorld(t, func(w *world) {
				w.rexAt(30, "s1", "")
				w.procs = append(w.procs, strconv.Itoa(agyPID)+" 1 agy")
				folder = w.folder("demo", "acme/widgets")
			}, newRexTerm(nil, idleBox))
			listening(t, loop)
			waitUntil(t, "the stream started", stream.live)

			agy := termapp.Event{
				Kind: termapp.EventStatus, Block: rexBlockOf(30),
				Status: agyStatus("working", "", ""), Folder: folder, Terminals: nil,
			}

			if tt.inReady {
				stream.send(t, readyWith(agy))
			} else {
				stream.send(t, eventOf(termapp.EventReady))
				stream.send(t, agy)
			}

			waitForTools(t, loop, "antigravity/busy/nil/")
		})
	}
}

func TestOpenToolChecksVisibilityAndCurrentOwner(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name  string
		block int
		owner int
		code  int
	}{
		{"visible", 1, agyPID, http.StatusOK},
		{"hidden", 2, agyPID, http.StatusNotFound},
		{"changed", 1, agyPID + 1, http.StatusConflict},
		{"unknown", 3, agyPID, http.StatusNotFound},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			fake := newWorld(t)
			fake.procs = append(fake.procs, strconv.Itoa(agyPID)+" 1 agy")
			stream := newFollower()
			fake.follow = stream.follow
			status := toolStatus("antigravity", "idle", "", "", row.owner, "agy")
			fake.rex = newRexTerm(status, "").ops()
			focused := ""
			fake.rex.Focus = func(_ context.Context, at termapp.Terminal) run.Result {
				focused = at.Pane

				return done("selected")
			}

			shown := fake.folder("demo", "acme/widgets")
			hidden := fake.folder("secret", "acme/hidden")
			loop := start(t, fake)
			listening(t, loop)
			waitUntil(t, "the stream started", stream.live)
			stream.send(t, readyWith(toolEvent(1, shown, agyStatus("idle", "", "")),
				toolEvent(2, hidden, agyStatus("idle", "", ""))))
			waitForTools(t, loop, "antigravity/idle/nil/")

			reply := loop.OpenTool(t.Context(), toolBlockOf(row.block), "antigravity")
			if reply.Code != row.code {
				t.Errorf("code = %d, want %d", reply.Code, row.code)
			}

			want := ""
			if row.code == http.StatusOK {
				want = toolBlockOf(row.block)
			}

			if focused != want {
				t.Errorf("focused %q, want %q", focused, want)
			}
		})
	}
}
