package rex_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/termapp"
)

func serversLine(servers string) []byte {
	if servers != "" {
		servers = `,"servers":` + servers
	}

	return []byte(`{"type":"servers","block":"` + probeBlock + `"` + servers + `}`)
}

func TestParseServers(t *testing.T) {
	t.Parallel()

	one := `{"port":5173,"pid":31}`
	tests := []struct {
		name    string
		servers string
		want    []termapp.Server
		wantErr error
	}{
		{"one", `[` + one + `]`, []termapp.Server{{Port: 5173, PID: 31}}, nil},
		{"none left", "", nil, nil},
		{"not a list", `{}`, nil, rex.ErrShape},
		{"not an object", `[1]`, nil, rex.ErrShape},
		{"port 0", `[{"port":0,"pid":1}]`, nil, rex.ErrShape},
		{"past the last port", `[{"port":65536,"pid":1}]`, nil, rex.ErrShape},
		{"a port that is text", `[{"port":"80","pid":1}]`, nil, rex.ErrShape},
		{"no pid", `[{"port":80}]`, nil, rex.ErrShape},
		{
			"too many", `[` + strings.Repeat(one+",", rex.MaxServers) + one + `]`,
			nil, rex.ErrTooMany,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseEvent(serversLine(tt.servers))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseEvent() error = %v, want %v", err, tt.wantErr)
			}

			if err == nil && !slices.Equal(got.Servers, tt.want) {
				t.Errorf("servers = %v, want %v", got.Servers, tt.want)
			}
		})
	}
}
