package reviews_test

import (
	"context"

	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// asCmux is an Opener that opens every session through open, as the settings' terminal does.
func asCmux(open termapp.Opener) launch.Opener {
	return func(ctx context.Context, spec pty.Spec) launch.Opened {
		opened := open(ctx, spec.Name, spec.Dir, spec.Argv)

		return launch.Opened{
			OK: opened.OK, Where: settings.WhereTerminal, HostedID: "",
			Place: "in a new cmux workspace", Tried: "a cmux workspace", Error: opened.Error,
			ManualCommand: opened.ManualCommand, Note: opened.Note,
		}
	}
}
