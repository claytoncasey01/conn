package reviews

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/nodepath"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	statusIdle   = "idle"
	codeOK       = 200
	codeBusy     = 409
	maxFoldersUp = 4096
)

// LookAgainMs is the least time between two looks at whether one session can be closed.
const LookAgainMs = 30_000

// InputEmpty is what an InputState call answers for an empty input box.
const InputEmpty = "empty"

var gitdirLine = regexp.MustCompile(`^gitdir:[` + js.SpaceClass + `]*(.+?)[` + js.SpaceClass +
	`]*$`)

// WorktreeClone is the clone a linked worktree belongs to, or "" when it is not one.
func WorktreeClone(worktree string) string {
	pointer, err := os.ReadFile(filepath.Join(worktree, ".git"))
	if err != nil {
		return ""
	}

	match := gitdirLine.FindStringSubmatch(firstFileLine(js.DecodeUTF8(pointer, false)))
	if match == nil {
		return ""
	}

	gitDir := nodepath.Resolve(worktree, match[1])

	common, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return ""
	}

	shared := js.Trim(firstFileLine(js.DecodeUTF8(common, false)))
	if shared == "" {
		shared = "."
	}

	dotGit := nodepath.Resolve(gitDir, shared)
	if nodepath.Base(dotGit) != ".git" {
		return ""
	}

	return nodepath.Dir(dotGit)
}

func firstFileLine(content string) string {
	line, _, _ := strings.Cut(content, "\n")

	return strings.TrimSuffix(line, "\r")
}

// Real is a path with its symlinks resolved.
func Real(path string) string {
	var rest []string

	current := path

	for range maxFoldersUp {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			absolute, absErr := filepath.Abs(resolved)
			if absErr == nil {
				parts := append([]string{absolute}, reversed(rest)...)

				return filepath.Join(parts...)
			}
		}

		if nodepath.Dir(current) == current {
			return path
		}

		rest = append(rest, nodepath.Base(current))
		current = nodepath.Dir(current)
	}

	return path
}

func reversed(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range slices.Backward(items) {
		out = append(out, item)
	}

	return out
}

// Within is whether cwd is folder or under it.
func Within(cwd, folder string) bool {
	if cwd == folder {
		return true
	}

	return strings.HasPrefix(cwd, folder+"/")
}

func (r *Reviews) ownsWorktree(key string, launch *Launch) bool {
	parts, ok := ParseKey(key)
	if !ok {
		return false
	}

	if nodepath.Normalize(launch.Worktree) != launch.Worktree {
		return false
	}

	current, err := r.names.ReviewWorktree(r.dataDir(), parts.Repo, parts.Number)
	if err != nil {
		return false
	}

	if launch.Worktree == current {
		return true
	}

	old := filepath.Join(r.dataDir(), "reviews", "pr-"+strconv.FormatInt(parts.Number, 10))
	folder := nodepath.Base(launch.Worktree)

	if nodepath.Dir(launch.Worktree) != old {
		return false
	}

	return !anyOf(folder == "", folder == ".", folder == "..")
}

type launchRef struct {
	key   string
	entry *Entry
}

func (r *Reviews) entries() []launchRef {
	if r.file == nil {
		return nil
	}

	out := make([]launchRef, 0, r.file.PRs.Len())

	for _, key := range r.file.PRs.Keys() {
		entry, _ := r.file.PRs.Get(key)
		out = append(out, launchRef{key: key, entry: entry})
	}

	return out
}

func (r *Reviews) autoClose(refs []launchRef, refAt, launchAt int, inline bool) {
	for ; refAt < len(refs); refAt++ {
		ref := refs[refAt]

		for ; launchAt < len(ref.entry.Launches); launchAt++ {
			launch := ref.entry.Launches[launchAt]
			if launch.ClosedAt != nil {
				continue
			}

			if !r.ownsWorktree(ref.key, launch) {
				r.markClosed(launch, r.now())

				continue
			}

			check := r.checkLaunch(ref.key, launch)
			if check == nil {
				continue
			}

			if inline {
				nextRef, nextLaunch := refAt, launchAt+1

				r.spawn(func() {
					r.readScreen(check)
					r.autoClose(refs, nextRef, nextLaunch, false)
				})

				return
			}

			r.readScreen(check)
		}

		launchAt = 0
	}

	r.closing = false
}

func (r *Reviews) markClosed(launch *Launch, now float64) {
	launch.ClosedAt = &now

	if launch.SessionID != nil {
		delete(r.idleSince, *launch.SessionID)
		delete(r.nextLook, *launch.SessionID)
	}

	r.save()
	r.bump()
}

func (r *Reviews) sessionOf(launch *Launch, live []sessions.LiveSession) *sessions.LiveSession {
	if launch.ClosedAt != nil {
		return nil
	}

	if launch.SessionID == nil {
		return find(live, func(x *sessions.LiveSession) bool {
			return all(x.Cwd == launch.Worktree, x.Name == launch.Name)
		})
	}

	found := find(live, func(x *sessions.LiveSession) bool {
		return all(x.SessionID == *launch.SessionID, x.Cwd == launch.Worktree)
	})
	if found != nil {
		return found
	}

	pid, seen := r.seenPid[launch]
	if !seen {
		return nil
	}

	return find(live, func(x *sessions.LiveSession) bool {
		return all(x.PID == pid, x.Cwd == launch.Worktree)
	})
}

func find(
	live []sessions.LiveSession, match func(*sessions.LiveSession) bool,
) *sessions.LiveSession {
	for index := range live {
		if match(&live[index]) {
			return &live[index]
		}
	}

	return nil
}

func (r *Reviews) claimed() map[string]bool {
	out := map[string]bool{}

	for _, ref := range r.entries() {
		for _, launch := range ref.entry.Launches {
			if launch.SessionID != nil {
				out[*launch.SessionID] = true
			}
		}
	}

	return out
}

func (r *Reviews) pinned(launch *Launch, live []sessions.LiveSession) *sessions.LiveSession {
	claimed := r.claimed()

	if launch.SessionID == nil {
		return find(live, func(x *sessions.LiveSession) bool {
			return all(x.Cwd == launch.Worktree, x.Name == launch.Name, !claimed[x.SessionID])
		})
	}

	found := find(live, func(x *sessions.LiveSession) bool {
		return all(x.SessionID == *launch.SessionID, x.Cwd == launch.Worktree)
	})
	if found != nil {
		return found
	}

	pid, seen := r.seenPid[launch]
	if !seen {
		return nil
	}

	return find(live, func(x *sessions.LiveSession) bool {
		return all(x.PID == pid, x.Cwd == launch.Worktree, !claimed[x.SessionID])
	})
}

type screenCheck struct {
	key    string
	launch *Launch
	id     string
	pid    string
	facts  CloseFacts
}

func (r *Reviews) checkLaunch(key string, launch *Launch) *screenCheck {
	now := r.now()

	session := r.pinned(launch, r.deps.Sessions())
	if session == nil {
		if r.resumeHeld(now) {
			return nil
		}

		if anyOf(launch.SessionID != nil, now-launch.At >= appearMs) {
			r.markClosed(launch, now)
		}

		return nil
	}

	r.seenPid[launch] = session.PID
	r.pin(launch, session.SessionID)
	sessionID := session.SessionID

	if session.Status != statusIdle {
		delete(r.idleSince, sessionID)

		return nil
	}

	if _, idle := r.idleSince[sessionID]; !idle {
		r.idleSince[sessionID] = now
	}

	current, _ := r.settings()
	if !current.Sessions.CloseFinished {
		return nil
	}

	facts := r.closeFacts(key, launch, now-r.idleSince[sessionID])
	if CloseDecision(facts) != DecisionClose {
		return nil
	}

	if now < r.nextLook[sessionID] {
		return nil
	}

	r.nextLook[sessionID] = now + LookAgainMs

	return &screenCheck{
		key: key, launch: launch, id: sessionID, pid: RowID(session), facts: facts,
	}
}

func (r *Reviews) resumeHeld(now float64) bool {
	settledAt, settled := r.deps.Settled()
	if !settled {
		return true
	}

	return now-settledAt < appearMs
}

// RowID is what a session is read and closed by: its hosted id, or its pid.
func RowID(session *sessions.LiveSession) string {
	if session.HostedID != "" {
		return session.HostedID
	}

	return js.Number(session.PID)
}

func (r *Reviews) readScreen(check *screenCheck) {
	var input string

	r.outside(func() { input = r.deps.InputState(r.ctx, check.pid) })

	check.facts.InputEmpty = input == InputEmpty
	if CloseDecision(check.facts) != DecisionClose {
		return
	}

	r.closeLaunch(check.key, check.launch, check.id, check.pid)
}

func (r *Reviews) pin(launch *Launch, sessionID string) {
	if launch.SessionID != nil {
		if *launch.SessionID == sessionID {
			return
		}

		delete(r.idleSince, *launch.SessionID)
		delete(r.nextLook, *launch.SessionID)
	}

	launch.SessionID = &sessionID

	r.save()
}

// closeFacts takes the input box as empty: it is read only once the rest says to close.
func (r *Reviews) closeFacts(key string, launch *Launch, idleForMs float64) CloseFacts {
	reviewed := liveDraft(launch)

	if pull, found := r.pullOf(key); all(found, r.me != nil) {
		reviewed = anyOf(reviewed, reviewedSince(pull, *r.me, launch.At))
	}

	return CloseFacts{
		IdleForMs: idleForMs, InputEmpty: true, ReviewedSinceLaunch: reviewed,
		Finished: postedWhileIdle(launch, r.now()-idleForMs),
		AfterMs:  max(0, r.deps.Config.CloseAfterMs), CapMs: max(0, r.deps.Config.CloseCapMs),
	}
}

// A session that worked after the post has an answer to read, so it gets the usual wait.
func postedWhileIdle(launch *Launch, idleSince float64) bool {
	if !posted(launch) {
		return false
	}

	return idleSince <= *launch.Draft.PostedAt
}

func (r *Reviews) closeLaunch(key string, launch *Launch, id, pid string) {
	still := find(r.deps.Sessions(), func(x *sessions.LiveSession) bool {
		return all(x.SessionID == id, x.Cwd == launch.Worktree)
	})
	if still == nil {
		return
	}

	if still.Status != statusIdle {
		return
	}

	r.finishing[key] = true

	var (
		code int
		why  string
	)

	r.outside(func() { code, why = r.deps.CloseWorkspace(r.ctx, pid) })

	delete(r.finishing, key)

	if WasClosed(code, why, r.logf) {
		r.markClosed(launch, r.now())
	}
}

// WasClosed is whether a CloseWorkspace answer is a close; a failure is logged, a refusal is not.
func WasClosed(code int, why string, logf func(format string, args ...any)) bool {
	switch code {
	case codeOK:
		return true
	case codeBusy:
		return false
	}

	logf("session not closed: %s", why)

	return false
}

func (r *Reviews) startSweep(current settings.Settings, stale func(repo string) bool) {
	if r.sweeping {
		return
	}

	r.sweeping = true

	r.spawn(func() {
		defer func() { r.sweeping = false }()

		r.sweep(current, stale)
	})
}

func (r *Reviews) sweep(current settings.Settings, stale func(repo string) bool) {
	done := map[string]bool{}

	for _, ref := range r.entries() {
		parts, ok := ParseKey(ref.key)
		if !ok {
			continue
		}

		if anyOf(!repos.Allowed(parts.Repo, current.Repos.Allow), stale(parts.Repo),
			ref.entry.Ended == nil) {
			continue
		}

		for index := 0; ; index++ {
			if index >= len(ref.entry.Launches) {
				break
			}

			launch := ref.entry.Launches[index]
			if anyOf(launch.ClosedAt == nil, done[launch.Worktree],
				!r.ownsWorktree(ref.key, launch)) {
				continue
			}

			done[launch.Worktree] = true

			err := r.sweepOne(ref.key, launch)
			if err == nil {
				delete(r.sweepFailed, launch.Worktree)

				continue
			}

			why := message(err)
			if r.sweepFailed[launch.Worktree] != why {
				r.logf("reviews: could not remove the worktree %s", why)
			}

			r.sweepFailed[launch.Worktree] = why
		}
	}
}

func (r *Reviews) sweepOne(key string, launch *Launch) error {
	folder := launch.Worktree
	if !r.exists(folder) {
		return nil
	}

	clone := launch.Clone
	if clone == "" {
		clone = r.worktreeClone(folder)
	}

	if clone == "" {
		return nil
	}

	if r.otherOrigin(key, folder) {
		return nil
	}

	if r.busy(key, folder) {
		return nil
	}

	var (
		status string
		err    error
	)

	r.outside(func() {
		status, err = r.deps.Git(r.ctx, []string{"status", "--porcelain"}, folder, gitClean)
	})

	if err != nil {
		return err
	}

	if anyOf(js.Trim(status) != "", r.busy(key, folder)) {
		return nil
	}

	r.outside(func() {
		_, err = r.deps.Git(r.ctx, []string{gitWorktree, "remove", folder}, clone, gitClean)
	})

	if err != nil {
		return err
	}

	_ = removeEmptyFolder(nodepath.Dir(folder))

	return nil
}

func (r *Reviews) otherOrigin(key, folder string) bool {
	origin := r.deps.OriginOf(folder)
	if origin == "" {
		return false
	}

	parts, ok := ParseKey(key)
	if !ok {
		return true
	}

	return !same(origin, parts.Repo)
}

func removeEmptyFolder(folder string) error {
	info, err := os.Lstat(folder)
	if err != nil {
		return fmt.Errorf("reading the PR's folder: %w", err)
	}

	if !info.IsDir() {
		return nil
	}

	err = os.Remove(folder)
	if err != nil {
		return fmt.Errorf("removing the PR's folder: %w", err)
	}

	return nil
}

func (r *Reviews) worktreeClone(folder string) string {
	if r.deps.WorktreeClone != nil {
		return r.deps.WorktreeClone(folder)
	}

	return WorktreeClone(folder)
}

func (r *Reviews) recordBusy(key, folder string) bool {
	entry := r.entryOf(key)
	if entry == nil {
		return false
	}

	for _, launch := range entry.Launches {
		if launch.ClosedAt == nil {
			return true
		}
	}

	return r.draftUntaken(entry, folder)
}

func (r *Reviews) busy(key, folder string) bool {
	if anyOf(r.prs.Has(key), r.starting[key], r.finishing[key]) {
		return true
	}

	if r.recordBusy(key, folder) {
		return true
	}

	place := Real(folder)

	for _, session := range r.deps.Sessions() {
		if Within(Real(session.Cwd), place) {
			return true
		}
	}

	return false
}
