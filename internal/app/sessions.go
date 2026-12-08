package app

import (
	"context"
	"io"
	"time"

	"github.com/claytoncasey01/conn/internal/cmux"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
)

type sessionParts struct {
	cfg      config.Config
	store    *settings.Store
	reader   *origin.Reader
	archived *historyParts
	stderr   io.Writer
	host     *pty.Host
}

func newSessions(ctx context.Context, parts sessionParts, views tabViews) *sessions.Loop {
	cfg, reader, archived := parts.cfg, parts.reader, parts.archived

	var archive sessions.Archive
	if archived.archiver != nil {
		archive = archived.archiver
	}

	return sessions.NewLoop(sessions.Deps{
		Home:    cfg.Home,
		DataDir: cfg.DataDir,
		Kinds: sessions.KindRules{
			ReviewName: cfg.ReviewNamePattern, SelfName: cfg.SelfNamePattern, ReviewsRoot: "",
		},
		Procs:     sessions.Procs,
		Env:       sessions.Env,
		PRView:    sessions.PRView,
		Terminals: termapp.Apps{Cmux: cmux.Ops(cfg.CmuxBin), Rex: rex.Ops(rexProgram(cfg))},
		Stat:      sessions.Stat,
		Kill:      sessions.Kill,
		RepoOf:    reader.Of,
		Upstream:  origin.UpstreamOf,
		Archive:   archive,
		Hooks:     sessionHooks(parts.store, archived.status(ctx, parts.stderr), views),
		Now:       time.Now,
		Host:      parts.host,
		Follow:    rex.Follow(rexProgram(cfg)),
	})
}

type tabViews struct {
	reviews, myPrs func() any
	runs           func() []sessions.Run
	resumed        func() any
}

func sessionHooks(store *settings.Store, history func() any, views tabViews) sessions.Hooks {
	return sessions.Hooks{
		Runs:        views.runs,
		History:     history,
		Reviews:     views.reviews,
		MyPrs:       views.myPrs,
		Setup:       store.Setup,
		OpenWork:    func() bool { return jira.On(store.Get()) },
		RepoVisible: func(repo string) bool { return repos.Allowed(repo, store.Allow()) },
		GithubOn:    func() bool { return store.ModuleEnabled(settings.ModuleGitHub) },
		Resumed:     views.resumed,
		Where:       func() string { return store.Get().Sessions.Where },
	}
}
