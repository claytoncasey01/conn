package sessions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/termapp"
)

// The route's id is looked up in the host's record, never matched against text.

const (
	// It is above the host's own bound, so it never cuts a stop short.
	hostedStopTimeout = 15 * time.Second
	textNotForgotten  = "it stopped, but could not be taken off the list: "
)

// A program reading its input could take a C1 control for the start of a control sequence.
var c1Chars = regexp.MustCompile(`[\x{80}-\x{9f}]`)

func hostedID(id string) (pty.ID, bool) {
	parsed, err := pty.ParseID(id)
	if err != nil {
		return "", false
	}

	return parsed, true
}

func (l *Loop) stopHosted(ctx context.Context, sessionID pty.ID, force bool) Reply {
	reply := failure(http.StatusServiceUnavailable, ErrStopped.Error())
	name := ""
	proceed := false

	_ = l.do(ctx, func(state *store) {
		name, reply, proceed = state.hostedStopStart(sessionID, force, state.now())
	})

	if !proceed {
		return reply
	}

	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostedStopTimeout)
	defer cancel()

	err := l.store.deps.Host.Stop(stopCtx, sessionID)
	if errors.Is(err, pty.ErrNoSession) {
		return failure(http.StatusNotFound, textNoSession)
	}

	if err != nil {
		return failure(http.StatusInternalServerError, "could not stop it: "+err.Error())
	}

	err = l.forgetStopped(sessionID)
	if err != nil {
		return failure(http.StatusInternalServerError,
			textNotForgotten+err.Error())
	}

	stopped := done()
	stopped.Body.Set("name", name)

	return stopped
}

// ErrNoSession is the other stop's forget having let it go already, and is no failure.
func (l *Loop) forgetStopped(sessionID pty.ID) error {
	err := l.store.deps.Host.Forget(sessionID)
	if errors.Is(err, pty.ErrNoSession) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("forgetting session %s: %w", sessionID, err)
	}

	return nil
}

func (s *store) hostedStopStart(sessionID pty.ID, force bool, now float64) (string, Reply, bool) {
	row, found := s.hostedRow(sessionID)
	if !found {
		return "", failure(http.StatusNotFound, textNoSession), false
	}

	if row.session == nil {
		return row.info.Name, done(), true
	}

	status := snapshot.ShownStatus(row.session.reg.status(), row.session.parts(), now)
	if status != regIdle {
		if !force {
			reply := failure(http.StatusConflict, "session is busy")
			reply.Body.Set("busy", true)

			return "", reply, false
		}
	}

	return row.session.reg.name(), done(), true
}

func (l *Loop) replyHosted(ctx context.Context, sessionID pty.ID, text any) Reply {
	ctx = context.WithoutCancel(ctx)

	var (
		message string
		refused *Reply
	)

	err := l.do(ctx, func(state *store) {
		message, refused = state.hostedReplyStart(sessionID, text)
	})
	if err != nil {
		return failure(http.StatusServiceUnavailable, err.Error())
	}

	if refused != nil {
		return *refused
	}

	defer l.finishSend(ctx, string(sessionID))

	return l.typeReply(ctx, sessionID, message)
}

func (s *store) hostedReplyStart(sessionID pty.ID, text any) (string, *Reply) {
	row, found := s.hostedRow(sessionID)
	if !found {
		return refuseText(failure(http.StatusNotFound, textNoSession))
	}

	message, refused := hostedText(text)
	if refused != nil {
		return "", refused
	}

	if row.session != nil {
		if row.session.reg.Status == regWaiting {
			if terminalOnly(row.session.reg.WaitingFor) {
				return refuseText(failure(http.StatusConflict, "it is waiting on a "+
					*row.session.reg.WaitingFor+": attach to the terminal to answer it"))
			}
		}
	}

	return message, s.startSending(string(sessionID))
}

func hostedText(text any) (string, *Reply) {
	message, refused := replyText(text)
	if refused != nil {
		return "", refused
	}

	if c1Chars.MatchString(message) {
		return refuseText(failure(http.StatusBadRequest, textControl))
	}

	return message, nil
}

func (s *store) startSending(key string) *Reply {
	if s.sending[key] {
		refused := failure(http.StatusConflict, textSending)

		return &refused
	}

	s.sending[key] = true

	return nil
}

func (l *Loop) answerHosted(ctx context.Context, sessionID pty.ID, body AnswerBody) Reply {
	ctx = context.WithoutCancel(ctx)

	var (
		plan    sendPlan
		refused *Reply
	)

	err := l.do(ctx, func(state *store) {
		plan, refused = state.hostedAnswerStart(sessionID, body)
	})
	if err != nil {
		return failure(http.StatusServiceUnavailable, err.Error())
	}

	if refused != nil {
		return *refused
	}

	sent := false

	defer func() {
		_ = l.do(ctx, func(state *store) {
			delete(state.sending, string(sessionID))

			if sent {
				delete(state.asks, plan.key)
				state.version++
			}
		})
	}()

	reply := l.pressHosted(ctx, plan, body)
	sent = reply.Code == http.StatusOK

	return reply
}

func (l *Loop) pressHosted(ctx context.Context, plan sendPlan, body AnswerBody) Reply {
	host := l.store.deps.Host

	lines, mark, err := host.ScreenLines(plan.hosted, askLines)
	if err != nil {
		return hostedFailure(err)
	}

	plan.inputs = mark.Inputs

	var decided answerSend

	_ = l.do(ctx, func(state *store) {
		decided = state.answerCheck(plan, ask.ScreenText(lines), body, state.now())
	})

	if decided.refused != nil {
		return *decided.refused
	}

	// The answer is recorded before it is typed, so a read mid-typing already shows it locked.
	_ = l.do(ctx, func(state *store) { state.answeredAt(plan, decided.askID) })

	reply, typed := l.typeAnswer(ctx, plan, decided, mark)
	if reply.Code == http.StatusOK {
		return reply
	}

	// Only a refusal that typed nothing leaves the prompt unanswered.
	if !typed {
		_ = l.do(ctx, func(state *store) { state.forgetAnswer(plan, decided.askID) })
	}

	return reply
}

func (s *store) hostedAnswerStart(sessionID pty.ID, body AnswerBody) (sendPlan, *Reply) {
	row, found := s.hostedRow(sessionID)
	if !found {
		return refuse(failure(http.StatusNotFound, textNoSession))
	}

	message, refused := answerMessage(body)
	if refused != nil {
		return sendPlan{}, refused
	}

	if body.HasText {
		if c1Chars.MatchString(message) {
			return refuse(failure(http.StatusBadRequest, textControl))
		}
	}

	if row.info.ExitCode != nil {
		return refuse(conflictAsk(textEnded, nil))
	}

	if row.session == nil {
		return refuse(conflictAsk(textNotWaiting, nil))
	}

	if row.session.reg.Status != regWaiting {
		return refuse(conflictAsk(textNotWaiting, nil))
	}

	if sending := s.startSending(string(sessionID)); sending != nil {
		return sendPlan{}, sending
	}

	return sendPlan{
		pid: row.session.reg.PID, key: row.key,
		terminal: termapp.Terminal{App: "", Group: "", Pane: ""}, message: message,
		session: row.session, stamp: statusStamp(row.session.reg), shared: false,
		hosted: sessionID, inputs: 0,
	}, nil
}

func (l *Loop) openHosted(ctx context.Context, sessionID pty.ID) Reply {
	reply := failure(http.StatusServiceUnavailable, ErrStopped.Error())

	_ = l.do(ctx, func(state *store) {
		_, found := state.hostedRow(sessionID)
		if !found {
			reply = failure(http.StatusNotFound, textNoSession)

			return
		}

		reply = done()
	})

	return reply
}

func (s *store) liveSession(pid string) (*Session, bool) {
	sessionID, hosted := hostedID(pid)
	if !hosted {
		return s.shown(pid)
	}

	row, found := s.hostedRow(sessionID)
	if !found || row.session == nil {
		return nil, false
	}

	return row.session, true
}
