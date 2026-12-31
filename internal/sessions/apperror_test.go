package sessions_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessions"
)

func TestAFailedTerminalCommandSaysWhy(t *testing.T) {
	t.Parallel()

	ran := run.Result{
		Stdout: "", Stderr: "", Code: 1, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
	said, late, missing := ran, ran, ran
	said.Stderr = "Error: gone\nmore"
	late.Killed = true
	missing.Spawn = "ENOENT"

	tests := []struct {
		name   string
		result run.Result
		want   string
	}{
		{"what it said first", said, "Error: gone"},
		{"out of time", late, "it did not answer in time"},
		{"no such program", missing, "its command could not be started"},
		{"nothing said", ran, "it failed and said nothing"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := sessions.AppError(tt.result); got != tt.want {
				t.Errorf("AppError() = %q, want %q", got, tt.want)
			}
		})
	}
}
