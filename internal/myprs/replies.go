package myprs

import (
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/reviews"
)

const (
	// RepliesPerRead is the most entries taken from one read of the file.
	RepliesPerRead = 50
	// MaxRepliesFileBytes is the largest file that is read at all.
	MaxRepliesFileBytes  = 256 * 1024
	maxRoundSummaryUnits = 8000
	// ConnFolder is the worktree's folder of Conn's own files.
	ConnFolder = ".conn"
	// RepliesFile is the file in ConnFolder a Self-Review session writes its replies to.
	RepliesFile = "replies.json"
)

// Accepted is an entry of the file that may become a proposal.
type Accepted struct {
	ThreadID string `json:"threadId"`
	Text     string `json:"text"`
}

// Replies are what one read of the file gives: the entries taken, and how many were not.
type Replies struct {
	Accepted []Accepted `json:"accepted"`
	Dropped  int        `json:"dropped"`
}

// AcceptReplies are the entries of the replies file that may become proposals.
func AcceptReplies(raw any, open, settled map[string]bool) Replies {
	out := Replies{Accepted: []Accepted{}, Dropped: 0}

	threads, isList := field(raw, "threads").([]any)
	if !isList {
		return out
	}

	seen := map[string]bool{}
	passed := 0

	for _, value := range threads {
		if len(out.Accepted)+passed >= RepliesPerRead {
			break
		}

		threadID, cleaned, ok := replyEntry(value, seen)
		if !ok {
			continue
		}

		if settled[threadID] {
			seen[threadID] = true
			passed++

			continue
		}

		if !open[threadID] {
			continue
		}

		seen[threadID] = true
		out.Accepted = append(out.Accepted, Accepted{ThreadID: threadID, Text: cleaned})
	}

	out.Dropped = len(threads) - len(out.Accepted) - passed

	return out
}

// AcceptSummary is the round's private summary from the replies file, nil when none.
func AcceptSummary(raw any) *string {
	body, isText := text(field(raw, "summary"))
	if !isText {
		return nil
	}

	cleaned := CleanMultiline(body, noCut)
	if strings.TrimSpace(cleaned) == "" {
		return nil
	}

	if js.Len(cleaned) > maxRoundSummaryUnits {
		return nil
	}

	return &cleaned
}

func replyEntry(value any, seen map[string]bool) (string, string, bool) {
	if object(value) == nil {
		return "", "", false
	}

	threadID, isID := text(field(value, "threadId"))
	body, isText := text(field(value, "text"))

	if !isID {
		return "", "", false
	}

	if seen[threadID] {
		return "", "", false
	}

	if !isText {
		return "", "", false
	}

	cleaned := CleanMultiline(body, noCut)
	if js.Len(cleaned) > reviews.MaxCommentUnits {
		return "", "", false
	}

	return threadID, cleaned, true
}
