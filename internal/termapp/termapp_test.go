package termapp_test

import (
	"context"
	"testing"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/termapp"
)

func TestAppName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		app  termapp.App
		want string
	}{
		{termapp.Cmux, "cmux"},
		{termapp.Rex, "Rex"},
	}

	for _, tt := range tests {
		t.Run(string(tt.app), func(t *testing.T) {
			t.Parallel()

			if got := tt.app.Name(); got != tt.want {
				t.Errorf("Name() = %q, want %q", got, tt.want)
			}
		})
	}
}

// opsMarked is Ops whose Enter answers with mark, so a test can tell which Ops it was given.
func opsMarked(mark string) termapp.Ops {
	return termapp.Ops{
		Paste: nil, Type: nil, Read: nil, Focus: nil, Close: nil,
		Enter: func(context.Context, termapp.Terminal) run.Result {
			return run.Result{
				Stdout: mark, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false,
				Signal: "", Overflowed: "", OutputLeftOpen: false,
			}
		},
	}
}

func TestAppsOf(t *testing.T) {
	t.Parallel()

	apps := termapp.Apps{Cmux: opsMarked("cmux ops"), Rex: opsMarked("rex ops")}

	tests := []struct {
		app  termapp.App
		want string
	}{
		{termapp.Cmux, "cmux ops"},
		{termapp.Rex, "rex ops"},
	}

	for _, tt := range tests {
		t.Run(string(tt.app), func(t *testing.T) {
			t.Parallel()

			at := termapp.Terminal{App: tt.app, Group: "", Pane: ""}

			if got := apps.Of(tt.app).Enter(t.Context(), at); got.Stdout != tt.want {
				t.Errorf("Of(%q) gave %q, want %q", tt.app, got.Stdout, tt.want)
			}
		})
	}
}

func TestAppsOfPanicsNamingAnUnknownApp(t *testing.T) {
	t.Parallel()

	defer func() {
		got, _ := recover().(string)
		if got != `termapp: no ops for the app "kitty"` {
			t.Errorf("panic %q", got)
		}
	}()

	_ = termapp.Apps{Cmux: opsMarked(""), Rex: opsMarked("")}.Of("kitty")

	t.Error("Of did not panic")
}
