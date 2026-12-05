package sessions

import (
	"context"

	"github.com/claytoncasey01/conn/internal/termapp"
)

func KeptRows(ctx context.Context, loop *Loop) []string {
	var kept []string

	_ = loop.do(ctx, func(state *store) {
		for sessionID := range state.hosts.lastRows {
			kept = append(kept, string(sessionID))
		}
	})

	return kept
}

func ProcArgsEnvironment(raw []byte) ([]string, bool) { return procArgsEnvironment(raw) }

func CmuxIDOf(environment []string, name string) (string, bool) {
	return idOf(environment, name, cmuxID.MatchString)
}

func CloseFailure(err error) Reply { return closeFailure(err) }

func FocusedText(app termapp.App, printed string) string { return focusedText(app, printed) }

const MaxRexSessionUnits = maxRexSessionUnits
