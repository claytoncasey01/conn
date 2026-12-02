package termapp

import (
	"regexp"
	"strings"
)

// The kinds of Rex id, each the prefix rex prints before the id's UUID.
const (
	// RexBlockPrefix starts a block's id: a pane, as REX_BLOCK names it.
	RexBlockPrefix = "block:"
	// RexSessionPrefix starts a Rex session's id.
	RexSessionPrefix = "session:"
)

// rexUUID is what follows a Rex id's prefix: a lowercase UUID.
var rexUUID = regexp.MustCompile(
	`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IsRexID reports whether text is a Rex id of the kind prefix starts: prefix, then a lowercase
// UUID, and nothing else. It is the one rule for what a Rex id looks like, shared by the code
// that reads REX_BLOCK, the settings that keep a picked Rex session, and the replies from rex.
func IsRexID(text, prefix string) bool {
	rest, found := strings.CutPrefix(text, prefix)

	return found && rexUUID.MatchString(rest)
}
