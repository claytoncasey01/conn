package rex_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	sessionID = "session:00000000-0000-4000-8000-000000000001"
	blockID   = "block:00000000-0000-4000-8000-000000000011"
)

// reply is a reply under test: the text given, or the fixture of that name when text is empty.
func reply(t *testing.T, text, fixtureName string) []byte {
	t.Helper()

	if fixtureName == "" {
		return []byte(text)
	}

	data, err := os.ReadFile(filepath.Join("testdata", fixtureName))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", fixtureName, err)
	}

	return data
}

func TestParseFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		fixture   string
		wantID    int
		wantTotal int
		wantErr   error
	}{
		{"the captured reply", "", "format.json", 1, 124907, nil},
		{"an empty text", `{"content":"","id":0,"total":0}`, "", 0, 0, nil},
		{"a whole text, for ParseFormatWhole", "", "format_whole.json", 0, 0, rex.ErrShape},
		{"an empty screen, for ParseFormatWhole", "", "format_empty.json", 0, 0, rex.ErrShape},
		{"not JSON", `{"id":`, "", 0, 0, rex.ErrShape},
		{"not an object", `[1,2]`, "", 0, 0, rex.ErrShape},
		{"no id", `{"content":"l","total":5}`, "", 0, 0, rex.ErrShape},
		{"no total", `{"content":"l","id":2}`, "", 0, 0, rex.ErrShape},
		{"an id that is text", `{"id":"2","total":5}`, "", 0, 0, rex.ErrShape},
		{"a total that is text", `{"id":2,"total":"5"}`, "", 0, 0, rex.ErrShape},
		{"a total with a fraction", `{"id":2,"total":5.5}`, "", 0, 0, rex.ErrShape},
		{"a negative total", `{"id":2,"total":-1}`, "", 0, 0, rex.ErrShape},
		{"a negative id", `{"id":-2,"total":1}`, "", 0, 0, rex.ErrShape},
		{"a total too large to count", `{"id":2,"total":1e300}`, "", 0, 0, rex.ErrShape},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			gotID, gotTotal, err := rex.ParseFormat(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if gotID != tt.wantID {
				t.Errorf("id = %d, want %d", gotID, tt.wantID)
			}

			if gotTotal != tt.wantTotal {
				t.Errorf("total = %d, want %d", gotTotal, tt.wantTotal)
			}
		})
	}
}

func TestParseBlob(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		raw        string
		fixture    string
		wantPrefix string
		wantEOF    bool
		wantErr    error
	}{
		{"a piece in the middle", "", "blob_read_mid.json", "adding padding", false, nil},
		{"the last piece", "", "blob_read_eof.json", " padding p", true, nil},
		{"an empty last piece", `{"id":1,"data":"","total":3,"eof":true}`, "", "", true, nil},
		{"not JSON", `nope`, "", "", false, rex.ErrShape},
		{"not an object", `"data"`, "", "", false, rex.ErrShape},
		{"no data", `{"id":1,"eof":true}`, "", "", false, rex.ErrShape},
		{"no eof", `{"id":1,"data":"x"}`, "", "", false, rex.ErrShape},
		{"data that is a number", `{"data":5,"eof":true}`, "", "", false, rex.ErrShape},
		{"eof that is text", `{"data":"x","eof":"true"}`, "", "", false, rex.ErrShape},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, eof, err := rex.ParseBlob(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if !strings.HasPrefix(data, tt.wantPrefix) {
				t.Errorf("data = %q, want it to start with %q", data, tt.wantPrefix)
			}

			if eof != tt.wantEOF {
				t.Errorf("eof = %v, want %v", eof, tt.wantEOF)
			}
		})
	}
}

func TestParseBlobDecodesEscapes(t *testing.T) {
	t.Parallel()

	data, _, err := rex.ParseBlob([]byte(`{"data":"café\nok","eof":true}`))
	if err != nil {
		t.Fatalf("error = %v, want nil", err)
	}

	if data != "café\nok" {
		t.Errorf("data = %q, want the decoded text", data)
	}
}

func TestTailLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    string
		cut     bool
		lines   int
		want    string
		wantErr error
	}{
		{"the last line of a cut one", "ne 9\nline 10\nline 11\n", true, 1, "line 11", nil},
		{"the last two lines", "ne 9\nline 10\nline 11\n", true, 2, "line 10\nline 11", nil},
		{"a text without a last newline", "ne 9\nline 10\nline 11", true, 1, "line 11", nil},
		{"fewer lines than asked", "ne 9\nline 10\nline 11\n", true, 5, "line 10\nline 11", nil},
		{"a first line cut inside a letter", "\xa9\nok\n", true, 1, "ok", nil},
		{"a blank line is a line", "x\na\n\nb\n", true, 2, "\nb", nil},
		{"no newline at all", "cut", true, 3, "", nil},
		{"nothing", "", true, 3, "", nil},
		{"bytes that are not text", "\nx\xff\n", true, 1, "", rex.ErrNotText},
		{"bad bytes in a kept line", "cut\nx\xff\nok\n", true, 2, "", rex.ErrNotText},
		{"bad bytes in a dropped line", "cut\nx\xff\nok\n", true, 1, "ok", nil},
		{"a whole first line kept", "line 1\nline 2\n", false, 2, "line 1\nline 2", nil},
		{"a whole single line kept", "only\n", false, 1, "only", nil},
		{"a whole text without a newline", "only", false, 1, "only", nil},
		{"the last line of a whole text", "line 1\nline 2\n", false, 1, "line 2", nil},
		{"a whole text with bad bytes", "a\nx\xff\n", false, 2, "", rex.ErrNotText},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.TailLines(tt.data, tt.cut, tt.lines)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("tail = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTailLinesPanicsOnNoLines(t *testing.T) {
	t.Parallel()

	defer func() {
		if recover() == nil {
			t.Error("TailLines with 0 lines did not panic")
		}
	}()

	_, _ = rex.TailLines("a\nb\n", true, 0)
}

func TestParseSessions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    []rex.Session
		wantErr error
	}{
		{
			"the captured reply", "", "session_list.json",
			[]rex.Session{
				{ID: sessionID, Label: "work"},
				{ID: "session:00000000-0000-4000-8000-000000000002", Label: "conn"},
			},
			nil,
		},
		{"no sessions", `{"sessions":[]}`, "", []rex.Session{}, nil},
		{
			"a session without a label", `{"sessions":[{"session_id":"` + sessionID + `"}]}`, "",
			[]rex.Session{{ID: sessionID, Label: ""}},
			nil,
		},
		{"not JSON", `{`, "", nil, rex.ErrShape},
		{"no sessions field", `{}`, "", nil, rex.ErrShape},
		{"sessions that is an object", `{"sessions":{}}`, "", nil, rex.ErrShape},
		{"a session that is text", `{"sessions":["x"]}`, "", nil, rex.ErrShape},
		{"a session without an id", `{"sessions":[{"label":"a"}]}`, "", nil, rex.ErrShape},
		{
			"an id without the prefix",
			`{"sessions":[{"session_id":"00000000-0000-4000-8000-000000000001"}]}`, "",
			nil, rex.ErrShape,
		},
		{
			"an id of another kind", `{"sessions":[{"session_id":"` + blockID + `"}]}`, "",
			nil, rex.ErrShape,
		},
		{
			"an id that is not a UUID", `{"sessions":[{"session_id":"session:work"}]}`, "",
			nil, rex.ErrShape,
		},
		{
			"a label that is a number",
			`{"sessions":[{"session_id":"` + sessionID + `","label":1}]}`, "", nil, rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseSessions(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("sessions = %v, want %v", got, tt.want)
			}
		})
	}
}

// listOf is a session.list reply holding count sessions.
func listOf(count int) []byte {
	entry := `{"session_id":"` + sessionID + `","label":"a"}`
	entries := strings.TrimSuffix(strings.Repeat(entry+",", count), ",")

	return []byte(`{"sessions":[` + entries + `]}`)
}

func TestParseSessionsLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		count   int
		wantErr error
	}{
		{"at the limit", rex.MaxSessions, nil},
		{"past the limit", rex.MaxSessions + 1, rex.ErrTooMany},
		{"256 sessions, the limit the design states", 256, nil},
		{"257 sessions", 257, rex.ErrTooMany},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := rex.ParseSessions(listOf(tt.count))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// clientsOf is a client.list reply holding count connected local app clients.
func clientsOf(count int) []byte {
	entry := `{"connection_state":"connected","info":{"kind":"app"},` +
		`"principal":{"transport":"unix"}}`
	entries := strings.TrimSuffix(strings.Repeat(entry+",", count), ",")

	return []byte(`{"clients":[` + entries + `]}`)
}

// The clients of client.list's reply the rows build: connected, with what makes each local or
// not.
const (
	localApp = `{"connection_state":"connected","info":{"kind":"app","platform":"macos"},` +
		`"principal":{"kind":"peer","transport":"unix"}}`
	remoteApp = `{"connection_state":"connected","info":{"kind":"app","platform":"macos"},` +
		`"principal":{"kind":"peer","transport":"tcp"}}`
)

// clientsReply is a client.list reply holding clients.
func clientsReply(clients ...string) string {
	return `{"clients":[` + strings.Join(clients, ",") + `]}`
}

func TestParseAppClients(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    int
		wantErr error
	}{
		{"the captured reply", "", "client_list.json", 2, nil},
		{"no clients", `{"clients":[]}`, "", 0, nil},
		{
			"a client that has gone",
			`{"clients":[{"connection_state":"disconnected","info":{"kind":"app"}}]}`, "", 0, nil,
		},
		{"a client without info", `{"clients":[{"connection_state":"connected"}]}`, "", 0, nil},
		{
			"info without a kind",
			`{"clients":[{"connection_state":"connected","info":{"name":"x"}}]}`, "", 0, nil,
		},
		{
			"a command line client",
			`{"clients":[{"connection_state":"connected","info":{"kind":"cli"}}]}`, "", 0, nil,
		},
		{"a local app client", clientsReply(localApp), "", 1, nil},
		{"only a remote app client", clientsReply(remoteApp), "", 0, nil},
		{"a local and a remote app client", clientsReply(remoteApp, localApp), "", 1, nil},
		{
			"an app client that does not say how it connects",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app"}}`), "", 0, nil,
		},
		{
			"an app client with a principal that names no transport",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app"},"principal":{}}`),
			"", 0, nil,
		},
		{
			"a local app client on another platform",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app",` +
				`"platform":"linux"},"principal":{"transport":"unix"}}`),
			"", 0, nil,
		},
		{
			"a local app client that names no platform",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app"},` +
				`"principal":{"transport":"unix"}}`),
			"", 1, nil,
		},
		{"not JSON", `[`, "", 0, rex.ErrShape},
		{"no clients field", `{"sessions":[]}`, "", 0, rex.ErrShape},
		{
			"a principal that is text",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app"},` +
				`"principal":"unix"}`),
			"", 0, rex.ErrShape,
		},
		{
			"a transport that is a number",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app"},` +
				`"principal":{"transport":1}}`),
			"", 0, rex.ErrShape,
		},
		{
			"a platform that is a number",
			clientsReply(`{"connection_state":"connected","info":{"kind":"app","platform":1},` +
				`"principal":{"transport":"unix"}}`),
			"", 0, rex.ErrShape,
		},
		{"clients that is text", `{"clients":"none"}`, "", 0, rex.ErrShape},
		{"a client that is text", `{"clients":["app"]}`, "", 0, rex.ErrShape},
		{"a client without a state", `{"clients":[{"info":{"kind":"app"}}]}`, "", 0, rex.ErrShape},
		{"a state that is a number", `{"clients":[{"connection_state":1}]}`, "", 0, rex.ErrShape},
		{
			"info that is text", `{"clients":[{"connection_state":"connected","info":"app"}]}`,
			"", 0, rex.ErrShape,
		},
		{
			"a kind that is a number",
			`{"clients":[{"connection_state":"connected","info":{"kind":1}}]}`, "", 0,
			rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseAppClients(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("app clients = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseAppClientsLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		count   int
		wantErr error
	}{
		{"at the limit", rex.MaxClients, nil},
		{"past the limit", rex.MaxClients + 1, rex.ErrTooMany},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := rex.ParseAppClients(clientsOf(tt.count))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseBlockSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    string
		wantErr error
	}{
		{
			"the captured reply", "", "block_inspect.json",
			"session:00000000-0000-4000-8000-000000000002", nil,
		},
		{"not JSON", `x`, "", "", rex.ErrShape},
		{"not an object", `null`, "", "", rex.ErrShape},
		{"no session id", `{"block":{}}`, "", "", rex.ErrShape},
		{"a session id that is a number", `{"session_id":3}`, "", "", rex.ErrShape},
		{
			"a session id without the prefix",
			`{"session_id":"00000000-0000-4000-8000-000000000002"}`, "", "", rex.ErrShape,
		},
		{"a block id in its place", `{"session_id":"` + blockID + `"}`, "", "", rex.ErrShape},
		{
			"an upper case UUID",
			`{"session_id":"session:0000000A-0000-4000-8000-00000000000A"}`, "", "", rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseBlockSession(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("session = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPlace(t *testing.T) {
	t.Parallel()

	const (
		goneNote  = "opened in the Rex session conn: the Rex session you picked is gone"
		connID    = "session:00000000-0000-4000-8000-000000000002"
		anotherID = "session:00000000-0000-4000-8000-000000000003"
	)

	work := rex.Session{ID: sessionID, Label: "work"}
	conn := rex.Session{ID: connID, Label: rex.ConnLabel}
	twin := rex.Session{ID: anotherID, Label: rex.ConnLabel}
	inConn := rex.Placement{SessionID: connID, Create: false, Note: ""}
	create := rex.Placement{SessionID: "", Create: true, Note: ""}

	tests := []struct {
		name      string
		placement string
		picked    string
		sessions  []rex.Session
		want      rex.Placement
	}{
		{"conn with a conn session", "conn", "", []rex.Session{work, conn}, inConn},
		{
			"conn with two conn sessions", "conn", "",
			[]rex.Session{twin, conn},
			rex.Placement{SessionID: anotherID, Create: false, Note: ""},
		},
		{"conn without one", "conn", "", []rex.Session{work}, create},
		{"conn with no sessions", "conn", "", nil, create},
		{"conn ignores a picked id", "conn", sessionID, []rex.Session{work, conn}, inConn},
		{
			"session with the picked one there", "session", sessionID,
			[]rex.Session{work, conn},
			rex.Placement{SessionID: sessionID, Create: false, Note: ""},
		},
		{
			"session with the picked one gone", "session", "session:gone",
			[]rex.Session{work, conn},
			rex.Placement{SessionID: connID, Create: false, Note: goneNote},
		},
		{
			"session gone and no conn", "session", "session:gone",
			[]rex.Session{work},
			rex.Placement{SessionID: "", Create: true, Note: goneNote},
		},
		{
			"session with nothing picked", "session", "",
			[]rex.Session{work, conn},
			rex.Placement{SessionID: connID, Create: false, Note: goneNote},
		},
		{
			"session with nothing picked and no conn", "session", "",
			[]rex.Session{work},
			rex.Placement{SessionID: "", Create: true, Note: goneNote},
		},
		{"an unknown setting is conn", "elsewhere", sessionID, []rex.Session{work, conn}, inConn},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := rex.Place(tt.placement, tt.picked, tt.sessions)
			if got != tt.want {
				t.Errorf("placement = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestParseFormatWhole: a text that fits in the format call's reply comes in it, with eof and no
// id to read it from; a reply without eof is read by ParseFormat.
func TestParseFormatWhole(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		raw       string
		fixture   string
		want      string
		wantWhole bool
		wantErr   error
	}{
		{"an empty screen", "", "format_empty.json", "", true, nil},
		{"a text that fits", "", "format_whole.json", "x", true, nil},
		{"a text to read by blob_read", "", "format.json", "", false, nil},
		{"eof false", `{"content":"l","id":1,"total":5,"eof":false}`, "", "", false, nil},
		{"not JSON", `{"eof":`, "", "", false, rex.ErrShape},
		{"not an object", `true`, "", "", false, rex.ErrShape},
		{"eof that is text", `{"content":"","eof":"true"}`, "", "", false, rex.ErrShape},
		{"eof with no content", `{"eof":true}`, "", "", false, rex.ErrShape},
		{"content that is a number", `{"content":1,"eof":true}`, "", "", false, rex.ErrShape},
		{
			"a total in raw bytes, not characters", `{"content":"é\n","total":3,"eof":true}`, "",
			"é\n", true, nil,
		},
		{
			"a total longer than the content", `{"content":"x","total":2,"eof":true}`, "", "",
			false, rex.ErrShape,
		},
		{
			"a total shorter than the content", `{"content":"xy","total":1,"eof":true}`, "", "",
			false, rex.ErrShape,
		},
		{
			"a total that is text", `{"content":"x","total":"1","eof":true}`, "", "", false,
			rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, whole, err := rex.ParseFormatWhole(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if whole != tt.wantWhole {
				t.Errorf("whole = %t, want %t", whole, tt.wantWhole)
			}

			if got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    string
		wantErr error
	}{
		{
			"the captured reply", "", "new.json",
			"session:00000000-0000-4000-8000-000000000003", nil,
		},
		{"not JSON", `{`, "", "", rex.ErrShape},
		{"no session id", `{"initial_windows":[]}`, "", "", rex.ErrShape},
		{"a block id in its place", `{"session_id":"` + blockID + `"}`, "", "", rex.ErrShape},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseNew(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("session = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseNewTab(t *testing.T) {
	t.Parallel()

	window := func(blocks string) string {
		return `{"session_id":"session:00000000-0000-4000-8000-000000000003",` +
			`"initial_windows":[{"window_id":"window:00000000-0000-4000-8000-000000000023",` +
			`"block_ids":` + blocks + `}]}`
	}

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    string
		wantErr error
	}{
		{"the captured reply", "", "new.json", "block:00000000-0000-4000-8000-000000000013", nil},
		{"not JSON", `{`, "", "", rex.ErrShape},
		{
			"no windows", `{"session_id":"session:00000000-0000-4000-8000-000000000003"}`, "", "",
			rex.ErrShape,
		},
		{"an empty list of windows", `{"initial_windows":[]}`, "", "", rex.ErrShape},
		{"a window that is not an object", `{"initial_windows":[3]}`, "", "", rex.ErrShape},
		{"no blocks", window(`[]`), "", "", rex.ErrShape},
		{"a block that is not text", window(`[7]`), "", "", rex.ErrShape},
		{"a session id in its place", window(`["` + sessionID + `"]`), "", "", rex.ErrShape},
		{
			"an id in capitals", window(`["block:00000000-0000-4000-8000-00000000001A"]`), "", "",
			rex.ErrShape,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseNewTab(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("tab = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestAnIdTheSettingsTakeIsAnIdRexReads: the settings and this package each hold what a Rex
// session's id looks like, so a session the person picked in Settings is one Place can find.
func TestAnIdTheSettingsTakeIsAnIdRexReads(t *testing.T) {
	t.Parallel()

	ids := []string{
		sessionID,
		"session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d",
		"session:0B1F2C3D-4E5F-4A6B-8C7D-9E0F1A2B3C4D",
		"session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4",
		"session:0b1f2c3d4e5f4a6b8c7d9e0f1a2b3c4d",
		"block:00000000-0000-4000-8000-000000000011",
		"00000000-0000-4000-8000-000000000001",
		"personal",
	}

	for _, identifier := range ids {
		t.Run(identifier, func(t *testing.T) {
			t.Parallel()

			body, err := js.Parse([]byte(`{"rexSession":"` + identifier + `"}`))
			if err != nil {
				t.Fatal(err)
			}

			kept := settings.ValidateSection(settings.SectionSessions, body).OK

			_, err = rex.ParseNew([]byte(`{"session_id":"` + identifier + `"}`))
			if read := err == nil; read != kept {
				t.Errorf("settings keep it: %v, rex reads it: %v", kept, read)
			}
		})
	}
}
