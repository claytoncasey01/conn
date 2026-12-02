package sessions

import (
	"context"

	"github.com/claytoncasey01/conn/internal/termapp"
)

// KeptRows are the ids of the hosted sessions whose last row the session list keeps.
func KeptRows(ctx context.Context, loop *Loop) []string {
	var kept []string

	_ = loop.do(ctx, func(state *store) {
		for sessionID := range state.hosts.lastRows {
			kept = append(kept, string(sessionID))
		}
	})

	return kept
}

// ProcArgsEnvironment is procArgsEnvironment.
func ProcArgsEnvironment(raw []byte) ([]string, bool) { return procArgsEnvironment(raw) }

// CmuxIDOf is idOf with the shape of a cmux id.
func CmuxIDOf(environment []string, name string) (string, bool) {
	return idOf(environment, name, cmuxID.MatchString)
}

// CloseFailure is closeFailure.
func CloseFailure(err error) Reply { return closeFailure(err) }

// FocusedText is focusedText.
func FocusedText(app termapp.App, printed string) string { return focusedText(app, printed) }

// MaxRexSessionUnits is maxRexSessionUnits.
const MaxRexSessionUnits = maxRexSessionUnits
