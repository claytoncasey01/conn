package app

import (
	"context"
	"os"
	"os/exec"

	"github.com/claytoncasey01/conn/internal/cmux"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// newOpener is where the modules' sessions start, as the settings say at each start: on a
// terminal host holds, in the terminal app the settings name (cmux or Rex), or as a line to
// paste. A hosted session starts from this process's environment, which is the login shell's (the
// desktop app loads it at launch, and conn serve runs in one); the host takes Conn's own
// variables out of it.
func newOpener(cfg config.Config, store *settings.Store, host *pty.Host) launch.Opener {
	return launch.New(launch.Deps{
		Sessions: func() settings.Sessions { return store.Get().Sessions },
		Start:    host.Start,
		Openers:  appOpeners(cfg),
		LookPath: exec.LookPath,
		Environ:  os.Environ,
	})
}

// appOpeners are the terminal apps' openers. Each is made once, so Rex's keeps two opens apart
// for the life of Conn; Rex is told where in Rex from the settings the start read, and cmux
// needs none of them.
func appOpeners(cfg config.Config) map[termapp.App]launch.AppOpener {
	openCmux := cmux.Open(cfg.CmuxBin)
	openRex := rex.Open(cfg.RexBin)

	return map[termapp.App]launch.AppOpener{
		termapp.Cmux: func(
			ctx context.Context, _ settings.Sessions, name, dir string, args []string,
		) termapp.Opened {
			return openCmux(ctx, name, dir, args)
		},
		termapp.Rex: func(
			ctx context.Context, saved settings.Sessions, name, dir string, args []string,
		) termapp.Opened {
			setting := rex.Setting{Placement: saved.RexPlacement, Picked: saved.RexSession}

			return openRex(ctx, setting, name, dir, args)
		},
	}
}
