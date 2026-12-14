package codingtool_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/codingtool"
)

func TestIsListed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		app  string
		want bool
	}{
		{"codex", true},
		{"antigravity", true},
		{"opencode", true},
		{"claude-code", false},
		{"cargo", false},
		{"", false},
		{"Codex", false},
	}

	for _, tt := range tests {
		t.Run(tt.app, func(t *testing.T) {
			t.Parallel()

			if got := codingtool.IsListed(tt.app); got != tt.want {
				t.Errorf("IsListed(%q) = %v, want %v", tt.app, got, tt.want)
			}
		})
	}
}

func TestNameOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		app  string
		want string
	}{
		{"codex", "Codex"},
		{"antigravity", "Antigravity"},
		{"opencode", "OpenCode"},
		{"cargo", "cargo"},
	}

	for _, tt := range tests {
		t.Run(tt.app, func(t *testing.T) {
			t.Parallel()

			if got := codingtool.NameOf(tt.app); got != tt.want {
				t.Errorf("NameOf(%q) = %q, want %q", tt.app, got, tt.want)
			}
		})
	}
}

func TestListedHasEveryTool(t *testing.T) {
	t.Parallel()

	for _, app := range codingtool.Listed() {
		if !codingtool.IsListed(app) {
			t.Errorf("IsListed(%q) = false for a listed app", app)
		}
	}

	if got := len(codingtool.Listed()); got != 3 {
		t.Errorf("listed = %d, want 3", got)
	}
}
