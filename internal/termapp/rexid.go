package termapp

import (
	"regexp"
	"strings"
)

const (
	// RexBlockPrefix starts a block's id.
	RexBlockPrefix = "block:"
	// RexSessionPrefix starts a Rex session's id.
	RexSessionPrefix = "session:"
)

var rexUUID = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsRexID reports whether text is prefix followed by a lowercase UUID, and nothing else.
func IsRexID(text, prefix string) bool {
	rest, found := strings.CutPrefix(text, prefix)

	return found && rexUUID.MatchString(rest)
}
