package rex_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/claytoncasey01/conn/internal/rex"
)

const (
	serverRex = "/home/Library/Application Support/com.superlogical.rex/RexServer/Versions/" +
		"Current/Rex Server.app/Contents/MacOS/rex"
	appRex = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"
)

func TestInstalledIsWhereRexKeepsItsProgram(t *testing.T) {
	t.Parallel()

	got := rex.Installed("/home")

	want := []string{serverRex, appRex}
	if len(got) != len(want) {
		t.Fatalf("Installed = %q, want %q", got, want)
	}

	for index := range want {
		if got[index] != want[index] {
			t.Errorf("Installed[%d] = %q, want %q", index, got[index], want[index])
		}
	}
}

func TestInstalledWithNoHomeIsTheAppsCopyAlone(t *testing.T) {
	t.Parallel()

	got := rex.Installed("")
	if len(got) != 1 || got[0] != appRex {
		t.Errorf("Installed = %q, want only %q", got, appRex)
	}
}

func TestLocate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		program    string
		onPath     bool
		executable []string
		want       string
		wantErr    error
	}{
		{"a path is run as given", "/opt/rex", false, nil, "/opt/rex", nil},
		{"a name on PATH", "rex", true, []string{serverRex}, "/usr/local/bin/rex", nil},
		{"Rex's server copy", "rex", false, []string{serverRex, appRex}, serverRex, nil},
		{"the app's copy", "rex", false, []string{appRex}, appRex, nil},
		{"nowhere", "rex", false, nil, "", rex.ErrNoProgram},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lookPath := func(name string) (string, error) {
				if tt.onPath {
					return filepath.Join("/usr/local/bin", name), nil
				}

				return "", exec.ErrNotFound
			}

			executable := func(path string) bool { return slices.Contains(tt.executable, path) }

			program := rex.Program{Name: tt.program, Installed: []string{serverRex, appRex}}

			got, err := rex.Locate(program, lookPath, executable)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("Locate = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCommandSaysWhenRexIsNowhere(t *testing.T) {
	t.Parallel()

	program := rex.Program{Name: "conn-test-no-such-rex", Installed: []string{"/nonexistent/rex"}}

	got := rex.Command(program)(t.Context(), nil, "")
	if !errors.Is(got.Err, rex.ErrNoProgram) {
		t.Errorf("Err = %v, want %v", got.Err, rex.ErrNoProgram)
	}
}

func TestTheEventStreamSaysWhenRexIsNowhere(t *testing.T) {
	t.Parallel()

	program := rex.Program{Name: "conn-test-no-such-rex", Installed: []string{"/nonexistent/rex"}}

	got := rex.StreamCommand(program)(t.Context(), nil, func([]byte) {})
	if !errors.Is(got.Err, rex.ErrNoProgram) {
		t.Errorf("Err = %v, want %v", got.Err, rex.ErrNoProgram)
	}
}
