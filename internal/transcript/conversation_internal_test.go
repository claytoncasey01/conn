package transcript

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/js"
)

func TestConversationKeepsOnlyVisibleTextInOrder(t *testing.T) {
	t.Parallel()

	lead := NewLeadState(0)

	for _, raw := range []string{
		`{"type":"user","message":{"content":"first"}}`,
		`{"type":"user","isMeta":true,"message":{"content":"hidden"}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[` +
			`{"type":"text","text":"hidden"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","text":"hidden"},` +
			`{"type":"text","text":"one\ntwo"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"hidden"}]}}`,
		`{"type":"user","isCompactSummary":true,"message":{"content":"This session is continued"}}`,
		`{"type":"user","message":{"content":[` +
			`{"type":"text","text":"[Request interrupted by user]"}]}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"second"}]}}`,
	} {
		line, err := js.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}

		lead.Feed(line)
	}

	want := `{"messages":[{"role":"user","at":0,"text":"first"},` +
		`{"role":"assistant","at":0,"text":"one\ntwo"},` +
		`{"role":"user","at":0,"text":"second"}],"earlier":false}`
	if got := string(js.Marshal(lead.Conversation)); got != want {
		t.Fatalf("conversation = %s, want %s", got, want)
	}
}

func TestConversationLimits(t *testing.T) {
	t.Parallel()

	for _, row := range []struct {
		name, text string
		count      int
	}{
		{"count", "a", maxMessages},
		{"bytes", strings.Repeat("🙂", maxMessageBytes), maxConversationBytes / maxMessageBytes},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			var conversation Conversation
			for index := range row.count + 1 {
				conversation.add(typeUser, row.text, float64(index))
			}

			if got := len(conversation.Messages); got != row.count {
				t.Fatalf("kept %d messages, want %d", got, row.count)
			}

			if !conversation.Earlier {
				t.Error("missing truncation marker")
			}

			first := conversation.Messages[0]
			if first.At != 1 {
				t.Errorf("first timestamp = %v, want 1", first.At)
			}

			if !utf8.ValidString(first.Text) {
				t.Error("split a character")
			}

			if len(first.Text) > maxMessageBytes {
				t.Error("message too long")
			}
		})
	}
}

func TestConversationAfterANumber(t *testing.T) {
	t.Parallel()

	var short Conversation
	for index := range 3 {
		short.add(typeUser, "short", float64(index))
	}

	var empty, long Conversation
	for index := range maxMessages + 2 {
		long.add(typeUser, "long", float64(index))
	}

	for _, row := range []struct {
		name                  string
		conversation          *Conversation
		after                 int
		from, first, messages int
	}{
		{"nothing recorded", &empty, -1, 0, 0, 0},
		{"nothing held", &short, -1, 0, 0, 3},
		{"some held", &short, 0, 1, 0, 2},
		{"all held", &short, 2, 3, 0, 0},
		{"ahead of the transcript", &short, 7, 0, 0, 3},
		{"behind what is kept", &long, 0, 2, 2, maxMessages},
		{"within what is kept", &long, maxMessages, maxMessages + 1, 2, 1},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			update := row.conversation.After(row.after)
			if update.From != row.from {
				t.Errorf("from = %d, want %d", update.From, row.from)
			}

			if update.First != row.first {
				t.Errorf("first = %d, want %d", update.First, row.first)
			}

			if len(update.Messages) != row.messages {
				t.Errorf("%d messages, want %d", len(update.Messages), row.messages)
			}

			if update.Messages == nil {
				t.Error("messages would be null")
			}
		})
	}
}

const updatesGolden = "../../testdata/answers/sessions/conversation.json"

func TestTheUpdatesThePageReadsAreGolden(t *testing.T) {
	t.Parallel()

	var conversation Conversation

	conversation.add(typeUser, "fix the login", 1_793_700_000_000)
	conversation.add(typeAssistant, "Done: **login** works.", 1_793_700_005_000)

	got, err := json.MarshalIndent(map[string]Update{
		"everything": conversation.After(-1),
		"rest":       conversation.After(0),
		"nothingNew": conversation.After(1),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	got = append(got, '\n')

	if os.Getenv("CONN_UPDATE_GOLDEN") == "1" {
		err = os.WriteFile(updatesGolden, got, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(updatesGolden)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(want) {
		t.Errorf("the updates are\n%s\nwant\n%s", got, want)
	}
}
