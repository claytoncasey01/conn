package myprs

import "math"

func (m *MyPrs) draftRounds() {
	if m.file == nil {
		return
	}

	if m.dry() {
		return
	}

	channel := m.draftChannel()
	if channel == "" {
		return
	}

	for _, listed := range m.listed() {
		if m.staleKeys[listed.key] {
			continue
		}

		entry, found := m.file.PRs.Get(listed.key)
		if !found {
			continue
		}

		if !m.permitted(listed.pull.Repo) {
			continue
		}

		if m.draftDue(listed.key, listed.pull, entry, channel) {
			m.draftOne(listed.key, listed.pull, entry, channel)
		}
	}
}

func (m *MyPrs) draftChannel() string {
	current := m.scope()
	if offOf(current) != "" {
		return ""
	}

	if !current.Slack {
		return ""
	}

	if current.DraftChannel == nil {
		return ""
	}

	return *current.DraftChannel
}

func (m *MyPrs) draftDue(key string, pull *PR, entry *Entry, channel string) bool {
	if m.drafting[key] {
		return false
	}

	cfg := m.deps.Config
	if !ReadyFor(pull, AskedLaunch(entry.Launches, pull.HeadSha), cfg.FindingBots,
		cfg.GreptileBot) {
		return false
	}

	draft := entry.Draft
	if draft == nil {
		return true
	}

	if draft.Sha != pull.HeadSha {
		return true
	}

	if draft.State != DraftFailed {
		return false
	}

	if draft.Channel != "" {
		if draft.Channel != channel {
			return true
		}
	}

	if draft.Tries >= MaxDraftTries {
		return false
	}

	return m.now()-draft.At >= DraftRetryMs
}

func (m *MyPrs) draftOne(key string, pull *PR, entry *Entry, channel string) {
	m.drafting[key] = true
	sha := pull.HeadSha
	tries := 1

	if previous := entry.Draft; previous != nil {
		if previous.Sha == sha {
			switch previous.Channel {
			case "", channel:
				tries = previous.Tries + 1
			}
		}
	}

	round := 0.0
	for _, launch := range entry.Launches {
		round = math.Max(round, launch.Round)
	}

	body, err := DraftText(pull.Title, pull.URL, round)
	if err != nil {
		why := message(err)
		if why == "" {
			why = textDraftFailed
		}

		m.draftDone(key, entry, &SlackDraft{
			Sha: sha, Text: "", State: DraftFailed, Error: &why, At: 0, Tries: tries,
			Channel: channel,
		})

		return
	}

	m.spawn(func() {
		var result DraftResult

		m.outside(func() { result = m.deps.Draft(m.ctx, channel, body) })
		m.draftDone(key, entry, m.draftOutcome(result, &SlackDraft{
			Sha: sha, Text: body, State: DraftFailed, Error: nil, At: 0, Tries: tries,
			Channel: channel,
		}))
	})
}

func (m *MyPrs) draftOutcome(result DraftResult, draft *SlackDraft) *SlackDraft {
	if result.OK {
		m.record(moduleSlack, true, "My PRs saved a Slack draft")

		draft.State = DraftSaved

		return draft
	}

	if !result.Final {
		m.record(moduleSlack, false, "My PRs could not save a Slack draft")
	}

	why := Clean(result.Error, maxErrorUnits)
	if why == "" {
		why = textDraftFailed
	}

	draft.Error = &why

	if result.Final {
		draft.Tries = max(draft.Tries, MaxDraftTries)
	}

	return draft
}

func (m *MyPrs) draftDone(key string, entry *Entry, draft *SlackDraft) {
	defer func() {
		delete(m.drafting, key)
		m.bump()
	}()

	if m.file == nil {
		return
	}

	if current, found := m.file.PRs.Get(key); !found {
		return
	} else if current != entry {
		return
	}

	draft.At = m.now()
	entry.Draft = draft

	m.save()
}
