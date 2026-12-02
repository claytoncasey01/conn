package historyapi_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/settings"
)

// resumeGolden is what a resume answers, case by case, as the page reads it:
// src/lib/entryAction.test.ts reads the same file.
const resumeGolden = "../../testdata/answers/history/resume.json"

// resumeNote is what the terminal app says of a session that opened somewhere other than the
// setting asked.
const resumeNote = "opened in the Rex session conn: the Rex session you picked is gone"

// resumeAnswer is one answer: its status and its body.
type resumeAnswer struct {
	Status int `json:"status"`
	Body   any `json:"body"`
}

func TestTheResumeAnswersThePageReadsAreGolden(t *testing.T) {
	t.Parallel()

	opened := map[string]launch.Opened{
		"opened":     {OK: true, Where: settings.WhereTerminal},
		"openedNote": {OK: true, Where: settings.WhereTerminal, Note: resumeNote},
		"command": {
			OK: false, Where: settings.WhereCommand, Error: "run this",
			ManualCommand: "cd /w && claude --resume " + resumedID,
		},
	}
	cases := map[string]resumeAnswer{}

	for name, answer := range opened {
		rig := newResumeRig(t, realTemp(t), "a session", false)
		rig.opened = answer
		reply := rig.resume(t)
		cases[name] = resumeAnswer{Status: reply.Code, Body: reply.Body}
	}

	got, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	got = append(got, '\n')

	if os.Getenv("CONN_UPDATE_GOLDEN") == "1" {
		err = os.WriteFile(resumeGolden, got, 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(resumeGolden)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(want) {
		t.Errorf("the answers are\n%s\nwant\n%s", got, want)
	}
}
