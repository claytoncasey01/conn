package sessions

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	maxReplyUnits = 4000
	replyLines    = 40

	textNoSession     = "no such live session"
	textSending       = "another message to this session is still being sent"
	textNotForeground = "the session is not in the foreground of its terminal (suspended or " +
		"exiting), so nothing was sent"
	textEnded       = "the session has ended, so nothing was sent"
	textControl     = "control characters are not sent"
	textEndedMidway = "the session has ended while this was being sent; check its terminal " +
		"for what reached it"
	textNoTerminal = "this session is not running in a cmux or Rex terminal, so "
)

var (
	keyPattern   = regexp.MustCompile(`^[1-9]$`)
	controlChars = regexp.MustCompile(`[\x00-\x09\x0b-\x1f\x7f]`)
)

func terminalOnly(waiting *string) bool {
	if waiting == nil {
		return false
	}

	return slices.Contains([]string{
		waitingPermission, "sandbox request", "dialog open", "worker request", waitingAuth,
	}, *waiting)
}

// Reply is an action's answer: an HTTP status and a JSON body.
type Reply struct {
	Code int
	Body *js.Object
}

func failure(code int, message string) Reply {
	body := js.NewObject()
	body.Set("error", message)

	return Reply{Code: code, Body: body}
}

func conflictAsk(message string, found *ask.Ask) Reply {
	reply := failure(http.StatusConflict, message)
	if found == nil {
		reply.Body.Set("ask", nil)
	} else {
		reply.Body.Set("ask", found)
	}

	return reply
}

func done() Reply {
	body := js.NewObject()
	body.Set("ok", true)

	return Reply{Code: http.StatusOK, Body: body}
}

func replyText(text any) (string, *Reply) {
	raw, isText := text.(string)
	if !isText {
		refused := failure(http.StatusBadRequest, "text must be a string")

		return "", &refused
	}

	message := js.Trim(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n"))

	var refused Reply

	switch {
	case message == "":
		refused = failure(http.StatusBadRequest, "nothing to send")
	case js.Len(message) > maxReplyUnits:
		refused = failure(http.StatusBadRequest, "too long (4000 characters at most)")
	case controlChars.MatchString(message):
		refused = failure(http.StatusBadRequest, textControl)
	case strings.HasPrefix(message, "!"), strings.HasPrefix(message, "/"):
		refused = failure(http.StatusBadRequest, "a leading ! or / would run a shell command "+
			"or slash command; type those in the terminal")
	default:
		return message, nil
	}

	return "", &refused
}

// cmux does not reliably refuse to type over a half-written prompt.
func untypable(screen string) *Reply {
	var refused Reply

	switch ask.PromptState(screen) {
	case ask.PromptNone:
		refused = failure(http.StatusConflict,
			"could not see the session's input box on screen, so nothing was sent")
	case ask.PromptDraft:
		refused = failure(http.StatusConflict, "the prompt already has text in it (a draft or "+
			"a suggestion); clear it in the terminal first")
	default:
		return nil
	}

	return &refused
}

func (s *store) stop(pid string, force bool, now float64) Reply {
	session, shown := s.shown(pid)
	if !shown {
		return failure(http.StatusNotFound, textNoSession)
	}

	status := snapshot.ShownStatus(session.reg.status(), session.parts(), now)
	if status != regIdle {
		if !force {
			reply := failure(http.StatusConflict, "session is busy")
			reply.Body.Set("busy", true)

			return reply
		}
	}

	err := s.deps.Kill(session.reg.PID)
	if err != nil {
		return failure(http.StatusInternalServerError, killMessage(err))
	}

	s.lastProc = 0
	s.lastReg = 0

	reply := done()
	reply.Body.Set("name", session.reg.name())

	return reply
}

// killMessage is what process.kill says: "kill() failed: ESRCH: No such process".
func killMessage(err error) string {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err.Error()
	}

	names := map[syscall.Errno]string{syscall.ESRCH: "ESRCH", syscall.EPERM: "EPERM"}

	name, known := names[errno]
	if !known {
		return err.Error()
	}

	text := errno.Error()

	return "kill() failed: " + name + ": " + strings.ToUpper(text[:1]) + text[1:]
}

type sendPlan struct {
	pid      float64
	key      string
	terminal termapp.Terminal
	message  string
	session  *Session
	stamp    float64
	shared   bool
	hosted   pty.ID
	inputs   uint64
}

func (s *store) replyStart(pid string, text any) (sendPlan, *Reply) {
	session, shown := s.shown(pid)
	if !shown {
		refused := failure(http.StatusNotFound, textNoSession)

		return sendPlan{}, &refused
	}

	message, refused := replyText(text)
	if refused != nil {
		return sendPlan{}, refused
	}

	terminal := s.terminalOf(session)
	if terminal == nil {
		refused := failure(http.StatusConflict, textNoTerminal+"there is no terminal to type into")

		return sendPlan{}, &refused
	}

	if session.reg.Status == regWaiting {
		if terminalOnly(session.reg.WaitingFor) {
			refused := failure(http.StatusConflict, "it is waiting on a "+*session.reg.WaitingFor+
				": attach to the terminal to answer it")

			return sendPlan{}, &refused
		}
	}

	// The screen check and the send are separate terminal calls, so one send per session at a time.
	if s.sending[pid] {
		refused := failure(http.StatusConflict, textSending)

		return sendPlan{}, &refused
	}

	s.sending[pid] = true

	return sendPlan{
		pid: session.reg.PID, key: pid, terminal: *terminal, message: message,
		session: session, stamp: 0, shared: false, hosted: "", inputs: 0,
	}, nil
}

func (s *store) typeText(
	ctx context.Context, terminal termapp.Terminal, message string,
) run.Result {
	ops := s.deps.Terminals.Of(terminal.App)

	pasted := ops.Paste(ctx, terminal, message)
	if pasted.Err != nil {
		return pasted
	}

	return ops.Enter(ctx, terminal)
}

func (s *store) ownedScreen(ctx context.Context, plan sendPlan, lines int) (
	string, *Reply, *run.Result,
) {
	stat, ended, result := s.statResult(ctx, plan.pid)
	if result != nil {
		return "", nil, result
	}

	if ended {
		refused := conflictAsk(textEnded, nil)

		return "", &refused, nil
	}

	if !ask.OwnsTerminal(stat) {
		refused := failure(http.StatusConflict, textNotForeground)

		return "", &refused, nil
	}

	read := s.deps.Terminals.Of(plan.terminal.App).Read(ctx, plan.terminal, lines)
	if read.Err != nil {
		return "", nil, &read
	}

	return read.Stdout, nil, nil
}

func (s *store) statResult(ctx context.Context, pid float64) (string, bool, *run.Result) {
	result := s.deps.Stat(ctx, pid)
	if result.Err == nil {
		return js.Trim(result.Stdout), false, nil
	}

	if result.Code == 1 {
		if js.Trim(result.Stdout) == "" {
			return "", true, nil
		}
	}

	return "", false, &result
}

// A CLI that exited mid-way makes ps or the terminal app fail: the session is ending.
func (s *store) failedSend(ctx context.Context, plan sendPlan, result run.Result) Reply {
	_, ended, _ := s.statOf(ctx, plan.pid)
	if ended {
		return conflictAsk(textEndedMidway, nil)
	}

	return failure(http.StatusBadGateway,
		plan.terminal.App.Name()+" would not send it: "+appError(result))
}
