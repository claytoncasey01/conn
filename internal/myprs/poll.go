package myprs

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/ghbudget"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
)

var digits = regexp.MustCompile(`^\d+$`)

func (m *MyPrs) poll() {
	defer func() {
		m.polling = false
		m.settle()
		m.bump()
	}()

	err := m.pollOnce()
	if err == nil {
		return
	}

	if limited, ok := errors.AsType[*ghbudget.RateLimitError](err); ok {
		now := m.now()
		until := now + ghbudget.RatePauseMs

		if limited.ResetAt != nil {
			if *limited.ResetAt > now {
				until = *limited.ResetAt
			}
		}

		m.pausedUntil = &until
		m.deps.Budget.Pause(until)
		m.record(moduleGitHub, false, "My PRs is paused: GitHub's rate limit is used up")

		return
	}

	why := message(err)
	m.err = &why
	m.record(moduleGitHub, false, "My PRs could not read GitHub")
}

type pollRead struct {
	found    Search
	searched []string
	current  Scope
	covers   func(repo string) bool
}

func (m *MyPrs) pollOnce() error {
	before := m.scope()
	if offOf(before) != "" {
		m.idle()

		return nil
	}

	searched := SearchPatterns(before.Allow)

	login, err := m.login()
	if err != nil {
		return err
	}

	var found Search

	m.outside(func() { found, err = m.deps.Gh.PRs(m.ctx, login, searched) })

	if err != nil {
		return fmt.Errorf("%w", err)
	}

	current := m.scope()
	if offOf(current) != "" {
		m.idle()

		return nil
	}

	if !sameSet(SearchPatterns(current.Allow), searched) {
		m.forcePoll = true
	}

	read := pollRead{found: found, searched: searched, current: current, covers: nil}
	read.covers = coverage(searched, found.Failed, current.Allow)

	m.apply(read)
	m.ingestRounds()
	m.askRounds()
	m.draftRounds()

	return nil
}

func (m *MyPrs) login() (string, error) {
	if m.me != nil {
		return *m.me, nil
	}

	if m.deps.Config.Me != "" {
		found := m.deps.Config.Me
		m.me = &found

		return found, nil
	}

	var (
		found string
		err   error
	)

	m.outside(func() { found, err = m.deps.Gh.Login(m.ctx) })

	if err != nil {
		return "", fmt.Errorf("%w", err)
	}

	if m.me == nil {
		m.me = &found
	}

	return *m.me, nil
}

func sameSet(first, second []string) bool {
	left := slices.Clone(first)
	right := slices.Clone(second)

	slices.Sort(left)
	slices.Sort(right)

	return slices.Equal(left, right)
}

func coverage(searched []string, failed []SearchFailure, allow []string) func(string) bool {
	read := []string{}

	for _, pattern := range searched {
		failedHere := func(failure SearchFailure) bool { return failure.Pattern == pattern }
		if !slices.ContainsFunc(failed, failedHere) {
			read = append(read, pattern)
		}
	}

	return func(repo string) bool {
		if !repos.Allowed(repo, read) {
			return false
		}

		return repos.Allowed(repo, allow)
	}
}

func (m *MyPrs) apply(read pollRead) {
	open := js.NewMap[*PR]()

	for _, pull := range read.found.PRs {
		if read.covers(pull.Repo) {
			open.Set(EntryKey(pull.Repo, pull.Number), pull)
		}
	}

	gone := m.track(open, read)
	m.carry(open, read)

	now := m.now()
	failed := read.found.Failed

	m.failedPatterns = append([]SearchFailure{}, failed...)
	m.rate = read.found.Rate
	m.pausedUntil = nil
	m.deps.Budget.Note(budgetName, now)
	m.deps.Budget.Resume()
	m.loaded = true
	m.capped = read.found.Capped
	m.err = nil

	detail := "My PRs read " + js.Number(float64(open.Len())) + " open PR"
	if open.Len() != 1 {
		detail += "s"
	}

	if len(failed) > 0 {
		detail = "My PRs read GitHub, but " + js.Number(float64(len(failed))) + " of " +
			js.Number(float64(len(read.searched))) + " searches failed"
	}

	m.record(moduleGitHub, true, detail)

	// Only a whole list proves a PR has left it: a capped one may have cut it off.
	if !read.found.Capped {
		m.startSweep(gone)
	}
}

func (m *MyPrs) track(open *js.Map[*PR], read pollRead) []keyedEntry {
	now := m.now()

	if m.file == nil {
		m.readFile()
	}

	file := m.file
	changed := false

	for _, key := range open.Keys() {
		if !file.PRs.Has(key) {
			changed = true
		} else if now-m.savedSeen[key] >= seenSaveMs {
			changed = true
		}

		TrackOf(file, key, now)
	}

	before := file.PRs.Len()

	gone := []keyedEntry{}

	for _, key := range file.PRs.Keys() {
		if open.Has(key) {
			continue
		}

		if read.covers(repoOfKey(key)) {
			entry, _ := file.PRs.Get(key)
			gone = append(gone, keyedEntry{key: key, entry: entry})
		}
	}

	m.stamp(open, read, now)

	if changed {
		m.save()
	} else if file.PRs.Len() != before {
		m.save()
	}

	return gone
}

func (m *MyPrs) readFile() {
	m.file = LoadFile(m.deps.File)
	m.savedSeen = seenOf(m.file)
}

func (m *MyPrs) stamp(open *js.Map[*PR], read pollRead, now float64) {
	if read.found.Capped {
		for _, key := range open.Keys() {
			entry, _ := m.file.PRs.Get(key)
			entry.SeenAt = now
		}

		return
	}

	listed := map[string]bool{}
	for _, key := range open.Keys() {
		listed[key] = true
	}

	Prune(m.file, listed, now, func(key string) bool { return read.covers(repoOfKey(key)) })
}

func (m *MyPrs) carry(open *js.Map[*PR], read pollRead) {
	failedOn := make([]string, 0, len(read.found.Failed))

	for _, failure := range read.found.Failed {
		failedOn = append(failedOn, failure.Pattern)
	}

	list := js.NewMap[*PR]()

	for _, key := range open.Keys() {
		pull, _ := open.Get(key)
		list.Set(key, pull)
	}

	stale := map[string]bool{}

	for _, key := range m.prs.Keys() {
		pull, _ := m.prs.Get(key)

		if open.Has(key) {
			continue
		}

		if !repos.Allowed(pull.Repo, failedOn) {
			continue
		}

		if repos.Allowed(pull.Repo, read.current.Allow) {
			stale[key] = true
			list.Set(key, pull)
		}
	}

	m.staleKeys = stale
	m.prs = list
}

type keyedEntry struct {
	key   string
	entry *Entry
}

func (m *MyPrs) listed() []keyedPR {
	out := make([]keyedPR, 0, m.prs.Len())

	for _, key := range m.prs.Keys() {
		pull, _ := m.prs.Get(key)
		out = append(out, keyedPR{key: key, pull: pull})
	}

	return out
}

type keyedPR struct {
	key  string
	pull *PR
}

func (m *MyPrs) ingestRounds() {
	if m.file == nil {
		return
	}

	changed := false

	for _, listed := range m.listed() {
		if m.staleKeys[listed.key] {
			continue
		}

		entry, found := m.file.PRs.Get(listed.key)
		if !found {
			continue
		}

		if m.ingestOne(listed.key, listed.pull, entry) {
			changed = true
		}
	}

	if changed {
		m.save()
		m.bump()
	}
}

func (m *MyPrs) ingestOne(key string, pull *PR, entry *Entry) bool {
	delete(m.ignored, key)

	listed := map[string]bool{}
	open := map[string]bool{}
	settled := map[string]bool{}

	for _, thread := range pull.Threads {
		listed[thread.ID] = true

		if thread.Resolved {
			settled[thread.ID] = true
		} else {
			open[thread.ID] = true
		}
	}

	kept := []*Proposal{}

	for _, proposal := range entry.Proposals {
		if open[proposal.ThreadID] {
			kept = append(kept, proposal)
			// A cut-off thread list says nothing about a thread that is not on it.
		} else if pull.Partial {
			if !listed[proposal.ThreadID] {
				kept = append(kept, proposal)
			}
		}
	}

	changed := len(kept) != len(entry.Proposals)

	kept, taken := m.takeReplies(key, entry, kept, open, settled)
	if taken {
		changed = true
	}

	if changed {
		entry.Proposals = kept
	}

	return changed
}

func (m *MyPrs) takeReplies(key string, entry *Entry, kept []*Proposal,
	open, settled map[string]bool,
) ([]*Proposal, bool) {
	raw, newest := m.repliesOf(entry)
	if newest == nil {
		return kept, false
	}

	replies := AcceptReplies(raw, open, settled)
	if replies.Dropped > 0 {
		m.ignored[key] = replies.Dropped
	}

	changed := takeSummary(newest, AcceptSummary(raw))

	for _, accepted := range replies.Accepted {
		fresh := &Proposal{
			ThreadID: accepted.ThreadID, Text: accepted.Text, State: StateProposed,
			Error: nil, LaunchAt: newest.At, TriedAt: nil,
		}

		index := slices.IndexFunc(kept, func(p *Proposal) bool {
			return p.ThreadID == accepted.ThreadID
		})

		switch {
		case index == -1:
			kept = append(kept, fresh)
		case replaceable(kept[index], newest.At):
			fresh.TriedAt = kept[index].TriedAt
			kept[index] = fresh
		default:
			continue
		}

		changed = true
	}

	return kept, changed
}

func takeSummary(launch *Launch, summary *string) bool {
	if summary == nil {
		return false
	}

	if launch.Summary != nil {
		if *launch.Summary == *summary {
			return false
		}
	}

	launch.Summary = summary

	return true
}

func replaceable(proposal *Proposal, launchAt float64) bool {
	if proposal.LaunchAt >= launchAt {
		return false
	}

	switch proposal.State {
	case StateReplied, StatePosted:
		return false
	}

	return true
}

func (m *MyPrs) repliesOf(entry *Entry) (any, *Launch) {
	if len(entry.Launches) == 0 {
		return nil, nil
	}

	newest := entry.Launches[len(entry.Launches)-1]
	if !m.owned(newest.Worktree) {
		return nil, nil
	}

	at := m.deps.RepliesAt(newest.Worktree)
	if at == nil {
		return nil, nil
	}

	if *at <= newest.At {
		return nil, nil
	}

	content, ok := m.deps.ReadFile(filepath.Join(newest.Worktree, ConnFolder, RepliesFile))
	if !ok {
		return nil, nil
	}

	if len(content) > MaxRepliesFileBytes {
		return nil, nil
	}

	parsed, err := js.Parse([]byte(content))
	if err != nil {
		parsed = nil
	}

	return parsed, newest
}

func (m *MyPrs) askRounds() {
	if m.file == nil {
		return
	}

	for _, listed := range m.listed() {
		if m.staleKeys[listed.key] {
			continue
		}

		entry, _ := m.file.PRs.Get(listed.key)
		m.askOne(listed.key, listed.pull, entry)
	}
}

func (m *MyPrs) askOne(key string, pull *PR, entry *Entry) {
	if entry == nil {
		return
	}

	if len(entry.Launches) == 0 {
		return
	}

	launch := entry.Launches[len(entry.Launches)-1]
	if !launch.Armed {
		return
	}

	if !m.permitted(pull.Repo) {
		return
	}

	now := m.now()
	// gh gives up after 30 s on a comment GitHub may have taken, so a try may have landed.
	tried := triedFor(launch, pull.HeadSha)

	if tried != nil {
		if m.askLanded(pull, tried) {
			delete(m.askError, key)
			m.asked(launch, pull.HeadSha, tried.FirstAt)
			m.bump()

			return
		}
	}

	facts, wait := m.askFacts(launch, pull, now)
	if wait {
		return
	}

	m.askIfDue(key, pull, launch, tried, facts, now)
}

func triedFor(launch *Launch, head string) *AskTry {
	if launch.AskTry == nil {
		return nil
	}

	if launch.AskTry.Sha != head {
		return nil
	}

	return launch.AskTry
}

func (m *MyPrs) asked(launch *Launch, head string, at float64) {
	sha := head
	when := at
	launch.AskedSha = &sha
	launch.AskedAt = &when
	launch.Armed = false

	m.save()
}

func (m *MyPrs) askFacts(launch *Launch, pull *PR, now float64) (RoundFacts, bool) {
	live := m.deps.Sessions()
	m.markSeen(live)
	session := launchSession(live, launch)

	if m.notPasted(launch, session) {
		if pull.HeadSha != launch.HeadSha {
			launch.Armed = false

			m.save()
		}

		return RoundFacts{}, true
	}

	facts := m.roundFacts(launch, session, now)

	if m.endedUnpushed(facts, pull, now) {
		launch.Armed = false

		m.save()

		return RoundFacts{}, true
	}

	return facts, false
}

func (m *MyPrs) notPasted(launch *Launch, session *sessions.LiveSession) bool {
	if !launch.Manual {
		return false
	}

	if session != nil {
		return false
	}

	return !m.seen[launch]
}

func (m *MyPrs) endedUnpushed(facts RoundFacts, pull *PR, now float64) bool {
	if !RoundOver(facts) {
		return false
	}

	if pull.HeadSha != facts.Launch.HeadSha {
		return false
	}

	last := math.Inf(-1)
	if at, found := m.lastWorked[facts.Launch]; facts.SessionGone && found {
		last = at
	}

	if facts.RepliesAt != nil {
		last = math.Max(last, *facts.RepliesAt)
	}

	start := now
	if m.lastPollStart != nil {
		start = *m.lastPollStart
	}

	return start-last >= AskGapMs
}

func (m *MyPrs) askIfDue(key string, pull *PR, launch *Launch, tried *AskTry,
	facts RoundFacts, now float64,
) {
	lastAsk := math.Inf(-1)
	if at, found := m.lastAsk[key]; found {
		lastAsk = at
	}

	if tried != nil {
		lastAsk = math.Max(lastAsk, tried.At)
	}

	if !AskDue(AskFacts{RoundFacts: facts, PR: pull, LastAskAt: lastAsk, Now: now}) {
		return
	}

	if tried != nil {
		if tried.Tries >= MaxAskTries {
			return
		}
	}

	m.lastAsk[key] = now
	next := &AskTry{Sha: pull.HeadSha, At: now, FirstAt: now, Tries: 1}

	if tried != nil {
		next.FirstAt = tried.FirstAt
		next.Tries = tried.Tries + 1
	}

	launch.AskTry = next

	m.save()

	var err error

	m.outside(func() { err = m.deps.Writes.TriggerReview(m.ctx, pull.Repo, pull.Number) })

	if err != nil {
		m.askError[key] = askFailure{sha: pull.HeadSha, text: message(err)}
		m.bump()

		return
	}

	m.bump()

	delete(m.askError, key)
	m.asked(launch, pull.HeadSha, launch.AskTry.FirstAt)
}

func (m *MyPrs) roundFacts(launch *Launch, session *sessions.LiveSession, now float64,
) RoundFacts {
	facts := RoundFacts{
		Launch: launch, SessionGone: false, SessionIdle: false, SessionWaiting: false,
		QuietMs: 0, RepliesAt: nil,
	}

	if session == nil {
		facts.SessionGone = m.sessionGone(launch, now)
	} else {
		facts.SessionIdle = session.Status == sessionIdle
		facts.SessionWaiting = session.Status == "waiting"

		if since, found := m.idleSince[launch]; found {
			facts.QuietMs = now - since
		}
	}

	if m.owned(launch.Worktree) {
		facts.RepliesAt = m.deps.RepliesAt(launch.Worktree)
	}

	return facts
}

func (m *MyPrs) sessionGone(launch *Launch, now float64) bool {
	if m.resumeHeld(now) {
		return false
	}

	if m.seen[launch] {
		return true
	}

	return now-launch.At >= appearMs
}

func (m *MyPrs) resumeHeld(now float64) bool {
	settledAt, settled := m.deps.Settled()
	if !settled {
		return true
	}

	return now-settledAt < appearMs
}

func (m *MyPrs) askLanded(pull *PR, tried *AskTry) bool {
	if m.me == nil {
		return false
	}

	for _, comment := range pull.Comments {
		if !IsOwnAsk(comment, *m.me, m.deps.Config.GreptileTrigger) {
			continue
		}

		if comment.At >= tried.FirstAt-AskSkewMs {
			return true
		}
	}

	return false
}

func isLaunchSession(session sessions.LiveSession, launch *Launch) bool {
	if session.Name != launch.Name {
		return false
	}

	return reviews.Within(reviews.Real(session.Cwd), reviews.Real(launch.Worktree))
}

func launchSession(live []sessions.LiveSession, launch *Launch) *sessions.LiveSession {
	for index := range live {
		if isLaunchSession(live[index], launch) {
			return &live[index]
		}
	}

	return nil
}

func (m *MyPrs) markSeen(live []sessions.LiveSession) {
	if m.file == nil {
		return
	}

	now := m.now()

	for _, key := range m.file.PRs.Keys() {
		entry, _ := m.file.PRs.Get(key)

		for _, launch := range entry.Launches {
			session := launchSession(live, launch)
			if session != nil {
				m.seen[launch] = true
			}

			if session == nil {
				delete(m.idleSince, launch)
			} else if session.Status != sessionIdle {
				delete(m.idleSince, launch)
				m.lastWorked[launch] = now
			} else if _, found := m.idleSince[launch]; !found {
				m.idleSince[launch] = now
				m.lastWorked[launch] = now
				m.noteWrapUp(launch)
			}
		}
	}
}

// owned keeps the file, which is only a record, from deciding what git is pointed at.
func (m *MyPrs) owned(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}

	root := reviews.Real(absolute(filepath.Join(m.deps.DataDir, "myprs")))
	resolved := reviews.Real(absolute(path))

	if resolved == root {
		return false
	}

	return reviews.Within(resolved, root)
}

func absolute(path string) string {
	out, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}

	return out
}

type openRound struct {
	name string
	over bool
}

func (m *MyPrs) openSession(pull *PR, entry *Entry, live []sessions.LiveSession, now float64,
) *openRound {
	if launch := liveLaunch(entry, live); launch != nil {
		session := launchSession(live, launch)

		over := false
		if launch.Armed {
			over = RoundOver(m.roundFacts(launch, session, now))
		} else if session != nil {
			over = session.Status == sessionIdle
		}

		return &openRound{name: launch.Name, over: over}
	}

	if session := m.liveRound(pull, live); session != nil {
		return &openRound{name: session.Name, over: false}
	}

	return nil
}

// liveLaunch matches the name and the worktree: self-web-12-3 alone is two PRs.
func liveLaunch(entry *Entry, live []sessions.LiveSession) *Launch {
	if entry == nil {
		return nil
	}

	for _, launch := range entry.Launches {
		if launchSession(live, launch) != nil {
			return launch
		}
	}

	return nil
}

func (m *MyPrs) liveRound(pull *PR, live []sessions.LiveSession) *sessions.LiveSession {
	base, err := m.deps.Config.Self.Name(pull.Repo, pull.Number, 1)
	if err != nil {
		return nil
	}

	folder, err := Folder(m.deps.DataDir, pull.Repo, pull.Number)
	if err != nil {
		return nil
	}

	folder = reviews.Real(folder)

	for index := range live {
		session := &live[index]
		if !roundNamed(session.Name, base) {
			continue
		}

		if reviews.Within(reviews.Real(session.Cwd), folder) {
			return session
		}
	}

	return nil
}

func roundNamed(name, base string) bool {
	if name == base {
		return true
	}

	rest, found := strings.CutPrefix(name, base+"-")
	if !found {
		return false
	}

	return digits.MatchString(rest)
}
