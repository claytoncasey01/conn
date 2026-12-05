package newsession

import (
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
)

type Request = startRequest

var ErrNotAClone = errNotAClone

func ParseRequest(body *js.Object) (Request, []string) { return parseRequest(body) }

func SafeName(name string) (string, error) { return safeName(name) }

func Spec(claude, sessionID, folder string, request Request) pty.Spec {
	return specOf(claude, sessionID, folder, request)
}
