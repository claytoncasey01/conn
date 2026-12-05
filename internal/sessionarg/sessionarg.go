// Package sessionarg builds the command-line arguments that name and resume a Claude session.
package sessionarg

import (
	"errors"
	"regexp"
	"strings"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/js"
)

const (
	nameCap = 64
	idShown = 8
)

var (
	sessionID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	unsafe    = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	dashes    = regexp.MustCompile(`-{2,}`)
	// ErrNotSessionID is returned for an id that is not a UUID.
	ErrNotSessionID = errors.New("not a session id")
)

// IsSessionID reports whether s is a session id, which is only ever a UUID.
func IsSessionID(s string) bool { return sessionID.MatchString(s) }

// SafeName reduces name to [A-Za-z0-9._-], or to the start of sessionID when nothing is left.
func SafeName(name, sessionID string) string {
	safe := dashes.ReplaceAllString(unsafe.ReplaceAllString(name, "-"), "-")
	safe = js.Cut(safe, nameCap)
	safe = strings.TrimRight(strings.TrimLeft(safe, "-."), "-.")

	if safe == "" {
		return js.Cut(sessionID, idShown)
	}

	return safe
}

// ResumeArgs are the arguments to claude that reopen an archived session.
func ResumeArgs(sessionID string, name *string) ([]string, error) {
	if !IsSessionID(sessionID) {
		return nil, ErrNotSessionID
	}

	if name == nil {
		return []string{"--resume", sessionID}, nil
	}

	return []string{"--resume", sessionID, "--name", SafeName(*name, sessionID)}, nil
}

// ResumeCommand is claude with args, as one shell line.
func ResumeCommand(args []string) string {
	return argv.ShellLine(append([]string{"claude"}, args...))
}
