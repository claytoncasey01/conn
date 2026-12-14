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
