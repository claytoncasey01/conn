package rex_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

func millisOf(t *testing.T, stamp string) float64 {
	t.Helper()

	parsed, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t.Fatalf("parsing %s: %v", stamp, err)
	}

	return float64(parsed.UnixMilli())
}

func recordsOf(records ...string) string {
	return `{"records":[` + strings.Join(records, ",") + `]}`
}

func describe(status *termapp.Status) string {
	if status == nil {
		return "none"
	}

	return fmt.Sprintf("%+v", *status)
}

const rootRecord = `{"state":"idle","updated_at":"2026-12-05T14:04:31Z","owner":null}`

func TestParseStatus(t *testing.T) {
	t.Parallel()

	working := &termapp.Status{
		State: termapp.StateWorking, Kind: "", Message: "Running the Go tests", App: "claude-code",
		OwnerPID: 8518, OwnerName: "2.1.333",
		UpdatedAt: millisOf(t, "2026-12-05T14:04:31.171328-05:00"),
	}
	blocked := &termapp.Status{
		State: termapp.StateBlocked, Kind: termapp.KindPermission, Message: "", App: "claude-code",
		OwnerPID: 10706, OwnerName: "2.1.337",
		UpdatedAt: millisOf(t, "2026-12-05T14:13:23.8713-05:00"),
	}
	unowned := &termapp.Status{
		State: termapp.StateIdle, Kind: "", Message: "", OwnerPID: 0, OwnerName: "",
		UpdatedAt: millisOf(t, "2026-12-05T14:04:31Z"),
	}

	tests := []struct {
		name    string
		raw     string
		fixture string
		want    *termapp.Status
		wantErr error
	}{
		{"working", "", "program_status_working.json", working, nil},
		{"blocked on a permission", "", "program_status_blocked.json", blocked, nil},
		{"no records", "", "program_status_none.json", nil, nil},
		{"only a child record", "", "program_status_child_only.json", nil, nil},
		{"no owner", recordsOf(rootRecord), "", unowned, nil},
		{"not JSON", `{`, "", nil, rex.ErrShape},
		{"no records field", `{}`, "", nil, rex.ErrShape},
		{"records that is an object", `{"records":{}}`, "", nil, rex.ErrShape},
		{"a record that is text", recordsOf(`"x"`), "", nil, rex.ErrShape},
		{
			"a root record without a state",
			recordsOf(`{"updated_at":"2026-12-05T14:04:31Z","owner":null}`), "", nil, rex.ErrShape,
		},
		{
			"a time that is not RFC 3339",
			recordsOf(`{"state":"idle","updated_at":"yesterday","owner":null}`), "", nil,
			rex.ErrShape,
		},
		{
			"an owner pid that is text",
			recordsOf(`{"state":"idle","updated_at":"2026-12-05T14:04:31Z",` +
				`"owner":{"pid":"1","name":"x"}}`), "", nil, rex.ErrShape,
		},
		{"two root records", recordsOf(rootRecord, rootRecord), "", nil, rex.ErrShape},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := rex.ParseStatus(reply(t, tt.raw, tt.fixture))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			if describe(got) != describe(tt.want) {
				t.Errorf("status = %s, want %s", describe(got), describe(tt.want))
			}
		})
	}
}

func TestParseStatusLimit(t *testing.T) {
	t.Parallel()

	child := `{"id":"a","state":"idle","updated_at":"2026-12-05T14:04:31Z","owner":null}`

	tests := []struct {
		name    string
		count   int
		wantErr error
	}{
		{"64 records, Rex's own limit", 64, nil},
		{"65 records", 65, rex.ErrTooMany},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			records := strings.Repeat(child+",", tt.count-1) + rootRecord

			_, err := rex.ParseStatus([]byte(`{"records":[` + records + `]}`))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestStatusCallsProgramStatus(t *testing.T) {
	t.Parallel()

	working := recordsOf(`{"state":"working","updated_at":"2026-12-05T14:04:31Z","owner":null}`)
	statusCall := []string{
		noAutostart, "block", "call", "-s", blockID, "program_status", "-b", blockID, "{}",
	}

	tests := []struct {
		name      string
		pane      string
		reply     run.Result
		wantState string
		wantCalls [][]string
		wantErr   error
	}{
		{"a block", blockID, answered(working), termapp.StateWorking, [][]string{statusCall}, nil},
		{"not a block", sessionID, answered(working), "", [][]string{}, rex.ErrNotBlock},
		{"rex failing", blockID, failed("no block"), "", [][]string{statusCall}, errRexFailed},
		{"another shape", blockID, answered(`{}`), "", [][]string{statusCall}, rex.ErrShape},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rexCalls := newScript(tt.reply)
			terminal := termapp.Terminal{App: termapp.Rex, Group: tt.pane, Pane: tt.pane}

			got, err := rex.OpsWith(rexCalls.run, unexpectedFront(t)).Status(t.Context(), terminal)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}

			state := ""
			if got != nil {
				state = got.State
			}

			if state != tt.wantState {
				t.Errorf("state = %q, want %q", state, tt.wantState)
			}

			if fmt.Sprint(rexCalls.argv()) != fmt.Sprint(tt.wantCalls) {
				t.Errorf("calls = %q, want %q", rexCalls.argv(), tt.wantCalls)
			}
		})
	}
}
