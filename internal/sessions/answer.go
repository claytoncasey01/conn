package sessions

import (
	"context"
	"net/http"
	"slices"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/run"
)

const (
	pickerExtraRows = 2
	maxKeys         = 9
)

// AnswerBody is the page's answer to a prompt: its id, then a choice key or a text.
type AnswerBody struct {
	AskID     any
	Choice    any
	Text      any
	HasChoice bool
	HasText   bool
}

func (s *store) answerStart(pid string, body AnswerBody) (sendPlan, *Reply) {
	session, shown := s.shown(pid)
	if !shown {
		return refuse(failure(http.StatusNotFound, textNoSession))
	}

	message, refused := answerMessage(body)
	if refused != nil {
		return sendPlan{}, refused
	}

	return s.answerTarget(pid, session, message)
}

func answerMessage(body AnswerBody) (string, *Reply) {
	askID, named := body.AskID.(string)
	if askID == "" {
		named = false
	}

	if !named {
		return refuseText(failure(http.StatusBadRequest,
			"askId must name the prompt that was shown"))
	}

	if body.HasChoice == body.HasText {
		return refuseText(failure(http.StatusBadRequest, "send either a choice or a text"))
	}

	message := ""

	if body.HasChoice {
		choice, isText := body.Choice.(string)
		if !isText {
			return refuseText(failure(http.StatusBadRequest, textNotAChoice))
		}

		if !keyPattern.MatchString(choice) {
			return refuseText(failure(http.StatusBadRequest, textNotAChoice))
		}
	} else {
		checked, refused := replyText(body.Text)
		if refused != nil {
			return "", refused
		}

		message = checked
	}

	return message, nil
}

const (
	textNotAChoice = "choice must be the key of one of the prompt's options"
	textNotWaiting = "the session is not waiting on a prompt, so nothing was sent"
)

func refuse(reply Reply) (sendPlan, *Reply) { return sendPlan{}, &reply }

func refuseText(reply Reply) (string, *Reply) { return "", &reply }

func (s *store) answerTarget(pid string, session *Session, message string) (sendPlan, *Reply) {
	if session.reg.Status != regWaiting {
		return refuse(conflictAsk(textNotWaiting, nil))
	}

	terminal := s.terminalOf(session)
	if terminal == nil {
		return refuse(failure(http.StatusConflict,
			textNoTerminal+"there is no terminal to answer in"))
	}

	// Two clicks must not both pass the check before either sends.
	if s.sending[pid] {
		return refuse(failure(http.StatusConflict, textSending))
	}

	s.sending[pid] = true

	return sendPlan{
		pid: session.reg.PID, key: pid, terminal: *terminal, message: message,
		session: session, stamp: statusStamp(session.reg),
		shared: s.sharesWorkspace(pid, *terminal, true), hosted: "", inputs: 0,
	}, nil
}

type answerSend struct {
	refused *Reply
	choice  string
	text    bool
	askID   string
}

// From here to the send nothing is looked up: the key answers the screen just read.
func (s *store) answerCheck(plan sendPlan, screen string, body AnswerBody, now float64,
) answerSend {
	session := plan.session
	stamp := statusStamp(session.reg)
	shownAsk := s.readAgain(plan, screen, stamp, now)
	turned := func(message string) answerSend {
		refused := conflictAsk(message, shownAsk)

		return answerSend{refused: &refused, choice: "", text: false, askID: ""}
	}

	askID, _ := body.AskID.(string)
	if message := s.samePrompt(plan, shownAsk, stamp, askID); message != "" {
		return turned(message)
	}

	if body.HasChoice {
		return s.choiceSend(shownAsk, body, turned)
	}

	if shownAsk.Kind != ask.KindText {
		return turned("the prompt on screen does not take text, so nothing was sent")
	}

	if terminalOnly(session.reg.WaitingFor) {
		return turned("it is waiting on a " + *session.reg.WaitingFor +
			": attach to the terminal to answer it")
	}

	return answerSend{refused: nil, choice: "", text: true, askID: shownAsk.ID}
}

// After a refusal the page must not get the older read back.
func (s *store) readAgain(plan sendPlan, screen string, stamp, now float64) *ask.Ask {
	session := plan.session
	read := s.screenAsk(plan.key, session, screen, stamp)

	if plan.hosted != "" {
		read = s.keepAnswered(plan.key, session, stamp, withInputs(read, plan.inputs))
	}

	if s.sessions[plan.key] == session {
		if session.reg.Status == regWaiting {
			if stamp == plan.stamp {
				s.record(plan.key, session, stamp, read, now)
			}
		}
	}

	shared := plan.shared
	if plan.hosted == "" {
		if !shared {
			shared = s.sharesWorkspace(plan.key, plan.terminal, false)
		}
	}

	return s.keptSince(plan.key, session, stamp, s.askFor(plan.key, session, read, &shared))
}

// A read made while the stamp moved is refused, whatever id the click carried.
func (s *store) samePrompt(plan sendPlan, shownAsk *ask.Ask, stamp float64, askID string) string {
	session := plan.session

	switch {
	case s.sessions[plan.key] != session:
		return textMovedOn
	case session.reg.Status != regWaiting:
		return textMovedOn
	case stamp != plan.stamp:
		return textMovedOn
	case shownAsk == nil:
		return textNotShown
	case shownAsk.ID != askID:
		return textNotShown
	case s.justAnswered(plan.key, session, stamp, shownAsk.ID):
		return "this prompt was just answered and the terminal has not moved on yet, " +
			"so nothing was sent"
	}

	return ""
}

const (
	textMovedOn  = "the session moved on since the prompt was shown, so nothing was sent"
	textNotShown = "the prompt on screen is not the one that was shown, so nothing was sent"
)

func (s *store) keptSince(pid string, session *Session, stamp float64, found *ask.Ask) *ask.Ask {
	if found == nil {
		return nil
	}

	last, had := s.asks[pid]
	if !had {
		return found
	}

	if last.since == nil {
		return found
	}

	if last.sessionID != session.reg.SessionID {
		return found
	}

	if last.stamp != stamp {
		return found
	}

	kept := *found
	kept.Since = *last.since

	return &kept
}

func (s *store) choiceSend(found *ask.Ask, body AnswerBody,
	turned func(string) answerSend,
) answerSend {
	if found.Kind != ask.KindQuestion {
		if found.Kind != ask.KindPermission {
			return turned("the prompt on screen is not a list of choices, so nothing was sent")
		}
	}

	roles := []string{ask.RolePick}
	if found.Kind == ask.KindPermission {
		roles = []string{ask.RoleAllow, ask.RoleDeny}
	}

	choice, _ := body.Choice.(string)
	index := slices.IndexFunc(found.Options, func(option ask.Option) bool {
		if option.Key != choice {
			return false
		}

		return slices.Contains(roles, option.Role)
	})

	if index < 0 {
		refused := failure(http.StatusBadRequest, "that is not one of the choices on the prompt")

		return answerSend{refused: &refused, choice: "", text: false, askID: ""}
	}

	key := found.Options[index].Key
	if !keyPattern.MatchString(key) {
		refused := failure(http.StatusBadRequest, "that is not one of the choices on the prompt")

		return answerSend{refused: &refused, choice: "", text: false, askID: ""}
	}

	// With ten rows or more a 1 could start 10, so such a list is answered in the terminal.
	tooLong := slices.ContainsFunc(found.Options, func(option ask.Option) bool {
		return !keyPattern.MatchString(option.Key)
	})
	if found.Kind == ask.KindQuestion {
		if len(found.Options)+pickerExtraRows > maxKeys {
			tooLong = true
		}
	}

	if tooLong {
		return turned("this list is too long to answer with one key; answer it in the terminal")
	}

	return answerSend{refused: nil, choice: key, text: false, askID: found.ID}
}

func (s *store) answeredAt(plan sendPlan, askID string) {
	s.answered[plan.key] = answeredPrompt{
		sessionID: plan.session.reg.SessionID, stamp: statusStamp(plan.session.reg), id: askID,
	}
}

func (s *store) forgetAnswer(plan sendPlan, askID string) {
	if s.answered[plan.key].id == askID {
		delete(s.answered, plan.key)
	}
}

func (s *store) sendKeys(ctx context.Context, plan sendPlan, decided answerSend) *run.Result {
	var result run.Result

	if decided.text {
		result = s.typeText(ctx, plan.terminal, plan.message)
	} else {
		result = s.deps.Terminals.Of(plan.terminal.App).Type(ctx, plan.terminal, decided.choice)
	}

	if result.Err != nil {
		return &result
	}

	return nil
}
