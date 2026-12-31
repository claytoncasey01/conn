package myprs

import (
	"github.com/claytoncasey01/conn/internal/reviews"
	"github.com/claytoncasey01/conn/internal/sessions"
)

const (
	// maxWrapUpMs is the longest a round's last message takes after its replies file is written.
	maxWrapUpMs = 5 * 60_000
)

type dueClose struct {
	launch *Launch
	rowID  string
	facts  reviews.CloseFacts
}

func (m *MyPrs) startCloses(live []sessions.LiveSession, now float64) {
	if m.file == nil {
		return
	}

	// A quit cancels before it stops the sessions, so those it stops are not taken as finished.
	if m.ctx.Err() != nil {
		return
	}

	m.markGone(live, now)

	if m.closing {
		return
	}

	if !m.scope().CloseFinished {
		return
	}

	due := m.dueCloses(live, now)
	if len(due) == 0 {
		return
	}

	m.closing = true

	m.spawn(func() {
		defer func() { m.closing = false }()

		for _, one := range due {
			m.closeRound(one)
		}
	})
}

// markGone records the rounds whose session ended, so one reopened from History is left alone.
func (m *MyPrs) markGone(live []sessions.LiveSession, now float64) {
	changed := false

	for _, launch := range m.openLaunches() {
		if m.sessionGone(launch, now) && launchSession(live, launch) == nil {
			m.markClosed(launch, now)

			changed = true
		}
	}

	if changed {
		m.save()
	}
}

func (m *MyPrs) markClosed(launch *Launch, now float64) {
	launch.ClosedAt = &now
	delete(m.nextLook, launch)
	delete(m.wrappedUp, launch)
}

// noteWrapUp keeps when a session first went idle with its round's file written, so an answer it
// gives later is told apart from the round's own last message.
func (m *MyPrs) noteWrapUp(launch *Launch) {
	if _, noted := m.wrappedUp[launch]; noted || launch.ClosedAt != nil {
		return
	}

	if !m.owned(launch.Worktree) {
		return
	}

	at := m.deps.RepliesAt(launch.Worktree)
	if at != nil && *at > launch.At {
		m.wrappedUp[launch] = m.idleSince[launch]
	}
}

func (m *MyPrs) openLaunches() []*Launch {
	open := []*Launch{}

	for _, key := range m.file.PRs.Keys() {
		entry, _ := m.file.PRs.Get(key)

		for _, launch := range entry.Launches {
			if launch.ClosedAt == nil {
				open = append(open, launch)
			}
		}
	}

	return open
}

func (m *MyPrs) dueCloses(live []sessions.LiveSession, now float64) []dueClose {
	due := []dueClose{}

	for _, launch := range m.openLaunches() {
		since, idle := m.idleSince[launch]
		if !idle {
			continue
		}

		if now-since < AskGapMs || now < m.nextLook[launch] {
			continue
		}

		session := launchSession(live, launch)
		if session == nil || !m.owned(launch.Worktree) {
			continue
		}

		m.nextLook[launch] = now + reviews.LookAgainMs

		facts := m.closeFacts(launch, session, now)
		if reviews.CloseDecision(facts) != reviews.DecisionClose {
			continue
		}

		due = append(due, dueClose{launch: launch, rowID: reviews.RowID(session), facts: facts})
	}

	return due
}

// closeFacts takes the input box as empty: it is read only once the rest says to close.
func (m *MyPrs) closeFacts(launch *Launch, session *sessions.LiveSession, now float64,
) reviews.CloseFacts {
	round := m.roundFacts(launch, session, now)
	over := RoundOver(round)
	since := m.idleSince[launch]

	m.noteWrapUp(launch)
	// A session that worked on after its round has an answer to read, so it gets the usual wait.
	finished := over && m.wrappedUp[launch] == since && since-*round.RepliesAt <= maxWrapUpMs

	return reviews.CloseFacts{
		IdleForMs: round.QuietMs, InputEmpty: true, ReviewedSinceLaunch: over,
		Finished: finished,
		AfterMs:  m.deps.Config.CloseAfterMs, CapMs: m.deps.Config.CloseCapMs,
	}
}

func (m *MyPrs) closeRound(due dueClose) {
	var input string

	m.outside(func() { input = m.deps.InputState(m.ctx, due.rowID) })

	due.facts.InputEmpty = input == reviews.InputEmpty
	if reviews.CloseDecision(due.facts) != reviews.DecisionClose {
		return
	}

	session := launchSession(m.deps.Sessions(), due.launch)
	if session == nil || session.Status != sessionIdle || reviews.RowID(session) != due.rowID {
		return
	}

	var (
		code int
		why  string
	)

	m.outside(func() { code, why = m.deps.CloseWorkspace(m.ctx, due.rowID) })

	if !reviews.WasClosed(code, why, m.logf) {
		return
	}

	m.markClosed(due.launch, m.now())
	m.save()
	m.bump()
}
