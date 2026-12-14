package snapshot_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/transcript"
)

func TestTheLeadPageCarriesTheConversation(t *testing.T) {
	t.Parallel()

	lead := transcript.NewLeadState(0)

	line, err := js.Parse([]byte(`{"type":"user","message":{"content":"fix the login"}}`))
	if err != nil {
		t.Fatal(err)
	}

	lead.Feed(line)

	parts := snapshot.Parts{Lead: lead, Agents: nil}
	opts := snapshot.AgentOpts{ToolCallLimit: 5, Ended: false, EndedAt: nil, Name: nil, Status: nil}

	page, found := snapshot.BuildAgent(parts, "lead", 0, opts)
	if !found {
		t.Fatal("no lead page")
	}

	if page.Conversation == nil {
		t.Fatal("the lead page has no conversation")
	}

	got := string(js.Marshal(page.Conversation))
	want := `{"messages":[{"role":"user","at":0,"text":"fix the login"}],"earlier":false}`

	if got != want {
		t.Errorf("conversation = %s, want %s", got, want)
	}
}
