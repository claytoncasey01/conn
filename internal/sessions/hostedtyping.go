package sessions

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/pty"
)

// An Enter never sends anything but the message, nor lands on a dialog that came up meanwhile.

const (
	// Sent only to a program that asked for them (mode 2004); Claude Code does.
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	enterKey   = "\r"

	maxEnterWait = 2 * time.Second

	// pastedPrefix starts what Claude Code shows in its box for a long paste.
	pastedPrefix = "[Pasted text"

	textScreenChanged = "the screen changed while this was being sent, so nothing was sent"
	textOtherInput    = "something else was typed into the session's terminal just now, so " +
		"nothing was sent"
	textPasteOpen = "a paste into the session's terminal was cut short and is still open; " +
		"open its terminal and press a key to close it, then check the screen"
	textNotTaking = "the session did not take the input in time; check its terminal for " +
		"what reached it"
	textNotSent = "the message is in the session's input box but was not sent, because its " +
		"terminal changed meanwhile; send it from its terminal"
	textLineMode = "a program the session started is reading a line on its terminal (a " +
		"password, say), so nothing was sent"
	textNoPaste = "the session's terminal does not take pastes, so a message of several lines " +
		"was not sent"
)

func (l *Loop) typeReply(ctx context.Context, sessionID pty.ID, message string) Reply {
	host := l.store.deps.Host

	lines, mark, err := host.ScreenLines(sessionID, replyLines)
	if err != nil {
		return hostedFailure(err)
	}

	if refusal := untypable(ask.ScreenText(lines)); refusal != nil {
		return *refusal
	}

	reply, _ := l.typeMessage(ctx, typedInto{
		sessionID: sessionID, mark: mark, count: replyLines, still: emptyBox,
	}, message)

	return reply
}

func (l *Loop) typeAnswer(
	ctx context.Context, plan sendPlan, decided answerSend, mark pty.ScreenMark,
) (Reply, bool) {
	still := promptStillShown(plan.stamp, plan.inputs, decided.askID)
	if decided.text {
		return l.typeMessage(ctx, typedInto{
			sessionID: plan.hosted, mark: mark, count: askLines,
			still: still,
		}, plan.message)
	}

	_, err := l.store.deps.Host.WriteIfStill(plan.hosted, mark, askLines, still,
		[]byte(decided.choice))
	if err != nil {
		return hostedFailure(err), mayHaveTyped(err)
	}

	return done(), true
}

func mayHaveTyped(err error) bool { return errors.Is(err, pty.ErrInputBlocked) }

type typedInto struct {
	sessionID pty.ID
	mark      pty.ScreenMark
	count     int
	still     func(lines []string) bool
}

func (l *Loop) typeMessage(ctx context.Context, into typedInto, message string) (Reply, bool) {
	keys, refused := messageKeys(message, into.mark.BracketedPaste)
	if refused != nil {
		return *refused, false
	}

	typed, err := l.store.deps.Host.WriteIfStill(into.sessionID, into.mark, into.count,
		into.still, keys)
	if err != nil {
		return hostedFailure(err), mayHaveTyped(err)
	}

	return l.pressEnter(ctx, into.sessionID, typed, message), true
}

func messageKeys(message string, bracketedPaste bool) ([]byte, *Reply) {
	if bracketedPaste {
		return []byte(pasteStart + message + pasteEnd), nil
	}

	if strings.Contains(message, "\n") {
		refused := failure(http.StatusConflict, textNoPaste)

		return nil, &refused
	}

	return []byte(message), nil
}

func (l *Loop) pressEnter(
	ctx context.Context, sessionID pty.ID, typed pty.ScreenMark, message string,
) Reply {
	host := l.store.deps.Host
	shown := draftOf(message)

	ctx, cancel := context.WithTimeout(ctx, maxEnterWait)
	defer cancel()

	_, err := host.WaitScreen(ctx, sessionID, replyLines, shown)
	if err == nil {
		_, err = host.WriteIfStill(sessionID, typed, replyLines, shown, []byte(enterKey))
	}

	switch {
	case err == nil:
		return done()
	case errors.Is(err, pty.ErrEnded):
		return conflictAsk(textEnded, nil)
	case errors.Is(err, pty.ErrNoSession):
		return conflictAsk(textEnded, nil)
	}

	return failure(http.StatusConflict, textNotSent)
}

func emptyBox(lines []string) bool { return untypable(ask.ScreenText(lines)) == nil }

func draftOf(message string) func(lines []string) bool {
	first, _, _ := strings.Cut(message, "\n")

	return func(lines []string) bool {
		screen := ask.ScreenText(lines)

		text, found := ask.PromptText(screen)
		if !found {
			return false
		}

		if !boxHolds(text, first) {
			return false
		}

		return ask.Parse(screen, 0) == nil
	}
}

func boxHolds(text, first string) bool {
	if text == "" {
		return false
	}

	if strings.HasPrefix(text, pastedPrefix) {
		return true
	}

	return strings.HasPrefix(first, text)
}

func promptStillShown(stamp float64, inputs uint64, askID string) func(lines []string) bool {
	return func(lines []string) bool {
		found := withInputs(ask.Parse(ask.ScreenText(lines), stamp), inputs)
		if found == nil {
			return false
		}

		return found.ID == askID
	}
}

// A prompt read again after input reached the session is another ask, so an older click is refused.
func withInputs(found *ask.Ask, inputs uint64) *ask.Ask {
	if found == nil {
		return nil
	}

	counted := *found
	counted.ID = found.ID + countSeparator + strconv.FormatUint(inputs, 10)

	return &counted
}

const countSeparator = "."

func baseID(askID string) string {
	base, _, _ := strings.Cut(askID, countSeparator)

	return base
}

// No time limit: unlocking an identical prompt later would let a second press through.
func (s *store) keepAnswered(pid string, session *Session, stamp float64,
	found *ask.Ask,
) *ask.Ask {
	if found == nil {
		return nil
	}

	if !s.justAnswered(pid, session, stamp, found.ID) {
		return found
	}

	kept := *found
	kept.ID = s.tombstone(pid, session, stamp)

	return &kept
}

// Nothing in it is the screen or the input.
func hostedFailure(err error) Reply {
	switch {
	case errors.Is(err, pty.ErrScreenChanged):
		return conflictAsk(textScreenChanged, nil)
	case errors.Is(err, pty.ErrPasteOpen):
		return conflictAsk(textPasteOpen, nil)
	case errors.Is(err, pty.ErrOtherInput):
		return conflictAsk(textOtherInput, nil)
	case errors.Is(err, pty.ErrNotForeground):
		return conflictAsk(textNotForeground, nil)
	case errors.Is(err, pty.ErrLineMode):
		return conflictAsk(textLineMode, nil)
	case errors.Is(err, pty.ErrEnded):
		return conflictAsk(textEnded, nil)
	case errors.Is(err, pty.ErrNoSession):
		return conflictAsk(textEnded, nil)
	case errors.Is(err, pty.ErrInputBlocked):
		return failure(http.StatusBadGateway, textNotTaking)
	}

	return failure(http.StatusInternalServerError, "could not type into the session: "+
		err.Error())
}
