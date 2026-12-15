package server

import (
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/sessions"
)

var (
	stopRoute   = regexp.MustCompile(`^/api/sessions/([0-9a-f]+)/stop$`)
	actionRoute = regexp.MustCompile(`^/api/sessions/([0-9a-f]+)/(reply|answer|terminal)$`)
	pidText     = regexp.MustCompile(`^[0-9]+$`)
)

func sessionID(text string) bool {
	if pidText.MatchString(text) {
		return true
	}

	_, err := pty.ParseID(text)

	return err == nil
}

// A custom header forces a CORS preflight, so no other site can fire an action.
func (s *Server) actions(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if s.Sessions == nil {
		return false
	}

	if urlPath == "/api/tools/terminal" {
		s.openTool(w, r)

		return true
	}

	if match := stopRoute.FindStringSubmatch(urlPath); match != nil {
		if !sessionID(match[1]) {
			return false
		}

		if !ownWrite(r) {
			sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

			return true
		}

		s.answer(w, s.Sessions.Stop(r.Context(), match[1], forced(r)))

		return true
	}

	match := actionRoute.FindStringSubmatch(urlPath)
	if match == nil {
		return false
	}

	if !sessionID(match[1]) {
		return false
	}

	if !ownWrite(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return true
	}

	defer s.recovered(w, r)

	body, tooLarge := lenientObject(r)
	if tooLarge {
		sendJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: errTooLarge.Error()})

		return true
	}

	s.answer(w, s.act(r, match[1], match[2], body))

	return true
}

func (s *Server) act(r *http.Request, pid, action string, body *js.Object) sessions.Reply {
	switch action {
	case "reply":
		text, _ := body.Get("text")

		return s.Sessions.Reply(r.Context(), pid, text)
	case "answer":
		askID, _ := body.Get("askId")
		choice, hasChoice := body.Get("choice")
		text, hasText := body.Get("text")

		return s.Sessions.Answer(r.Context(), pid, sessions.AnswerBody{
			AskID: askID, Choice: choice, Text: text, HasChoice: hasChoice, HasText: hasText,
		})
	}

	return s.Sessions.OpenTerminal(r.Context(), pid)
}

func (s *Server) answer(w http.ResponseWriter, reply sessions.Reply) {
	if reply.Code == http.StatusOK {
		s.Sessions.Bump()
	}

	sendRaw(w, reply.Code, js.Marshal(reply.Body))
}

func ownWrite(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}

	return r.Header.Get("X-Conn") == "1"
}

func forced(r *http.Request) bool {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return false
	}

	if len(data) == 0 {
		return false
	}

	parsed, err := js.Parse(data)
	if err != nil {
		return false
	}

	object, _ := parsed.(*js.Object)
	force, _ := object.Get("force")

	return force == true
}

func lenientObject(r *http.Request) (*js.Object, bool) {
	body, err := readObject(r)
	if errors.Is(err, errTooLarge) {
		return nil, true
	}

	if err != nil {
		return js.NewObject(), false
	}

	return body, false
}

func (s *Server) openTool(w http.ResponseWriter, r *http.Request) {
	if !ownWrite(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	body, tooLarge := lenientObject(r)
	if tooLarge {
		sendJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: errTooLarge.Error()})

		return
	}

	s.answer(w, s.Sessions.OpenTool(r.Context(), textAt(body, "id"), textAt(body, "tool")))
}

func textAt(body *js.Object, key string) string {
	value, _ := body.Get(key)
	text, _ := value.(string)

	return text
}
