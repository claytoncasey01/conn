package reviews_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/reviews"
)

func TestThePromptIsWrittenOnlyIntoAConnFolderOfOurOwn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		make func(t *testing.T, conn, elsewhere string)
		says string
	}{
		{"a link to another folder", func(t *testing.T, conn, elsewhere string) {
			t.Helper()

			err := os.Symlink(elsewhere, conn)
			if err != nil {
				t.Fatal(err)
			}
		}, "is a link"},
		{"a file", func(t *testing.T, conn, _ string) {
			t.Helper()

			err := os.WriteFile(conn, []byte("x"), 0o600)
			if err != nil {
				t.Fatal(err)
			}
		}, "not a directory"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			worktree, elsewhere := t.TempDir(), t.TempDir()
			conn := filepath.Join(worktree, ".conn")
			tt.make(t, conn, elsewhere)

			err := reviews.WriteLaunchFile(filepath.Join(conn, "prompt.md"), "the prompt", false)
			if err == nil {
				t.Fatal("the prompt was written")
			}

			if !strings.Contains(err.Error(), tt.says) {
				t.Errorf("error %q does not say %q", err, tt.says)
			}

			_, err = os.Stat(filepath.Join(elsewhere, "prompt.md"))
			if err == nil {
				t.Error("the prompt was written where the link points")
			}
		})
	}

	worktree := t.TempDir()

	err := reviews.WriteLaunchFile(filepath.Join(worktree, ".conn", "prompt.md"), "p", false)
	if err != nil {
		t.Fatalf("a folder of our own: %v", err)
	}
}

func TestAMissingConnFolderHasNoStaleDraftToRemove(t *testing.T) {
	t.Parallel()

	err := reviews.UnlinkInOwnFolder(filepath.Join(t.TempDir(), ".conn"), reviews.DraftFile)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v is not fs.ErrNotExist", err)
	}
}
