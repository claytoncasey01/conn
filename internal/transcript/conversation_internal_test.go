package transcript

import (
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
