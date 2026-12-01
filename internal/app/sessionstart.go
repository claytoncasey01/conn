package app

import (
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
		Openers: map[termapp.App]termapp.Opener{
			termapp.Cmux: cmux.Open(cfg.CmuxBin),
			termapp.Rex: rex.Open(cfg.RexBin, func() (string, string) {
				saved := store.Get().Sessions

				return saved.RexPlacement, saved.RexSession
			}),
		},
		LookPath: exec.LookPath,
		Environ:  os.Environ,
	})
}
