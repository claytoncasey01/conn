package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/settingsapi"
)

const maxBodyBytes = 64 << 10

var (
	errTooLarge  = errors.New("the request body is too large")
	errNotObject = errors.New("the request body must be a JSON object")
)

func (s *Server) settings(w http.ResponseWriter, r *http.Request, route settingsapi.Route) {
	if route.Kind == settingsapi.KindNone {
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

		return
	}

	if r.Method != route.Method() {
		sendJSON(w, http.StatusMethodNotAllowed, errorBody{Error: textMethod})

		return
	}

	defer s.recovered(w, r)

	if route.Method() == http.MethodGet {
		reply := s.Settings.Handle(r.Context(), route, nil)
		sendJSON(w, reply.Code, reply.Body)

		return
	}

	// A custom header forces a CORS preflight, and a browser always sends an Origin on a write.
	if !fromOwnPage(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	body, err := readObject(r)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errTooLarge) {
			code = http.StatusRequestEntityTooLarge
		}

		sendJSON(w, code, errorBody{Error: err.Error()})

		return
	}

	reply := s.Settings.Handle(r.Context(), route, body)
	sendJSON(w, reply.Code, reply.Body)
}

func fromOwnPage(r *http.Request) bool {
	if r.Header.Get("X-Conn") != "1" {
		return false
	}

	return r.Header.Get("Origin") != ""
}

func readObject(r *http.Request) (*js.Object, error) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNotObject, err)
	}

	if len(data) > maxBodyBytes {
		return nil, errTooLarge
	}

	if len(data) == 0 {
		return js.NewObject(), nil
	}

	parsed, err := js.Parse(data)
	if err != nil {
		return nil, errNotObject
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return nil, errNotObject
	}

	return object, nil
}

func (s *Server) recovered(w http.ResponseWriter, r *http.Request) {
	failure := recover()
	if failure == nil {
		return
	}

	if s.Logger != nil {
		s.Logger.Printf("request failed %s %v", r.URL.Path, failure)
	}

	sendJSON(w, http.StatusInternalServerError,
		errorBody{Error: textFailed})
}
