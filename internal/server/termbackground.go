package server

import (
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
)

// Only a #rrggbb colour is taken, never text a program could be answered with.

const (
	terminalBackgroundPath = "/api/term/background"
	maxBackgroundBodyBytes = 256
)

var backgroundShape = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

var errNotBackground = errors.New(`the body must be {"background":"#rrggbb"}`)

type backgroundTold struct {
	OK bool `json:"ok"`
}

func (s *Server) terminalBackground(w http.ResponseWriter, r *http.Request) {
	if s.TerminalBackground == nil {
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

		return
	}

	if r.Method != http.MethodPut {
		sendJSON(w, http.StatusMethodNotAllowed, errorBody{Error: textMethod})

		return
	}

	if !fromOwnPage(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, maxBackgroundBodyBytes+1))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, errorBody{Error: errNotBackground.Error()})

		return
	}

	if len(data) > maxBackgroundBodyBytes {
		sendJSON(w, http.StatusRequestEntityTooLarge, errorBody{Error: errTooLarge.Error()})

		return
	}

	colour, read := backgroundOf(data)
	if !read {
		sendJSON(w, http.StatusBadRequest, errorBody{Error: errNotBackground.Error()})

		return
	}

	s.TerminalBackground(colour)
	sendJSON(w, http.StatusOK, backgroundTold{OK: true})
}

func backgroundOf(data []byte) (pty.RGB, bool) {
	parsed, err := js.Parse(data)
	if err != nil {
		return pty.RGB{}, false
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return pty.RGB{}, false
	}

	value, _ := object.Get("background")

	text, isText := value.(string)
	if !isText {
		return pty.RGB{}, false
	}

	if !backgroundShape.MatchString(text) {
		return pty.RGB{}, false
	}

	channels, err := hex.DecodeString(text[1:])
	if err != nil {
		return pty.RGB{}, false
	}

	return pty.RGB{Red: channels[0], Green: channels[1], Blue: channels[2]}, true
}
