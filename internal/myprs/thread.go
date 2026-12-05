package myprs

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/reviews"
)

const (
	textDryThread  = "dry run (CONN_MYPRS_DRY): nothing was posted or resolved"
	textNotPosted  = "the reply is posted, but the thread was not resolved: "
	codeBadGateway = http.StatusBadGateway
)

type threadClick struct {
	repo, key, threadID, body, guard string
	number                           float64
	file                             *File
}

// Thread is POST AND RESOLVE or RESOLVE pressed for one thread; refusals come before a write.
func (m *MyPrs) Thread(ctx context.Context, repo, number, threadID, body any) reviews.Reply {
	click, refusal := threadInputs(repo, number, threadID, body)
	if refusal != nil {
		return *refusal
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.dry() {
		return reply("ok", false, "error", textDryThread)
	}

	if refused := m.threadRefusal(&click); refused != nil {
		return *refused
	}

	m.threadBusy[click.guard] = true
	defer delete(m.threadBusy, click.guard)

	onThread, refused := m.readThread(ctx, click)
	if refused != nil {
		return *refused
	}

	return m.writeThread(ctx, click, onThread)
}

func threadInputs(repo, number, threadID, body any) (threadClick, *reviews.Reply) {
	name, count, refusal := prOf(repo, number)
	if refusal != nil {
		return threadClick{}, refusal
	}

	threadText, isText := threadID.(string)
	if !isText {
		refused := bad(http.StatusBadRequest, "not a thread id")

		return threadClick{}, &refused
	}

	if !ThreadID.MatchString(threadText) {
		refused := bad(http.StatusBadRequest, "not a thread id")

		return threadClick{}, &refused
	}

	raw, isText := body.(string)
	if !isText {
		refused := bad(http.StatusBadRequest, "the reply must be text")

		return threadClick{}, &refused
	}

	cleaned := CleanMultiline(raw, noCut)
	if js.Len(cleaned) > reviews.MaxCommentUnits {
		refused := bad(http.StatusBadRequest,
			"the reply is over "+js.Number(reviews.MaxCommentUnits)+" characters")

		return threadClick{}, &refused
	}

	key := EntryKey(name, count)

	return threadClick{
		repo: name, key: key, threadID: threadText, body: cleaned, guard: key + ":" + threadText,
		number: count, file: nil,
	}, nil
}

func (m *MyPrs) threadRefusal(click *threadClick) *reviews.Reply {
	if refused := m.gate(click.repo); refused != "" {
		refusal := bad(http.StatusConflict, refused)

		return &refusal
	}

	pull, found := m.prs.Get(click.key)
	if !found {
		refusal := bad(http.StatusNotFound, "that PR is not in the list, or is not open")

		return &refusal
	}

	if m.file == nil {
		refusal := bad(http.StatusNotFound, "that PR is not in the list, or is not open")

		return &refusal
	}

	click.file = m.file

	if pull.Fork {
		refusal := bad(http.StatusConflict,
			"fork PR: only a PR from a branch of the repo itself is handled here")

		return &refusal
	}

	index := slices.IndexFunc(pull.Threads, func(t Thread) bool { return t.ID == click.threadID })
	if index == -1 {
		refusal := bad(http.StatusConflict, "that thread is not an unresolved thread of this PR")

		return &refusal
	}

	if pull.Threads[index].Resolved {
		refusal := bad(http.StatusConflict, "that thread is not an unresolved thread of this PR")

		return &refusal
	}

	return m.clickedSoon(click)
}

func (m *MyPrs) clickedSoon(click *threadClick) *reviews.Reply {
	now := m.now()
	refusal := bad(http.StatusConflict, "this thread was just clicked: give it a few seconds")

	if m.threadBusy[click.guard] {
		return &refusal
	}

	if last, found := m.threadAt[click.guard]; found {
		if now-last < threadGapMs {
			return &refusal
		}
	}

	for guard, at := range m.threadAt {
		if now-at >= threadGapMs {
			delete(m.threadAt, guard)
		}
	}

	m.threadAt[click.guard] = now

	return nil
}

func (m *MyPrs) readThread(ctx context.Context, click threadClick) (bool, *reviews.Reply) {
	var (
		login string
		info  *ThreadInfo
		err   error
	)

	if m.me != nil {
		login = *m.me
	}

	m.outside(func() {
		if login == "" {
			login = m.deps.Config.Me
		}

		if login == "" {
			login, err = m.deps.Gh.Login(ctx)
			if err != nil {
				return
			}
		}

		info, err = m.deps.Gh.ThreadInfo(ctx, click.threadID)
	})

	if err != nil {
		refusal := bad(codeBadGateway, "could not read the thread from GitHub: "+message(err))

		return false, &refusal
	}

	if why := threadMismatch(info, click, login); why != "" {
		refusal := bad(http.StatusConflict, why)

		return false, &refusal
	}

	return m.alreadyReplied(info, click, login), nil
}

func threadMismatch(info *ThreadInfo, click threadClick, login string) string {
	if !sameLogin(info.Repo, click.repo) {
		return "that thread is not on this PR"
	}

	if info.Number != click.number {
		return "that thread is not on this PR"
	}

	if info.State != "OPEN" {
		return "that PR is not open any more"
	}

	if info.Author == "" {
		return "that PR is not yours"
	}

	if !sameLogin(info.Author, login) {
		return "that PR is not yours"
	}

	if info.Resolved {
		return "that thread is already resolved"
	}

	return ""
}

func (m *MyPrs) alreadyReplied(info *ThreadInfo, click threadClick, login string) bool {
	body := js.Trim(click.body)
	if body == "" {
		return false
	}

	mine := func(by, text string) bool {
		if !sameLogin(by, login) {
			return false
		}

		return js.Trim(strings.ReplaceAll(text, "\r\n", "\n")) == body
	}

	if info.Last != nil {
		if mine(info.Last.By, info.Last.Body) {
			return true
		}
	}

	triedAt := m.triedAt(click)
	if triedAt == nil {
		return false
	}

	for _, comment := range info.Recent {
		if comment.At == nil {
			continue
		}

		if *comment.At < *triedAt-AskSkewMs {
			continue
		}

		if mine(comment.By, comment.Body) {
			return true
		}
	}

	return false
}

func (m *MyPrs) triedAt(click threadClick) *float64 {
	entry, found := click.file.PRs.Get(click.key)
	if !found {
		return nil
	}

	for _, proposal := range entry.Proposals {
		if proposal.ThreadID == click.threadID {
			return proposal.TriedAt
		}
	}

	return nil
}

func (m *MyPrs) proposal(click threadClick) *Proposal {
	entry := TrackOf(click.file, click.key, m.now())

	for _, proposal := range entry.Proposals {
		if proposal.ThreadID == click.threadID {
			return proposal
		}
	}

	made := &Proposal{
		ThreadID: click.threadID, Text: click.body, State: StateProposed, Error: nil,
		LaunchAt: 0, TriedAt: nil,
	}
	entry.Proposals = append(entry.Proposals, made)

	return made
}

func (m *MyPrs) threadFailed(click threadClick, why, state string) reviews.Reply {
	proposal := m.proposal(click)
	if state != "" {
		proposal.State = state
	}

	proposal.Error = &why

	m.save()
	m.bump()

	return reply("ok", false, "error", why)
}

func (m *MyPrs) replied(click threadClick) {
	proposal := m.proposal(click)
	proposal.State = StateReplied
	proposal.Text = click.body
	proposal.Error = nil
	proposal.TriedAt = nil

	m.save()
}

func (m *MyPrs) writeThread(ctx context.Context, click threadClick, onThread bool,
) reviews.Reply {
	if gone := m.gate(click.repo); gone != "" {
		return bad(http.StatusConflict, gone)
	}

	if refused := m.postReply(ctx, click, onThread); refused != nil {
		return *refused
	}

	if gone := m.gate(click.repo); gone != "" {
		if m.proposal(click).State == StateReplied {
			return m.threadFailed(click, textNotPosted+gone, "")
		}

		return m.threadFailed(click, gone, StateFailed)
	}

	var err error

	m.outside(func() { err = m.deps.Writes.ResolveThread(ctx, click.threadID) })

	if err != nil {
		why := message(err)
		if why == "" {
			why = "the resolve failed"
		}

		if m.proposal(click).State == StateReplied {
			return m.threadFailed(click, textNotPosted+why, "")
		}

		return m.threadFailed(click, why, StateFailed)
	}

	proposal := m.proposal(click)
	proposal.State = StatePosted
	proposal.Error = nil

	m.save()
	m.bump()

	return reply("ok", true)
}

func (m *MyPrs) postReply(ctx context.Context, click threadClick, onThread bool,
) *reviews.Reply {
	if onThread {
		if m.proposal(click).State != StateReplied {
			m.replied(click)

			return nil
		}
	}

	if click.body == "" {
		return nil
	}

	proposal := m.proposal(click)
	if proposal.State == StateReplied {
		return nil
	}

	if proposal.TriedAt == nil {
		now := m.now()
		proposal.TriedAt = &now

		m.save()
	}

	var err error

	m.outside(func() { err = m.deps.Writes.ReplyToThread(ctx, click.threadID, click.body) })

	if err != nil {
		why := message(err)
		if why == "" {
			why = "the reply failed"
		}

		failed := m.threadFailed(click, why, StateFailed)

		return &failed
	}

	m.replied(click)

	return nil
}
