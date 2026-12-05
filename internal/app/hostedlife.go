package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/config"
	"github.com/claytoncasey01/conn/internal/historyapi"
	"github.com/claytoncasey01/conn/internal/hosted"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/openwork"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

type hostedLife struct {
	recorder    *hosted.Recorder
	checks      hosted.Checks
	resumed     *resumedSessions
	bump        func()
	ticked      <-chan struct{}
	tickTimeout time.Duration
	settle      *resumeSettle
}

type resumeSettle struct {
	mu       sync.Mutex
	at       float64
	done     bool
	recorded map[string]bool
}

func newResumeSettle() *resumeSettle {
	return &resumeSettle{mu: sync.Mutex{}, at: 0, done: false, recorded: map[string]bool{}}
}

func (s *resumeSettle) recordedFrom(records []hosted.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, record := range records {
		s.recorded[record.Dir] = true
	}
}

func (s *resumeSettle) recordedIn(folder string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.recorded[folder]
}

func (s *resumeSettle) finish(at float64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.at, s.done = at, true
}

func (s *resumeSettle) settled() (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.at, s.done
}

func newRecorder(dataDir string, host *pty.Host, live *sessions.Loop, stderr io.Writer,
) *hosted.Recorder {
	return hosted.NewRecorder(hosted.RecorderDeps{
		Dir: dataDir, Live: host.Live,
		Linked: func() map[pty.ID]string { return linkedIDs(live.Live()) },
		Write:  hosted.Write,
		Failed: func(err error) {
			_, _ = fmt.Fprintf(stderr, "conn: the record of the hosted sessions: %v\n", err)
		},
	})
}

func linkedIDs(live []sessions.LiveSession) map[pty.ID]string {
	linked := map[pty.ID]string{}

	for _, session := range live {
		if session.HostedID == "" {
			continue
		}

		linked[pty.ID(session.HostedID)] = session.SessionID
	}

	return linked
}

type ownerParts struct {
	cfg     config.Config
	store   *settings.Store
	reader  *origin.Reader
	work    *openwork.Work
	history *historyapi.API
	beside  func(name, folder string) bool
	stores  launchStores
}

// besideIn compares folders with links resolved: claude's working folder is the physical one.
func besideIn(live []sessions.LiveSession, records []hosted.Record, name, folder string) bool {
	resolved := reviews.Real(folder)

	for _, session := range live {
		if session.Name == name {
			return true
		}

		if reviews.Within(reviews.Real(session.Cwd), resolved) {
			return true
		}
	}

	for _, record := range records {
		if record.Name == name {
			return true
		}

		if reviews.Within(reviews.Real(record.Dir), resolved) {
			return true
		}
	}

	return false
}

func ownerChecks(parts ownerParts) hosted.Checks {
	reviewRule := parts.reviewRule(reviewKind{
		folder: reviewsFolder, pattern: parts.cfg.ReviewNamePattern,
		disallowed: reviews.ReviewDisallowed(),
		dry:        parts.cfg.Dry.Reviews,
		launched: func(worktree, name, sessionID string) (string, bool) {
			return reviews.LaunchedIn(parts.stores.reviews, worktree, name, sessionID)
		},
	})
	selfRule := parts.reviewRule(reviewKind{
		folder: myPrsFolder, pattern: parts.cfg.SelfNamePattern, disallowed: myprs.SelfDisallowed(),
		dry: parts.cfg.Dry.MyPrs,
		launched: func(worktree, name, _ string) (string, bool) {
			return myprs.LaunchedIn(parts.stores.myPrs, worktree, name)
		},
	})

	checks := hosted.Checks{
		hosted.OwnerOpenWork: func(_ context.Context, record hosted.Record) (pty.Spec, bool) {
			return parts.work.ResumeAtLaunch(record.Name, record.Dir)
		},
		hosted.OwnerReviews: func(_ context.Context, record hosted.Record) (pty.Spec, bool) {
			return reviews.ResumeAtLaunch(reviewRule, record.Name, record.Dir,
				record.ClaudeSessionID)
		},
		hosted.OwnerMyPrs: func(_ context.Context, record hosted.Record) (pty.Spec, bool) {
			return reviews.ResumeAtLaunch(selfRule, record.Name, record.Dir,
				record.ClaudeSessionID)
		},
	}

	if parts.history != nil {
		checks[hosted.OwnerHistory] = func(ctx context.Context, record hosted.Record,
		) (pty.Spec, bool) {
			return parts.history.ResumeAtLaunch(ctx, record.ClaudeSessionID, record.Dir)
		}
	}

	return checks
}

const (
	reviewsFolder = "reviews"
	myPrsFolder   = "myprs"
)

func kindRules(dataDir string) func(folder string) []string {
	return func(folder string) []string {
		resolved := reviews.Real(folder)

		switch {
		case reviews.Within(resolved, reviews.Real(filepath.Join(dataDir, reviewsFolder))):
			return reviews.ReviewDisallowed()
		case reviews.Within(resolved, reviews.Real(filepath.Join(dataDir, myPrsFolder))):
			return myprs.SelfDisallowed()
		}

		return nil
	}
}

type reviewKind struct {
	folder     string
	pattern    *regexp.Regexp
	disallowed []string
	dry        bool
	launched   func(worktree, name, sessionID string) (string, bool)
}

func (parts ownerParts) reviewRule(kind reviewKind) reviews.ResumeRule {
	return reviews.ResumeRule{
		Claude: parts.cfg.ClaudeBin, Root: filepath.Join(parts.cfg.DataDir, kind.folder),
		Pattern: kind.pattern, Disallowed: kind.disallowed,
		On: func() bool {
			if kind.dry {
				return false
			}

			return parts.store.ModuleEnabled(settings.ModuleGitHub)
		},
		Allowed: func(worktree string) bool {
			return repos.Allowed(parts.reader.Of(worktree), parts.store.Allow())
		},
		Beside: parts.beside, Launched: kind.launched,
	}
}

type launchResume struct {
	sessions settings.Sessions
	records  []hosted.Record
	readErr  error
	checks   hosted.Checks
	start    hosted.Start
	ready    func(ctx context.Context) error
	stderr   io.Writer
}

// firstTickTimeout is above the session list's one ps call limit (10 s).
const firstTickTimeout = 15 * time.Second

var errSessionsNotTicked = errors.New("the session list did not read the running sessions in time")

func waitForFirstTick(ctx context.Context, ticked <-chan struct{}, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ticked:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the session list: %w", ctx.Err())
	case <-timer.C:
		return fmt.Errorf("%w: %s", errSessionsNotTicked, timeout)
	}
}

func resumeAtLaunch(ctx context.Context, plan launchResume) hosted.Outcome {
	if plan.readErr != nil {
		_, _ = fmt.Fprintf(plan.stderr, "conn: no hosted session is resumed: %v\n", plan.readErr)
	}

	kept, wanted := resumeKept(plan)
	if !wanted {
		return hosted.Outcome{
			Resumed: []hosted.Resumed{}, Skipped: len(plan.records), Unreached: kept,
		}
	}

	err := plan.ready(ctx)
	if err != nil {
		kept, notKept := keptForLater(plan.records)
		_, _ = fmt.Fprintf(plan.stderr, "conn: no hosted session is resumed: %v%s\n", err,
			notKept)

		return hosted.Outcome{
			Resumed: []hosted.Resumed{}, Skipped: len(plan.records), Unreached: kept,
		}
	}

	outcome := hosted.Resume(ctx, plan.records, plan.checks, plan.start)
	if len(plan.records) > 0 {
		_, _ = fmt.Fprintf(plan.stderr, "conn: resumed %d hosted sessions; %d not resumed\n",
			len(outcome.Resumed), outcome.Skipped)
	}

	return outcome
}

func resumeKept(plan launchResume) ([]hosted.Record, bool) {
	if !plan.sessions.ResumeOnLaunch {
		if len(plan.records) > 0 {
			_, _ = fmt.Fprintf(plan.stderr,
				"conn: %d hosted sessions dropped: resume on launch is off\n", len(plan.records))
		}

		return nil, false
	}

	if plan.sessions.Where != settings.WhereInside {
		kept, notKept := keptForLater(plan.records)
		if len(plan.records) > 0 {
			_, _ = fmt.Fprintf(plan.stderr, "conn: %d hosted sessions kept; they resume when "+
				"sessions open inside Conn again%s\n", len(kept), notKept)
		}

		return kept, false
	}

	return nil, true
}

func keptForLater(records []hosted.Record) ([]hosted.Record, string) {
	kept := make([]hosted.Record, 0, len(records))

	for _, record := range records {
		if record.Owner != hosted.OwnerReviews {
			kept = append(kept, record)
		}
	}

	dropped := len(records) - len(kept)
	if dropped == 0 {
		return kept, ""
	}

	return kept, fmt.Sprintf("; %d reviews not kept: Reviews closes a review whose session "+
		"has not come back", dropped)
}

func insideOpener(host *pty.Host) launch.Opener {
	return launch.New(launch.Deps{
		Sessions: func() settings.Sessions {
			return settings.Sessions{
				Where: settings.WhereInside, ResumeOnLaunch: true, Advisor: advisor.Default,
			}
		},
		Start: host.Start, Openers: nil, LookPath: exec.LookPath, Environ: os.Environ,
	})
}

func resumeStart(inside launch.Opener, recorder *hosted.Recorder) hosted.Start {
	return func(ctx context.Context, record hosted.Record, spec pty.Spec) (pty.ID, bool) {
		opened := inside(ctx, spec)
		if opened.HostedID == "" {
			return "", false
		}

		recorder.Resumed(record, opened.HostedID, spec)

		return opened.HostedID, true
	}
}

type resumedSessions struct {
	mu       sync.Mutex
	sessions []hosted.Resumed
	host     *pty.Host
}

func newResumedSessions(host *pty.Host) *resumedSessions {
	return &resumedSessions{mu: sync.Mutex{}, sessions: nil, host: host}
}

func (r *resumedSessions) set(resumed []hosted.Resumed) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.sessions = slices.Clone(resumed)
}

func (r *resumedSessions) view() any {
	r.mu.Lock()
	resumed := slices.Clone(r.sessions)
	r.mu.Unlock()

	return resumedView(resumed, r.host.Live())
}

func resumedView(resumed []hosted.Resumed, live []pty.Info) any {
	running := map[pty.ID]bool{}

	for _, info := range live {
		if info.ExitCode == nil {
			running[info.ID] = true
		}
	}

	shown := []hosted.Resumed{}

	for _, session := range resumed {
		if running[session.ID] {
			shown = append(shown, session)
		}
	}

	if len(shown) == 0 {
		return nil
	}

	return resumedJSON{Sessions: shown}
}

type resumedJSON struct {
	Sessions []hosted.Resumed `json:"sessions"`
}
