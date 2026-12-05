package app

import (
	"time"

	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/newsession"
	"github.com/claytoncasey01/conn/internal/openwork"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/realpath"
	"github.com/claytoncasey01/conn/internal/safefolder"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

type newSessionParts struct {
	cfg       config.Config
	store     *settings.Store
	reader    *origin.Reader
	host      *pty.Host
	live      *sessions.Loop
	open      launch.Opener
	myPrRepos func() []string
}

func newNewSession(parts newSessionParts) *newsession.API {
	seen := seenWorkRepos(workParts{
		cfg: parts.cfg, store: parts.store, reader: parts.reader, myPrRepos: parts.myPrRepos,
	}, func() []string { return seenRepos(parts.live, parts.reader) })

	return newsession.New(newsession.Deps{
		Settings: parts.store.Get,
		Repos: func(current settings.Settings) []string {
			return openwork.AllowedRepos(current, seen())
		},
		CloneFor: func(repo string, current settings.Settings) (string, bool) {
			clone, found := parts.reader.CloneFor(repo, current, parts.cfg.Home)

			return clone.Path, found
		},
		CloneChecker: func() func(folder string) error {
			who := safefolder.WhoRuns()

			return func(folder string) error {
				return newsession.CheckClone(folder, func(path string) error {
					return safefolder.CheckFor(who, path)
				})
			}
		},
		OriginOf: parts.reader.Of, Resolve: realpath.Resolve, Open: parts.open,
		Claude: parts.cfg.ClaudeBin, Dry: parts.cfg.Dry.Any(), Room: parts.host.Room,
		NewID: newsession.NewID, Now: time.Now, Cooldown: 0,
	})
}
