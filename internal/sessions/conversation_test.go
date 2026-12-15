package sessions_test

import (
	"strings"
	"testing"
	"time"
)

func TestTheConversationIsServedAfterTheMessageThePageHolds(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	folder := fake.folder("chat", "")
	fake.procs = append(fake.procs, "60 1 claude")
	fake.register("60.json", map[string]any{"pid": 60, "sessionId": "s-60", "cwd": folder})
	fake.transcript(strings.ReplaceAll(folder, "/", "-"), "s-60",
		line("user", stamp(time.Minute), `,"message":{"content":"first"}`),
		line("user", stamp(time.Second), `,"message":{"content":"second"}`))

	loop := start(t, fake)
	_, _ = read(t, loop)

	for _, row := range []struct {
		name, pid string
		after     int
		found     bool
		want      string
	}{
		{"everything", "60", -1, true, `"from":0,"first":0,"messages":[{"role":"user"`},
		{"the rest", "60", 0, true, `"from":1,"first":0,"messages":[{"role":"user"`},
		{"nothing new", "60", 1, true, `"from":2,"first":0,"messages":[]`},
		{"no such session", "61", -1, false, ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()

			got, found, err := loop.Conversation(t.Context(), row.pid, row.after)
			if err != nil {
				t.Fatal(err)
			}

			if found != row.found {
				t.Fatalf("found = %v, want %v", found, row.found)
			}

			if !strings.Contains(string(got), row.want) {
				t.Errorf("conversation = %s, want it to hold %s", got, row.want)
			}
		})
	}
}
