package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/claytoncasey01/conn/internal/gh"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/reviews"
	command "github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessions"
)

const (
	originTimeout  = 10 * time.Second
	maxOriginBytes = 64 << 10
	nanosPerMs     = 1e6
)

var errNotRegularFile = errors.New("not a regular file")

func selfLaunchDeps(parts reviewsParts) reviews.LaunchDeps {
	launch := launchDeps(parts, reviews.Names{Pattern: parts.cfg.ReviewNamePattern})
	launch.Open = parts.selfOpen

	return launch
}

func newMyPrs(ctx context.Context, parts reviewsParts, live *sessions.Loop) *myprs.MyPrs {
	return myprs.New(ctx, myPrsDeps(parts, live))
}

func myPrsDeps(parts reviewsParts, live *sessions.Loop) myprs.Deps {
	cfg := parts.cfg
	self := myprs.Self{Pattern: cfg.SelfNamePattern, Prompt: cfg.SelfReviewPrompt}
	launch := selfLaunchDeps(parts)
	draft := myprs.DraftConfig{
		Model: cfg.ReviewScanModel, BudgetUSD: cfg.ReviewScanCostUSDMax,
		Timeout: cfg.ReviewScanTimeout,
	}

	return myprs.Deps{
		Gh:    myprs.Gh{Exec: gh.Large, Trigger: cfg.GreptileTrigger},
		Scope: myprs.ScopeNow(parts.store), File: filepath.Join(cfg.DataDir, "myprs.json"),
		HasClients: func() bool { return live.Hub().Count() > 0 },
		Now:        nowMs, Bump: live.Bump,
		CloneFor: func(repo string) string {
			clone, found := parts.reader.CloneFor(repo, parts.store.Get(), cfg.Home)
			if !found {
				return ""
			}

			return clone.Path
		},
		Sessions: live.Live, Settled: parts.settled, Recorded: parts.recorded,
		RepoMatches: repoMatches,
		Launch: func(ctx context.Context, opts myprs.LaunchOpts) myprs.LaunchResult {
			opts.DataDir = cfg.DataDir

			return self.Launch(ctx, launch, opts)
		},
		Git: gitIn, DataDir: cfg.DataDir,
		InputState: live.InputState, CloseWorkspace: closeWorkspace(live),
		Exists: func(path string) bool {
			_, err := os.Stat(path)

			return err == nil
		},
		Writes:    myprs.Writes{Exec: gh.Run, Trigger: cfg.GreptileTrigger},
		RepliesAt: repliesAt, ReadFile: readReplies,
		Draft: func(ctx context.Context, channel, body string) myprs.DraftResult {
			return myprs.RunDraft(ctx, channel, body, parts.runner.Run, draft)
		},
		Record: parts.statuses.Record, Budget: parts.budget, Logger: parts.logger,
		Config: myprs.Config{
			PollMs: millis(cfg.ReviewPoll), Me: cfg.ReviewMe, Dry: cfg.Dry.MyPrs,
			FindingBots: cfg.FindingBots, GreptileBot: cfg.GreptileBot,
			GreptileTrigger: cfg.GreptileTrigger, ProtectedHeads: cfg.ProtectedHeads,
			CloseAfterMs: millis(cfg.ReviewCloseAfter), CloseCapMs: millis(cfg.MaxReviewCloseAfter),
			Self: self,
		},
	}
}

func repoMatches(ctx context.Context, repo, path string) (bool, error) {
	result := command.Cmd(ctx, "git", []string{"-C", path, "remote", "get-url", "origin"},
		command.Opts{
			Dir: "", Timeout: originTimeout, MaxOutputBytes: maxOriginBytes, Stdin: "", Env: nil,
		})
	if result.Err != nil {
		why := command.FirstLine(js.Trim(result.Stderr))
		if why == "" {
			why = result.Err.Error()
		}

		return false, gitError{message: why}
	}

	return reviews.RemoteMatches(js.Trim(result.Stdout), repo), nil
}

func repliesAt(worktree string) *float64 {
	return connFileAt(worktree, myprs.RepliesFile)
}

func draftAt(worktree string) *float64 {
	return connFileAt(worktree, reviews.DraftFile)
}

func connFileAt(worktree, name string) *float64 {
	file, err := reviews.OpenInOwnFolder(filepath.Join(worktree, myprs.ConnFolder), name)
	if err != nil {
		return nil
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil
	}

	if !info.Mode().IsRegular() {
		return nil
	}

	at := math.Floor(float64(info.ModTime().UnixNano()) / nanosPerMs)

	return &at
}

// readReplies reads only a regular file in our own .conn, never a link a repository committed.
func readReplies(path string) (string, bool) {
	data, err := readCapped(path, myprs.MaxRepliesFileBytes+1)
	if err != nil {
		return "", false
	}

	return js.DecodeUTF8(data, false), true
}

func readDraft(path string) (string, bool) {
	data, err := readCapped(path, reviews.MaxDraftFileBytes+1)
	if err != nil {
		return "", false
	}

	return js.DecodeUTF8(data, false), true
}

func readCapped(path string, maxBytes int64) ([]byte, error) {
	file, err := reviews.OpenInOwnFolder(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}

	defer func() { _ = file.Close() }()

	opened, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	if !opened.Mode().IsRegular() {
		return nil, errNotRegularFile
	}

	data, err := io.ReadAll(io.LimitReader(file, maxBytes))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}

	return data, nil
}
