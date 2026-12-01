// Package sessionarg is how a Claude session is named on a command line: its id, a name made
// safe, and the arguments that resume it.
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
	// ErrNotSessionID refuses an id that is not a UUID before it can reach a command.
	ErrNotSessionID = errors.New("not a session id")
)

// IsSessionID is whether s is a session id: a session id from a URL or a file is only ever a
// UUID.
func IsSessionID(s string) bool { return sessionID.MatchString(s) }

// SafeName is a name reduced to [A-Za-z0-9._-]: every other run of characters becomes one
// '-', and no name starts with '-' or '.' (it would read as a flag or a hidden file) or ends with
// one. Nothing left means the first 8 characters of the id.
func SafeName(name, sessionID string) string {
	safe := dashes.ReplaceAllString(unsafe.ReplaceAllString(name, "-"), "-")
	safe = js.Cut(safe, nameCap)
	safe = strings.TrimRight(strings.TrimLeft(safe, "-."), "-.")

	if safe == "" {
		return js.Cut(sessionID, idShown)
	}

	return safe
}

// ResumeArgs are the arguments to claude that reopen an archived session. name is the session's
// own name, or nil when it has none (the archive then called it by its first prompt): --name is
// left off so the resume does not rename it.
func ResumeArgs(sessionID string, name *string) ([]string, error) {
	if !IsSessionID(sessionID) {
		return nil, ErrNotSessionID
	}

	if name == nil {
		return []string{"--resume", sessionID}, nil
	}

	return []string{"--resume", sessionID, "--name", SafeName(*name, sessionID)}, nil
}

// ResumeCommand is a resume's arguments (ResumeArgs, after any rules the session is held to)
// as the command a person reads: claude and its arguments, one shell line.
func ResumeCommand(args []string) string {
	return argv.ShellLine(append([]string{"claude"}, args...))
}
