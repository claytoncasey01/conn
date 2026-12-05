// Package reviews is the Reviews tab: review sources, states and review sessions.
package reviews

import (
	"slices"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

// The states a row is in, in the order the list shows them.
const (
	StateRereview  = "rereview"
	StateReady     = "ready"
	StateNew       = "new"
	StateReviewing = "reviewing"
	StateWaiting   = "waiting"
	StateDone      = "done"
)

const (
	reviewApproved  = "APPROVED"
	reviewPending   = "PENDING"
	reviewCommented = "COMMENTED"
)

// How a PR stopped being open.
const (
	EndedMerged = "merged"
	EndedClosed = "closed"
	endedGone   = "gone"
)

const (
	askedGitHub = "github"
	askedSlack  = "slack"
)

const endedKeepMs = 24 * 3_600_000

// Review is one review on a PR; the caller passes only the latest per author.
type Review struct {
	Author      string  `json:"author"`
	State       string  `json:"state"`
	Commit      string  `json:"commit"`
	SubmittedAt float64 `json:"submittedAt"`
}

// PR is what GitHub says about one pull request.
type PR struct {
	Repo        string   `json:"repo"`
	Number      int64    `json:"number"`
	Title       string   `json:"title"`
	Author      string   `json:"author"`
	AuthorIsBot bool     `json:"authorIsBot"`
	URL         string   `json:"url"`
	BaseRef     string   `json:"baseRef"`
	HeadSha     string   `json:"headSha"`
	IsDraft     bool     `json:"isDraft"`
	CreatedAt   float64  `json:"createdAt"`
	UpdatedAt   float64  `json:"updatedAt"`
	Checks      string   `json:"checks"`
	Requested   []string `json:"requested"`
	Reviews     []Review `json:"reviews"`
	Ended       *string  `json:"ended"`
	EndedAt     *float64 `json:"endedAt"`
}

// Sources are the review sources that are on; a PR is listed only when one of them lists it.
type Sources struct {
	Requested bool
	Channels  []string
	DMs       bool
	AllOpen   bool
}

// RowSession is the live review session of a row.
type RowSession struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// DeriveContext is what a row is derived against besides the PR and its record.
type DeriveContext struct {
	Me      string
	Sources Sources
	Session *RowSession
	Now     float64
	ReadAt  float64
}

// Row is one PR as the Reviews tab lists it.
type Row struct {
	Key       string      `json:"key"`
	Repo      string      `json:"repo"`
	NoClone   *string     `json:"noClone"`
	Number    int64       `json:"number"`
	Title     string      `json:"title"`
	Author    string      `json:"author"`
	URL       string      `json:"url"`
	BaseRef   string      `json:"baseRef"`
	State     string      `json:"state"`
	ReAsked   *string     `json:"reAsked"`
	Updated   bool        `json:"updated"`
	SlackURL  *string     `json:"slackUrl"`
	DMURL     *string     `json:"dmUrl"`
	InChannel bool        `json:"inChannel"`
	Checks    string      `json:"checks"`
	CreatedAt float64     `json:"createdAt"`
	UpdatedAt float64     `json:"updatedAt"`
	Ended     *string     `json:"ended"`
	Session   *RowSession `json:"session"`
	Launches  int         `json:"launches"`
	Draft     *DraftView  `json:"draft"`
	Stale     bool        `json:"stale,omitempty"`
}

func same(first, second string) bool {
	lower := strings.ToLower(first)

	return lower == strings.ToLower(second)
}

func keyOf(repo string, number int64) string {
	return strings.ToLower(repo) + "#" + strconv.FormatInt(number, 10)
}

func mine(pr *PR, me string) *Review {
	for index := range pr.Reviews {
		review := &pr.Reviews[index]
		if !same(review.Author, me) {
			continue
		}

		if review.State == reviewPending {
			continue
		}

		return review
	}

	return nil
}

func requestsMe(pr *PR, me string) bool {
	return slices.ContainsFunc(pr.Requested, func(login string) bool { return same(login, me) })
}

type listed struct {
	byRequest bool
	post      *SlackPost
	dm        *DMPost
}

func listedBy(pull *PR, tracking *Entry, ctx *DeriveContext) listed {
	src := ctx.Sources
	out := listed{byRequest: false, post: nil, dm: nil}

	if src.Requested {
		if tracking.Requested {
			out.byRequest = true
		} else {
			out.byRequest = requestsMe(pull, ctx.Me)
		}
	}

	if src.Channels != nil {
		if tracking.Slack != nil {
			channel := tracking.Slack.Channel
			if channel == nil {
				out.post = tracking.Slack
			} else if slices.Contains(src.Channels, *channel) {
				out.post = tracking.Slack
			}
		}
	}

	if src.DMs {
		out.dm = tracking.DM
	}

	return out
}

func (l listed) any(allOpen bool) bool {
	if l.byRequest {
		return true
	}

	if l.post != nil {
		return true
	}

	if l.dm != nil {
		return true
	}

	return allOpen
}

func shownEnded(pull *PR, tracking *Entry, latest *Review, now float64) bool {
	if pull.Ended == nil {
		return !pull.IsDraft
	}

	tracked := tracking.Slack != nil
	if tracking.DM != nil {
		tracked = true
	}

	if len(tracking.Launches) > 0 {
		tracked = true
	}

	if latest != nil {
		tracked = true
	}

	if !tracked {
		return false
	}

	if pull.EndedAt == nil {
		return false
	}

	return now-*pull.EndedAt < endedKeepMs
}

func headMoved(pull *PR, latest *Review) bool {
	if pull.Ended != nil {
		return false
	}

	if latest == nil {
		return false
	}

	return latest.Commit != pull.HeadSha
}

// DeriveRow is whether a PR is listed, and in which state; nil when it is not listed.
func DeriveRow(pull *PR, tracking *Entry, ctx *DeriveContext, key string) *Row {
	if same(pull.Author, ctx.Me) {
		return nil
	}

	latest := mine(pull, ctx.Me)
	listing := listedBy(pull, tracking, ctx)

	if !listing.any(ctx.Sources.AllOpen) {
		return nil
	}

	if !shownEnded(pull, tracking, latest, ctx.Now) {
		return nil
	}

	updated := headMoved(pull, latest)
	state, reAsked := stateOf(pull, tracking, ctx, latest, listing)

	row := &Row{
		Key: key, Repo: pull.Repo, NoClone: nil, Number: pull.Number, Title: pull.Title,
		Author: pull.Author, URL: pull.URL, BaseRef: pull.BaseRef, State: state, ReAsked: reAsked,
		Updated: updated, SlackURL: nil, DMURL: nil, InChannel: false, Checks: pull.Checks,
		CreatedAt: pull.CreatedAt, UpdatedAt: pull.UpdatedAt, Ended: pull.Ended,
		Session: ctx.Session, Launches: len(tracking.Launches),
		Draft: draftViewOf(tracking, pull), Stale: false,
	}

	if listing.post != nil {
		row.SlackURL = &listing.post.Permalink
	}

	if listing.dm != nil {
		row.DMURL = &listing.dm.Permalink
	}

	row.InChannel = ctx.Sources.Channels == nil
	if listing.byRequest {
		row.InChannel = true
	}

	if listing.post != nil {
		row.InChannel = true
	}

	if listing.dm != nil {
		row.InChannel = true
	}

	return row
}

func stateOf(
	pull *PR, tracking *Entry, ctx *DeriveContext, latest *Review, listing listed,
) (string, *string) {
	if pull.Ended != nil {
		return StateDone, nil
	}

	if waitsForPost(tracking) {
		return StateReady, nil
	}

	if ctx.Session != nil {
		return StateReviewing, nil
	}

	if sent := postedUnread(tracking, ctx); sent != nil {
		return reviewedState(tracking, listing, sent)
	}

	if latest == nil {
		return StateNew, nil
	}

	if requestsMe(pull, ctx.Me) {
		asked := askedGitHub

		return StateRereview, &asked
	}

	return reviewedState(tracking, listing, latest)
}

func reviewedState(tracking *Entry, listing listed, latest *Review) (string, *string) {
	if latest.State != reviewApproved {
		if askedSince(tracking, listing, latest.SubmittedAt) {
			asked := askedSlack

			return StateRereview, &asked
		}
	}

	if latest.State == reviewApproved {
		return StateDone, nil
	}

	return StateWaiting, nil
}

func postedUnread(tracking *Entry, ctx *DeriveContext) *Review {
	launch := draftLaunch(tracking)
	if launch == nil {
		return nil
	}

	if !liveDraft(launch) {
		return nil
	}

	draft := launch.Draft
	if anyOf(draft.PostedAt == nil, draft.PostedVerdict == nil) {
		return nil
	}

	if *draft.PostedAt < ctx.ReadAt {
		return nil
	}

	state := reviewCommented
	if *draft.PostedVerdict == VerdictApprove {
		state = reviewApproved
	}

	return &Review{
		Author: ctx.Me, State: state, Commit: draft.Commit, SubmittedAt: *draft.PostedAt,
	}
}

func askedSince(tracking *Entry, listing listed, since float64) bool {
	if listing.post != nil {
		if tracking.SlackAskAt != nil {
			if *tracking.SlackAskAt > since {
				return true
			}
		}
	}

	if listing.dm != nil {
		if tracking.DMLastAt != nil {
			if *tracking.DMLastAt > since {
				return true
			}
		}
	}

	return false
}

func stateOrder(state string) float64 {
	order := []string{
		StateRereview, StateReady, StateNew, StateReviewing, StateWaiting, StateDone,
	}

	return float64(slices.Index(order, state))
}

// SortRows is re-reviews first, then ready, new, reviewing, waiting, done.
func SortRows(rows []*Row) []*Row {
	sorted := slices.Clone(rows)

	js.Sort(sorted, func(first, second *Row) float64 {
		byState := stateOrder(first.State) - stateOrder(second.State)
		if byState != 0 {
			return byState
		}

		return second.UpdatedAt - first.UpdatedAt
	})

	return sorted
}
