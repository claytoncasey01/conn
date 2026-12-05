package hosted

import (
	"context"
	"strings"

	"github.com/claytoncasey01/conn/internal/pty"
)

// OwnerCheck is one owner's check of a record at launch.
type OwnerCheck func(ctx context.Context, record Record) (pty.Spec, bool)

// Checks are the owners' checks, by owner.
type Checks map[string]OwnerCheck

// Start starts a session from spec, as the record's owner rebuilt it.
type Start func(ctx context.Context, record Record, spec pty.Spec) (pty.ID, bool)

// Resumed is a session Resume started: the host's id for it and its name, for the page.
type Resumed struct {
	ID   pty.ID `json:"id"`
	Name string `json:"name"`
}

// Outcome is what Resume did.
type Outcome struct {
	Resumed   []Resumed
	Skipped   int
	Unreached []Record
}

// Resume starts again the sessions records name, once per conversation, as owners rebuild them.
func Resume(ctx context.Context, records []Record, checks Checks, start Start) Outcome {
	considered := records[:min(len(records), MaxRecords())]
	outcome := Outcome{
		Resumed: []Resumed{}, Skipped: len(records) - len(considered), Unreached: []Record{},
	}
	started := map[string]bool{}

	for index, record := range considered {
		if ctx.Err() != nil {
			outcome.Skipped += len(considered) - index
			outcome.Unreached = append(outcome.Unreached, considered[index:]...)

			break
		}

		resumed, done := resumeOne(ctx, record, checks, start, started)
		if !done {
			outcome.Skipped++

			// A check or start the end cut short has not decided: the record is kept.
			if ctx.Err() != nil {
				outcome.Unreached = append(outcome.Unreached, record)
			}

			continue
		}

		outcome.Resumed = append(outcome.Resumed, resumed)
	}

	return outcome
}

func resumeOne(ctx context.Context, record Record, checks Checks, start Start,
	started map[string]bool,
) (Resumed, bool) {
	spec, vouched := vouch(ctx, record, checks)
	if !vouched {
		return Resumed{}, false
	}

	keys := []string{sessionKey(spec)}
	if record.ClaudeSessionID != "" {
		keys = append(keys, claudeKey(record.ClaudeSessionID))
	}

	for _, key := range keys {
		if started[key] {
			return Resumed{}, false
		}
	}

	for _, key := range keys {
		started[key] = true
	}

	hostedID, ok := start(ctx, record, spec)
	if !ok {
		return Resumed{}, false
	}

	return Resumed{ID: hostedID, Name: spec.Name}, true
}

func vouch(ctx context.Context, record Record, checks Checks) (pty.Spec, bool) {
	if CheckRecord(record) != nil {
		return pty.Spec{}, false
	}

	check := checks[record.Owner]
	if check == nil {
		return pty.Spec{}, false
	}

	return check(ctx, record)
}

// Never a sessionKey: those start with a folder, which is absolute.
func claudeKey(sessionID string) string { return "claude\x00" + sessionID }

func sessionKey(spec pty.Spec) string {
	return spec.Dir + "\x00" + strings.Join(spec.Argv, "\x00")
}
