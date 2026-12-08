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

func newOpener(cfg config.Config, store *settings.Store, host *pty.Host) launch.Opener {
	return launch.New(launch.Deps{
		Sessions: func() settings.Sessions { return store.Get().Sessions },
		Start:    host.Start,
		Openers:  appOpeners(cfg),
		LookPath: exec.LookPath,
		Environ:  os.Environ,
	})
}

func appOpeners(cfg config.Config) map[termapp.App]launch.AppOpener {
	openCmux := cmux.Open(cfg.CmuxBin)
	openRex := rex.Open(rexProgram(cfg))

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

func rexProgram(cfg config.Config) rex.Program {
	return rex.Program{Name: cfg.RexBin, Installed: rex.Installed(cfg.Home)}
}
