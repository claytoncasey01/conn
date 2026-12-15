package transcript

import (
	"strings"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/js"
)

const (
	maxMessages          = 200
	maxMessageBytes      = 16 << 10
	maxConversationBytes = 256 << 10
)

// Message is visible text from one turn of the lead transcript.
type Message struct {
	Role string `json:"role"`
	At   js.Num `json:"at"`
	Text string `json:"text"`
}

// Conversation holds the newest messages in transcript order.
type Conversation struct {
	Messages []Message `json:"messages"`
	Earlier  bool      `json:"earlier"`
	bytes    int
	dropped  int
}

// Update is the newest messages, numbered from the transcript's first: From is the first of
// them, First the oldest message still kept.
type Update struct {
	From     int       `json:"from"`
	First    int       `json:"first"`
	Messages []Message `json:"messages"`
	Earlier  bool      `json:"earlier"`
}

// After is the messages numbered past after, or every kept one when after is not kept.
func (c *Conversation) After(after int) Update {
	start := after + 1 - c.dropped
	if start < 0 || start > len(c.Messages) {
		start = 0
	}

	return Update{
		From: c.dropped + start, First: c.dropped,
		Messages: append([]Message{}, c.Messages[start:]...), Earlier: c.Earlier,
	}
}

func typed(line *js.Object, prompt string) bool {
	return !truthy(line, "isCompactSummary") && !interrupted(prompt)
}

func (c *Conversation) add(role, body string, when float64) {
	body = js.Trim(body)
	if body == "" {
		return
	}

	if len(body) > maxMessageBytes {
		end := maxMessageBytes - len("…")
		for range utf8.UTFMax {
			if utf8.RuneStart(body[end]) {
				break
			}

			end--
		}

		body = body[:end] + "…"
	}

	for range maxMessages {
		if len(c.Messages) < maxMessages && c.bytes+len(body) <= maxConversationBytes {
			break
		}

		c.bytes -= len(c.Messages[0].Text)
		c.Messages[0] = Message{}
		c.Messages = c.Messages[1:]
		c.Earlier = true
		c.dropped++
	}

	message := Message{Role: role, At: js.Num(when), Text: strings.Clone(body)}
	c.Messages = append(c.Messages, message)
	c.bytes += len(body)
}
