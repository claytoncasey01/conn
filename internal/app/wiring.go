// Package app puts Conn's server together: the lock, the settings, the tabs and the HTTP server.
package app

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"time"

	"github.com/claytoncasey01/conn"
	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/dryseed"
	"github.com/claytoncasey01/conn/internal/gallery"
	"github.com/claytoncasey01/conn/internal/gh"
	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/hosted"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/modules"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/openwork"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/server"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/settingsapi"
	"github.com/claytoncasey01/conn/internal/themes"
)

func seedDry(cfg config.Config, store *settings.Store, stderr io.Writer) (config.Config, func()) {
	decision := dryseed.Decide(dryseed.FactsOf(cfg, store))
	if !decision.Seed {
		if decision.Why != "" {
			_, _ = fmt.Fprintf(stderr, "conn: %s\n", decision.Why)
		}

		return cfg, func() {}
	}

	dir, err := os.MkdirTemp("", "conn-dry-settings-")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "conn: could not seed the dry settings: %v\n", err)

		return cfg, func() {}
	}

	store.Reload(dir)

	if why := dryseed.Seed(cfg.Dry, dir, store); why != "" {
		_, _ = fmt.Fprintf(stderr, "conn: could not seed the dry settings: %s\n", why)
	}

	cfg.Dry = dryseed.SeededDry()

	return cfg, func() { _ = os.RemoveAll(dir) }
}

func loadSettings(dataDir string, logger *log.Logger, stderr io.Writer) *settings.Store {
	store := settings.NewStore(logger)
	store.Reload(dataDir)

	for _, why := range store.Dropped() {
		_, _ = fmt.Fprintf(stderr, "conn: settings.json: %s\n", why)
	}

	return store
}

func newHandler(
	ctx context.Context, cfg config.Config, store *settings.Store, logger *log.Logger,
	bundle fs.FS, host *pty.Host,
) (*server.Server, hostedLife) {
	stores := readLaunchStores(cfg.DataDir)
	reader := origin.NewReader()
	opener := newOpener(cfg, store, host)
	archived := openHistory(ctx, cfg, store, reader, logger.Writer())
	resumed := newResumedSessions(host)
	running := &tabs{reviews: nil, myPrs: nil, work: nil}

	live := newSessions(ctx, sessionParts{
		cfg: cfg, store: store, reader: reader, archived: archived, stderr: logger.Writer(),
		host: host,
	}, tabViews{
		reviews: func() any { return running.reviews.Snapshot() },
		myPrs:   func() any { return running.myPrs.Snapshot() },
		runs:    func() []sessions.Run { return running.work.Runs() },
		resumed: resumed.view,
	})

	recorder := newRecorder(cfg.DataDir, host, live, logger.Writer())
	openers := ownedOpenersOf(recorder, opener)
	settle := newResumeSettle()
	parts := newTabs(ctx, tabParts{
		cfg: cfg, store: store, reader: reader, logger: logger, host: host, live: live,
		openers: openers, settled: settle.settled, recorded: settle.recordedIn,
	}, running)

	liveIDs := liveIDsOf(live)

	archived.startBackfill(ctx, cfg, store, live, func() map[string]bool { return liveIDs(ctx) })

	api := newSettingsAPI(ctx, parts, live, archived, running.myPrs.Repos)
	historyAPI := archived.newAPI(cfg, store, liveIDs, openers.history, reader.Of)
	library, themesAPI := newThemes(cfg, logger)
	checks := ownerChecks(ownerParts{
		cfg: cfg, store: store, reader: reader, work: running.work, history: historyAPI,
		beside: func(name, folder string) bool {
			return besideIn(live.Live(), recorder.Records(), name, folder)
		},
		stores: stores,
	})

	return &server.Server{
		UI: bundle, Clients: live.Hub().Count, Settings: api, Logger: logger, Sessions: live,
		History: historyAPI, HistoryOff: archived.offReason,
		Reviews: running.reviews, MyPrs: running.myPrs, Work: running.work,
		Themes: library, Gallery: themesAPI, Provided: newProvided(cfg, logger),
		NewSession: newNewSession(newSessionParts{
			cfg: cfg, store: store, reader: reader, host: host, live: live, open: openers.history,
			myPrRepos: running.myPrs.Repos,
		}),
	}, hostedLife{
		recorder: recorder, checks: checks, resumed: resumed, bump: live.Bump,
		ticked: live.Ticked(), tickTimeout: firstTickTimeout, settle: settle,
	}
}

type ownedOpeners struct {
	work, reviews, myPrs, history launch.Opener
}

func ownedOpenersOf(recorder *hosted.Recorder, opener launch.Opener) ownedOpeners {
	return ownedOpeners{
		work:    recorder.Opener(hosted.OwnerOpenWork, opener),
		reviews: recorder.Opener(hosted.OwnerReviews, opener),
		myPrs:   recorder.Opener(hosted.OwnerMyPrs, opener),
		history: recorder.Opener(hosted.OwnerHistory, opener),
	}
}

type tabParts struct {
	cfg      config.Config
	store    *settings.Store
	reader   *origin.Reader
	logger   *log.Logger
	host     *pty.Host
	live     *sessions.Loop
	openers  ownedOpeners
	settled  func() (float64, bool)
	recorded func(folder string) bool
}

func newTabs(ctx context.Context, made tabParts, running *tabs) reviewsParts {
	cfg, store, live := made.cfg, made.store, made.live
	runner := claude.Runner{Bin: cfg.ClaudeBin}
	statuses := newStatuses(store, runner)
	running.work = newWork(ctx, workParts{
		cfg: cfg, store: store, reader: made.reader, runner: runner, statuses: statuses,
		logger: made.logger, myPrRepos: func() []string { return running.myPrs.Repos() },
		open: made.openers.work, host: made.host,
	}, live)

	parts := reviewsParts{
		cfg: cfg, store: store, reader: made.reader, statuses: statuses, budget: ghbudget.New(),
		runner: runner, logger: made.logger,
		myPrRepos: func() []string { return running.myPrs.Repos() },
		open:      made.openers.reviews,
		selfOpen:  made.openers.myPrs, settled: made.settled, recorded: made.recorded,
	}
	running.reviews = newReviews(ctx, parts, live)
	running.myPrs = newMyPrs(ctx, parts, live)

	startTabs(ctx, store, live, *running)

	return parts
}

type tabs struct {
	reviews *reviews.Reviews
	myPrs   *myprs.MyPrs
	work    *openwork.Work
}

func newSettingsAPI(ctx context.Context, parts reviewsParts, live *sessions.Loop,
	archived *historyParts, myPrRepos func() []string,
) *settingsapi.API {
	return settingsapi.New(settingsapi.Deps{
		Settings:     parts.store,
		Sessions:     liveFolders(ctx, live),
		MyPrRepos:    myPrRepos,
		HistoryRepos: archived.repos(ctx),
		OriginOf:     parts.reader.Of,
		CloneFor: func(repo string) (origin.Clone, bool) {
			return parts.reader.CloneFor(repo, parts.store.Get(), parts.cfg.Home)
		},
		Gh:      gh.Run,
		Modules: parts.statuses,
		RexSessions: func(ctx context.Context) ([]rex.Session, error) {
			return rex.ListSessions(ctx, rex.Command(rexProgram(parts.cfg)))
		},
	})
}

func startTabs(ctx context.Context, store *settings.Store, live *sessions.Loop, running tabs) {
	reviewsTab, myPrsTab := running.reviews, running.myPrs

	store.OnChange(func(settings.Settings) { running.work.SettingsChanged() })
	store.OnChange(func(settings.Settings) { live.Bump() })
	store.OnChange(func(settings.Settings) { reviewsTab.SettingsChanged() })
	store.OnChange(func(settings.Settings) { myPrsTab.SettingsChanged() })

	go live.Run(ctx)
	go reviewsTab.Run(ctx)
	go myPrsTab.Run(ctx)
	go running.work.Run(ctx)
}

func newStatuses(store *settings.Store, runner claude.Runner) *modules.Statuses {
	return modules.NewStatuses(modules.Deps{
		Enabled: func(name string) bool { return store.Get().Switch(name) },
		Probes: map[string]modules.Probe{
			settings.ModuleGitHub:    modules.GitHubProbe(modules.GhAuthStatus),
			settings.ModuleSlack:     modules.ConnectorProbe(modules.Slack, runner.Run),
			settings.ModuleAtlassian: modules.ConnectorProbe(modules.Atlassian, runner.Run),
		},
		Now: time.Now,
	})
}

func liveIDsOf(live *sessions.Loop) func(ctx context.Context) map[string]bool {
	return func(ctx context.Context) map[string]bool {
		ids := map[string]bool{}
		for _, session := range live.LiveSessions(ctx) {
			ids[session.SessionID] = true
		}

		return ids
	}
}

func liveFolders(ctx context.Context, live *sessions.Loop) func() []string {
	return func() []string {
		live := live.LiveSessions(ctx)
		folders := make([]string, 0, len(live))

		for _, session := range live {
			folders = append(folders, session.Cwd)
		}

		return folders
	}
}

func newThemes(cfg config.Config, logger *log.Logger) (*themes.Library, *gallery.API) {
	builtin := themes.Embedded(conn.Themes())
	now := func() int64 { return time.Now().UnixMilli() }

	themesGallery := gallery.New(gallery.Deps{
		Transport: nil, Now: now, Builtin: builtin, User: cfg.ThemesUser, Repo: cfg.ThemeIndex,
		Timeout: 0, Files: nil,
	})

	return themes.New(builtin, themes.Disk(cfg.ThemesUser), logger),
		gallery.NewAPI(themesGallery, cfg.ThemeIndex, now)
}
