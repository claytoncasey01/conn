package sessionarg_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/sessionarg"
)

const sessionID = "0f8fad5b-d9cb-469f-a165-70867728950e"

// resumeCommand is the command that resumes id under name.
func resumeCommand(id string, name *string) (string, error) {
	args, err := sessionarg.ResumeArgs(id, name)
	if err != nil {
		return "", fmt.Errorf("the resume arguments: %w", err)
	}

	return sessionarg.ResumeCommand(args), nil
}

func TestResumeCommand(t *testing.T) {
	t.Parallel()

	safe := regexp.MustCompile(
		`^claude --resume ` + sessionID + ` --name [A-Za-z0-9_][A-Za-z0-9._-]*$`)

	tests := []struct {
		name *string
		want string
	}{
		{new("PROJ-1893"), "claude --resume " + sessionID + " --name PROJ-1893"},
		{nil, "claude --resume " + sessionID},
		{new("a; rm -rf ~"), "claude --resume " + sessionID + " --name a-rm-rf"},
		{new("$(whoami)"), "claude --resume " + sessionID + " --name whoami"},
		{new(""), "claude --resume " + sessionID + " --name 0f8fad5b"},
		{new("\u65e5\u672c\u8a9e"), "claude --resume " + sessionID + " --name 0f8fad5b"},
		{new("---"), "claude --resume " + sessionID + " --name 0f8fad5b"},
	}

	for _, tt := range tests {
		got, err := resumeCommand(sessionID, tt.name)
		if err != nil {
			t.Fatal(err)
		}

		if got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}

	for _, hostile := range []string{
		"`id`", "x\nrm -rf /", "it's", `say "hi"`, "-rf", "--dangerously-skip-permissions",
		"a && b", "a|b", "../../etc", ".hidden", "a b",
	} {
		got, _ := resumeCommand(sessionID, &hostile)
		if !safe.MatchString(got) {
			t.Errorf("%q -> %q", hostile, got)
		}
	}

	long, _ := resumeCommand(sessionID, new(strings.Repeat("a", 500)))
	if len(long) >= 150 {
		t.Errorf("a long name was not capped: %d", len(long))
	}

	for _, bad := range []string{
		"", "../x", "abc", sessionID + ";ls", sessionID + "\n", " " + sessionID,
		sessionID + "-extra",
	} {
		_, err := resumeCommand(bad, new("n"))
		if err == nil {
			t.Errorf("%q was taken as a session id", bad)
		}
	}
}
