package run_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	testMaxLineBytes   = 16
	testMaxStderrBytes = 8
)

func TestLines(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("z", testMaxLineBytes+1)

	tests := []struct {
		name       string
		program    string
		args       []string
		wantLines  []string
		wantCode   int
		wantStderr string
		wantSpawn  string
	}{
		{
			name: "lines", program: "sh", args: []string{"-c", `printf 'a\nb\n'`},
			wantLines: []string{"a", "b"},
		},
		{
			name: "a last line without a newline", program: "sh",
			args: []string{"-c", `printf 'a\nb'`}, wantLines: []string{"a", "b"},
		},
		{
			name: "an over-long line is skipped", program: "sh",
			args:      []string{"-c", `printf 'x\n` + long + `\ny\n'`},
			wantLines: []string{"x", "y"},
		},
		{
			name: "a line exactly at the limit", program: "sh",
			args:      []string{"-c", `printf '` + long[1:] + `\n'`},
			wantLines: []string{long[1:]},
		},
		{
			name: "an exit code with stderr", program: "sh",
			args:      []string{"-c", "echo oops >&2; exit 4"},
			wantLines: []string{}, wantCode: 4, wantStderr: "oops\n",
		},
		{
			name: "stderr is cut", program: "sh",
			args:      []string{"-c", "echo 0123456789 >&2"},
			wantLines: []string{}, wantStderr: "01234567",
		},
		{
			name: "not found", program: "nosuchbin-x",
			wantLines: []string{}, wantCode: -1, wantSpawn: "ENOENT",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lines := []string{}
			got := run.Lines(t.Context(), tt.program, tt.args, run.LinesOpts{
				MaxLineBytes: testMaxLineBytes, MaxStderrBytes: testMaxStderrBytes,
			}, func(line []byte) { lines = append(lines, string(line)) })

			if !slices.Equal(lines, tt.wantLines) {
				t.Errorf("lines = %q, want %q", lines, tt.wantLines)
			}

			if got.Code != tt.wantCode {
				t.Errorf("code = %d, want %d", got.Code, tt.wantCode)
			}

			if got.Stderr != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", got.Stderr, tt.wantStderr)
			}

			if got.Spawn != tt.wantSpawn {
				t.Errorf("spawn = %q, want %q", got.Spawn, tt.wantSpawn)
			}
		})
	}
}

func TestLinesStopsWithItsContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := time.Now()
	opts := run.LinesOpts{MaxLineBytes: testMaxLineBytes, MaxStderrBytes: testMaxStderrBytes}

	got := run.Lines(ctx, "sh", []string{"-c", "echo a; sleep 30"}, opts, func([]byte) {
		cancel()
	})

	if took := time.Since(started); took > testtime.Scaled(5*time.Second) {
		t.Errorf("Lines returned after %v", took)
	}

	if got.Err == nil {
		t.Error("a stopped run has no error")
	}
}
