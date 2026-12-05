package sessions

import "github.com/claytoncasey01/conn/internal/snapshot"

// RunFacts are what the archive reads of an Open work run: its state and its PR's state.
type RunFacts struct {
	State   string
	PRState string
}

// ArchiveSource is what the archive is told about a live session, as plain facts.
type ArchiveSource struct {
	SessionID      string
	PID            float64
	Name           string
	Cwd            string
	TranscriptPath string
	StartedAt      float64
	Parts          snapshot.Parts
	PR             *PR
	Kind           string
	Run            *RunFacts
}

// Archive keeps sessions in History.
type Archive interface {
	Checkpoint(source ArchiveSource, now float64)
	Claimed(sessionID string)
	Ended(source ArchiveSource)
}
