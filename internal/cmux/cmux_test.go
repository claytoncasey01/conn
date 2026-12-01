package cmux_test

import (
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/cmux"
)

// claudeContinue is the program and arguments the tests open.
func claudeContinue() []string { return []string{"claude", "--continue"} }

func TestOpenHandsBackTheCommandToPaste(t *testing.T) {
	t.Parallel()

	opened := cmux.Open("/usr/bin/true")(t.Context(), "n", "/tmp", claudeContinue())
	if !opened.OK {
		t.Errorf("true failed: %+v", opened)
	}

	failed := cmux.Open("/usr/bin/false")(t.Context(), "n", "/tmp/it's here", claudeContinue())
	if failed.OK {
		t.Fatal("false succeeded")
	}

	if failed.ManualCommand != `cd '/tmp/it'\''s here' && claude --continue` {
		t.Errorf("manual command %q", failed.ManualCommand)
	}

	if failed.Error == "" {
		t.Error("no error")
	}

	missing := cmux.Open("/nonexistent/cmux")(t.Context(), "n", "/tmp", claudeContinue())
	if missing.OK {
		t.Error("a missing binary succeeded")
	}

	if !strings.Contains(missing.Error, "ENOENT") {
		if !strings.Contains(missing.Error, "nonexistent") {
			t.Errorf("error %q", missing.Error)
		}
	}
}

// TestCmuxIsNotGivenACommandItCannotTypeSafely: cmux types its command into a shell, so a command
// holding a byte other than printable ASCII is not handed to it: nothing is opened, and the
// error says why and where it can still start.
func TestCmuxIsNotGivenACommandItCannotTypeSafely(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"claude", "--name", "\u0112x"}, {"claude", "--name", "a\u2028b"},
	} {
		opened := cmux.Open("/usr/bin/true")(t.Context(), "n", "/tmp", args)
		if opened.OK {
			t.Errorf("%q was handed to cmux", args)
		}

		if !strings.Contains(opened.Error, "printable ASCII") {
			t.Errorf("error %q", opened.Error)
		}

		if opened.ManualCommand != "" {
			t.Errorf("a line to paste: %q", opened.ManualCommand)
		}

		if strings.Contains(opened.Error, "folder") {
			t.Errorf("the error blames a folder, which is not what is checked: %q", opened.Error)
		}
	}
}

// TestCmuxIsHandedAFolderAsAnArgument: the folder goes to cmux as its --cwd argument, not in the
// command it types, so a folder beyond ASCII with a command of printable ASCII opens.
func TestCmuxIsHandedAFolderAsAnArgument(t *testing.T) {
	t.Parallel()

	opened := cmux.Open("/usr/bin/true")(t.Context(), "n", "/tmp/Jos\u00e9", claudeContinue())
	if !opened.OK {
		t.Errorf("not opened: %+v", opened)
	}
}
