package cmux_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/claytoncasey01/conn/internal/cmux"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// recorder is a cmux runner that keeps the arguments it was given and answers with a fixed
// result.
type recorder struct {
	mu     sync.Mutex
	called [][]string
	result run.Result
}

func (r *recorder) call(_ context.Context, args []string) run.Result {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.called = append(r.called, args)

	return r.result
}

// opCall is one call of an op, with the terminal it is aimed at.
type opCall func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result

func pasting(text string) opCall {
	return func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
		return ops.Paste(ctx, terminal, text)
	}
}

func typing(text string) opCall {
	return func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
		return ops.Type(ctx, terminal, text)
	}
}

func reading(lines int) opCall {
	return func(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
		return ops.Read(ctx, terminal, lines)
	}
}

func pressingEnter(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
	return ops.Enter(ctx, terminal)
}

func focusing(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
	return ops.Focus(ctx, terminal)
}

func closing(ctx context.Context, ops termapp.Ops, terminal termapp.Terminal) run.Result {
	return ops.Close(ctx, terminal)
}

func TestOpsArgv(t *testing.T) {
	t.Parallel()

	terminal := termapp.Terminal{App: termapp.Cmux, Group: "W", Pane: "S"}
	surface := []string{"--workspace", "W", "--surface", "S"}

	tests := []struct {
		name string
		do   opCall
		want []string
	}{
		{
			"paste", pasting("hi"),
			slices.Concat([]string{"send"}, surface, []string{"--paste", "--", "hi"}),
		},
		{
			"paste of a text led by dashes", pasting("--x"),
			slices.Concat([]string{"send"}, surface, []string{"--paste", "--", "--x"}),
		},
		{"type", typing("2"), slices.Concat([]string{"send"}, surface, []string{"--", "2"})},
		{"enter", pressingEnter, slices.Concat([]string{"send-key"}, surface, []string{"enter"})},
		{
			"read", reading(40),
			slices.Concat([]string{"read-screen"}, surface, []string{"--lines", "40"}),
		},
		{"focus", focusing, []string{"workspace", "select", "W"}},
		{"close", closing, []string{"workspace", "close", "W", "--force"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			recording := &recorder{mu: sync.Mutex{}, called: nil, result: run.Result{
				Stdout: "out", Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false,
				Signal: "", Overflowed: "", OutputLeftOpen: false,
			}}

			got := tt.do(t.Context(), cmux.OpsWith(recording.call), terminal)

			if len(recording.called) != 1 {
				t.Fatalf("calls %q", recording.called)
			}

			if !slices.Equal(recording.called[0], tt.want) {
				t.Errorf("argv %q, want %q", recording.called[0], tt.want)
			}

			if got.Stdout != "out" {
				t.Errorf("the runner's result was not returned: %+v", got)
			}
		})
	}
}

// TestOpsRunTheProgram: Ops(bin) runs bin itself, so a missing program is a failed result and
// not a panic.
func TestOpsRunTheProgram(t *testing.T) {
	t.Parallel()

	terminal := termapp.Terminal{App: termapp.Cmux, Group: "W", Pane: "S"}

	tests := []struct {
		name    string
		bin     string
		wantErr bool
	}{
		{"a program that succeeds", "/usr/bin/true", false},
		{"a program that fails", "/usr/bin/false", true},
		{"a missing program", "/nonexistent/cmux", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := cmux.Ops(tt.bin).Enter(t.Context(), terminal)
			if (got.Err != nil) != tt.wantErr {
				t.Errorf("Err = %v", got.Err)
			}
		})
	}
}
