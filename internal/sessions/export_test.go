package sessions

import (
	"context"
	"time"

	"github.com/claytoncasey01/conn/internal/run"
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

func AppError(result run.Result) string { return appError(result) }

func CloseFailure(err error) Reply { return closeFailure(err) }

func FocusedText(app termapp.App, printed string) string { return focusedText(app, printed) }

const MaxRexSessionUnits = maxRexSessionUnits

// MaxReportAge is how long a report lasts with nothing refreshing it.
const MaxReportAge = maxReportAgeMs * time.Millisecond

const MaxToolTerminals = maxToolTerminals

const MaxServerBlocks = maxServerBlocks
