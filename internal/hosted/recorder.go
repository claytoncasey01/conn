package hosted

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/sessionarg"
)

func conversationFlags() []string { return []string{"--resume", "--session-id"} }

// SyncInterval is how often a running Recorder looks for ended sessions and Claude's ids.
const SyncInterval = time.Second

// RecorderDeps are what a Recorder reads and writes.
type RecorderDeps struct {
	Dir    string
	Live   func() []pty.Info
	Linked func() map[pty.ID]string
	Write  func(dir string, records []Record) error
	Failed func(err error)
}

// Recorder keeps the record of the hosted sessions up to date.
type Recorder struct {
	deps RecorderDeps

	mu      sync.Mutex
	records []Record
	// Carried records stay in the record, so a quit or a crash during the resume loses none.
	carried []Record
	written []Record
	wrote   bool
	frozen  bool
	failure string
}

// NewRecorder is a Recorder with no sessions recorded yet.
func NewRecorder(deps RecorderDeps) *Recorder {
	return &Recorder{
		deps: deps, mu: sync.Mutex{}, records: []Record{}, carried: nil, written: nil,
		wrote: false, frozen: false, failure: "",
	}
}

// Opener is open with each session it starts inside Conn recorded for owner.
func (r *Recorder) Opener(owner string, open launch.Opener) launch.Opener {
	return func(ctx context.Context, spec pty.Spec) launch.Opened {
		opened := open(ctx, spec)
		if opened.HostedID != "" {
			r.Started(owner, opened.HostedID, spec, conversationOf(spec.Argv))
		}

		return opened
	}
}

// Carry keeps records, the last launch's that this launch has not resumed, in the record.
func (r *Recorder) Carry(records []Record) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.frozen {
		return
	}

	r.carried = slices.Clone(records)
}

// Resumed records the session the host issued hostedID for, resumed from a carried record.
func (r *Recorder) Resumed(from Record, hostedID pty.ID, spec pty.Spec) {
	r.started(from.Owner, hostedID, spec, from.ClaudeSessionID, from.ID)
}

// Started records the session the host issued hostedID for, and writes the record.
func (r *Recorder) Started(owner string, hostedID pty.ID, spec pty.Spec, claudeID string) {
	r.started(owner, hostedID, spec, claudeID, "")
}

// Sync drops the sessions that have ended, takes Claude's new ids, and writes if changed.
func (r *Recorder) Sync() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.frozen {
		return
	}

	r.syncLocked()
}

// Freeze syncs one last time and stops the record changing.
func (r *Recorder) Freeze() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.frozen {
		return
	}

	r.syncLocked()
	r.frozen = true
}

// Run syncs every SyncInterval until ctx ends.
func (r *Recorder) Run(ctx context.Context) {
	ticker := time.NewTicker(SyncInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.Sync()
		}
	}
}

// Records are the sessions recorded now, not the carried records.
func (r *Recorder) Records() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.records)
}

func (r *Recorder) started(owner string, hostedID pty.ID, spec pty.Spec, claudeID,
	replaced string,
) {
	record := Record{
		ID: string(hostedID), Owner: owner, Name: spec.Name, Dir: spec.Dir,
		ClaudeSessionID: claudeID,
	}

	err := checkWritable(record)
	if err != nil {
		r.deps.Failed(err)

		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.frozen {
		return
	}

	// A record past MaxRecords would make Write refuse, so that session runs unrecorded.
	r.records = Track(r.records, r.deps.Live(), r.deps.Linked())
	if len(r.records) >= MaxRecords() {
		r.deps.Failed(fmt.Errorf("%w: %d sessions are recorded already, at most %d",
			ErrBadRecord, len(r.records), MaxRecords()))

		return
	}

	r.carried = slices.DeleteFunc(r.carried, func(carried Record) bool {
		return carried.ID == replaced
	})
	r.records = append(r.records, record)
	r.syncLocked()
}

// The host is read with the lock held, so a session just recorded is in what it reads.
func (r *Recorder) syncLocked() {
	r.records = Track(r.records, r.deps.Live(), r.deps.Linked())
	kept := r.keptLocked()

	if r.wrote {
		if slices.Equal(kept, r.written) {
			return
		}
	}

	err := r.deps.Write(r.deps.Dir, kept)
	if err != nil {
		r.writeFailedLocked(err)

		return
	}

	r.written = kept
	r.wrote = true
	r.failure = ""
}

func (r *Recorder) writeFailedLocked(err error) {
	if err.Error() == r.failure {
		return
	}

	r.failure = err.Error()
	r.deps.Failed(err)
}

func (r *Recorder) keptLocked() []Record {
	room := max(MaxRecords()-len(r.records), 0)

	return slices.Concat(r.records, r.carried[:min(len(r.carried), room)])
}

func conversationOf(argv []string) string {
	for _, flag := range conversationFlags() {
		flagAt := slices.Index(argv, flag)
		if flagAt < 0 {
			continue
		}

		if flagAt+1 >= len(argv) {
			continue
		}

		if sessionarg.IsSessionID(argv[flagAt+1]) {
			return argv[flagAt+1]
		}
	}

	return ""
}

// Track keeps the records of sessions that still run; one being stopped must not come back.
func Track(records []Record, live []pty.Info, linked map[pty.ID]string) []Record {
	running := map[string]bool{}

	for _, info := range live {
		if info.ExitCode != nil {
			continue
		}

		if info.Stopping {
			continue
		}

		running[string(info.ID)] = true
	}

	kept := make([]Record, 0, len(records))

	for _, record := range records {
		if !running[record.ID] {
			continue
		}

		claudeID := linked[pty.ID(record.ID)]
		if sessionarg.IsSessionID(claudeID) {
			record.ClaudeSessionID = claudeID
		}

		kept = append(kept, record)
	}

	return kept
}
