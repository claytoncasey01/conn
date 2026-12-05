package cmux_test

import (
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/cmux"
)

// TestNoLineToPasteHoldsAControlCharacter: when cmux fails for a folder or a command holding a
// control character, there is no line to paste: a line editor would act on it before any quote
// is read.
func TestNoLineToPasteHoldsAControlCharacter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, cwd string
		args      []string
	}{
		{"Ctrl-U in the folder", "/tmp/a\x15touch pwned", []string{"claude"}},
		{"a newline in the folder", "/tmp/a\nb", []string{"claude"}},
		{"an escape in the command", "/tmp", []string{"claude", "\x1b[A"}},
		{"a bidi control in the folder", "/tmp/a\u202eb", []string{"claude"}},
		{"a letter beyond ASCII in the folder", "/tmp/x\u0112touch pwned;#", []string{"claude"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			failed := cmux.Open("/usr/bin/false")(t.Context(), "n", tt.cwd, tt.args)
			if failed.OK {
				t.Fatal("false succeeded")
			}

			if failed.ManualCommand != "" {
				t.Errorf("a line to paste: %q", failed.ManualCommand)
			}

			// Whether cmux was refused the command or failed, the reason names the rule.
			if !strings.Contains(failed.Error, "printable ASCII") {
				t.Errorf("error %q", failed.Error)
			}
		})
	}
}
