package termapp_test

import (
	"testing"

	"github.com/claytoncasey01/conn/internal/termapp"
)

// TestIsRexID: a Rex id is its kind's prefix and a lowercase UUID, whole.
func TestIsRexID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		text   string
		prefix string
		want   bool
	}{
		{
			"a session", "session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d",
			termapp.RexSessionPrefix, true,
		},
		{
			"a block", "block:00000000-0000-4000-8000-000000000011",
			termapp.RexBlockPrefix, true,
		},
		{
			"another kind's prefix", "block:00000000-0000-4000-8000-000000000011",
			termapp.RexSessionPrefix, false,
		},
		{
			"upper case", "session:0B1F2C3D-4E5F-4A6B-8C7D-9E0F1A2B3C4D",
			termapp.RexSessionPrefix, false,
		},
		{
			"a digit short", "session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4",
			termapp.RexSessionPrefix, false,
		},
		{
			"no dashes", "session:0b1f2c3d4e5f4a6b8c7d9e0f1a2b3c4d",
			termapp.RexSessionPrefix, false,
		},
		{
			"no prefix", "00000000-0000-4000-8000-000000000001",
			termapp.RexSessionPrefix, false,
		},
		{
			"more after it", "session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d\n",
			termapp.RexSessionPrefix, false,
		},
		{"a label", "personal", termapp.RexSessionPrefix, false},
		{"empty", "", termapp.RexSessionPrefix, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := termapp.IsRexID(tt.text, tt.prefix); got != tt.want {
				t.Fatalf("IsRexID(%q, %q) = %v, want %v", tt.text, tt.prefix, got, tt.want)
			}
		})
	}
}
