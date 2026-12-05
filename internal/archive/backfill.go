package archive

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/claude"
	"github.com/claytoncasey01/conn/internal/history"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/snapshot"
)

const (
	// MinAgeMs is how recently touched a transcript may be and still be skipped as maybe live.
	MinAgeMs = 120_000
	// FollowUpSlackMs is how long past MinAgeMs the one follow-up pass waits.
	FollowUpSlackMs = 5_000
	headCwdBytes    = 65_536
	headCwdLines    = 100
)

// Progress is how far a pass is.
type Progress struct {
	Total, Done, Imported, Skipped, Failed int
}

// Backfill brings the archive up to date with the transcripts on disk.
type Backfill struct {
	DB         *history.DB
	Root       string
	Env        Env
	Gate       *Gate
	Leads      *sessions.Leads
	LiveIDs    func() map[string]bool
	MinAgeMs   float64
	OnProgress func(Progress)
	Now        func() float64
}

// HeadCwd is the working folder a transcript names in its first lines, or "".
func HeadCwd(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}

	defer func() { _ = file.Close() }()

	buffer := make([]byte, headCwdBytes)

	got, err := io.ReadFull(file, buffer)
	if err != nil {
		if got == 0 {
			return ""
		}
	}

	lines := strings.SplitN(js.DecodeUTF8(buffer[:got], false), "\n", headCwdLines+1)

	for _, line := range lines[:min(len(lines), headCwdLines)] {
		if !strings.Contains(line, `"cwd"`) {
			continue
		}

		parsed, err := js.Parse([]byte(line))
		if err != nil {
			continue
		}

		object, _ := parsed.(*js.Object)
		cwd, _ := object.Get("cwd")

		if text, isText := cwd.(string); isText {
			if filepath.IsAbs(text) {
				return text
			}
		}
	}

	return ""
}

// Pass is one pass over every transcript under the root.
func (b *Backfill) Pass(ctx context.Context) (Progress, int) {
	started := b.Now()
	tooNew := 0
	found := Discover(b.Root)
	progress := Progress{Total: len(found), Done: 0, Imported: 0, Skipped: 0, Failed: 0}
	b.report(progress)

	for _, file := range found {
		if ctx.Err() != nil {
			break
		}

		outcome, err := b.one(ctx, file)

		switch {
		case err != nil:
			progress.Failed++

			_ = b.DB.RecordFailure(ctx, file.SessionID, err.Error())
		case outcome == outcomeTooNew:
			progress.Skipped++
			tooNew++
		case outcome == outcomeImported:
			progress.Imported++
		default:
			progress.Skipped++
		}

		progress.Done++
		b.report(progress)
	}

	ids := make([]string, 0, len(found))
	for _, file := range found {
		ids = append(ids, file.SessionID)
	}

	_, _ = b.DB.ClearFailuresExcept(ctx, ids, started)

	return progress, tooNew
}

func (b *Backfill) report(progress Progress) {
	if b.OnProgress != nil {
		b.OnProgress(progress)
	}
}

const (
	outcomeSkipped = iota
	outcomeImported
	outcomeTooNew
)

func (b *Backfill) one(ctx context.Context, file Transcript) (int, error) {
	sessionID := file.SessionID
	if b.LiveIDs()[sessionID] {
		return outcomeSkipped, nil
	}

	if b.settingUp() {
		return outcomeSkipped, nil
	}

	settled, final, err := b.DB.FinalSize(ctx, sessionID)
	if err != nil {
		return outcomeSkipped, fmt.Errorf("%w", err)
	}

	if final {
		if file.Size <= settled {
			return outcomeSkipped, nil
		}
	}

	if b.teammate(ctx, file) {
		return outcomeSkipped, nil
	}

	if b.Now()-file.MtimeMs < b.minAge() {
		return outcomeTooNew, nil
	}

	if b.offTheList(file.Path) {
		return outcomeSkipped, nil
	}

	return b.replay(ctx, file, final)
}

func (b *Backfill) settingUp() bool {
	if b.Gate == nil {
		return false
	}

	return b.Gate.Setup()
}

func (b *Backfill) offTheList(path string) bool {
	if b.Gate == nil {
		return false
	}

	repo := folderRepo(HeadCwd(path), b.Env)
	if repo == "" {
		return false
	}

	return !b.Gate.admits(repo)
}

func (b *Backfill) replay(ctx context.Context, file Transcript, final bool) (int, error) {
	replayed, found := Replay(file.Path, b.Leads)
	if !found {
		_ = b.DB.ClearFailure(ctx, file.SessionID)

		return outcomeSkipped, nil
	}

	if strings.HasPrefix(replayed.Parts.Lead.Title, claude.HelperPrefix) {
		return outcomeSkipped, nil
	}

	return b.write(ctx, replayed, final)
}

func (b *Backfill) minAge() float64 {
	if b.MinAgeMs == 0 {
		return MinAgeMs
	}

	return b.MinAgeMs
}

// A checkpoint written for a teammate's transcript would be counted twice, so it goes.
func (b *Backfill) teammate(ctx context.Context, file Transcript) bool {
	tag := sessions.ReadTeamHead(file.Path).Tag
	if tag == nil {
		return false
	}

	lead := b.Leads.Path(file.Path, *tag, sessions.LeadOpts{Limit: -1, FirstAt: nil, First: ""})
	if lead == "" {
		return false
	}

	_, _ = b.DB.DeleteIfNotFinal(ctx, file.SessionID)
	_ = b.DB.ClearFailure(ctx, file.SessionID)

	return true
}

func (b *Backfill) write(ctx context.Context, replayed Replayed, settled bool) (int, error) {
	sessionID := replayed.SessionID

	had, found, err := b.DB.Get(ctx, sessionID)
	if err != nil {
		return outcomeSkipped, fmt.Errorf("%w", err)
	}

	if !found {
		fresh := FromReplay(replayed, ReplayOpts{
			Source: sourceBackfill, Kind: sessions.KindAdhoc, Name: "", PR: nil, Run: nil, PID: 0,
			StartedAt: 0, Cwd: "",
		}, b.Env)
		if !b.Gate.admits(fresh.Repo) {
			return outcomeSkipped, nil
		}

		added, err := b.DB.InsertIfAbsent(ctx, fresh)
		if err != nil {
			return outcomeSkipped, fmt.Errorf("%w", err)
		}

		_ = b.DB.ClearFailure(ctx, sessionID)

		if added {
			return outcomeImported, nil
		}

		return outcomeSkipped, nil
	}

	return b.repair(ctx, replayed, had, settled)
}

func (b *Backfill) repair(ctx context.Context, replayed Replayed, had history.Stored,
	settled bool,
) (int, error) {
	sessionID := replayed.SessionID
	detail := had.Detail
	pid, _ := detailValue(detail, "pid").(float64)
	cwd, _ := detailValue(detail, "cwd").(string)

	entry := FromReplay(replayed, ReplayOpts{
		Source: had.Row.Source, Kind: had.Row.Kind, Name: had.Row.Name, PR: storedPR(detail),
		Run: nil, PID: pid, StartedAt: had.Row.StartedAt, Cwd: cwd,
	}, b.Env)

	rowRepo := ""
	if had.Row.Repo != nil {
		rowRepo = *had.Row.Repo
	}

	if !b.Gate.admits(firstText(entry.Repo, rowRepo)) {
		return outcomeSkipped, nil
	}

	entry.Outcome = had.Row.Outcome

	info, _, err := b.DB.ResumeInfo(ctx, sessionID)
	if err != nil {
		return outcomeSkipped, fmt.Errorf("%w", err)
	}

	entry.Named = info.Named
	if replayed.Parts.Lead.Title != "" {
		entry.Named = true
	}

	err = b.DB.Upsert(ctx, entry)
	if err != nil {
		return outcomeSkipped, fmt.Errorf("%w", err)
	}

	if settled {
		_ = b.DB.MarkSummaryStale(ctx, sessionID)
	}

	_ = b.DB.ClearFailure(ctx, sessionID)

	return outcomeImported, nil
}

func detailValue(detail *js.Object, key string) any {
	value, _ := detail.Get(key)

	return value
}

func storedPR(detail *js.Object) *snapshot.PR {
	stored, _ := detailValue(detail, "pr").(*js.Object)
	if stored == nil {
		return nil
	}

	number, _ := detailValue(stored, "number").(float64)
	url, _ := detailValue(stored, "url").(string)

	return &snapshot.PR{Number: number, URL: url}
}

// Runner runs the backfill one pass at a time.
type Runner struct {
	mutex       sync.Mutex
	running     bool
	again       bool
	followUp    bool
	pass        func() int
	followAfter time.Duration
}

// NewRunner runs pass, which says how many transcripts were too new.
func NewRunner(pass func() int, followUp time.Duration) *Runner {
	return &Runner{
		mutex: sync.Mutex{}, running: false, again: false, followUp: false, pass: pass,
		followAfter: followUp,
	}
}

// Request asks for a pass: it starts now when none is running, else once the running one ends.
func (r *Runner) Request() {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	if r.running {
		r.again = true

		return
	}

	r.running = true

	go r.loop()
}

func (r *Runner) loop() {
	for {
		r.mutex.Lock()
		r.again = false
		r.mutex.Unlock()

		tooNew := r.pass()

		r.mutex.Lock()

		if tooNew > 0 {
			if !r.followUp {
				r.followUp = true

				time.AfterFunc(r.followAfter, func() {
					r.mutex.Lock()
					r.followUp = false
					r.mutex.Unlock()
					r.Request()
				})
			}
		}

		if !r.again {
			r.running = false
			r.mutex.Unlock()

			return
		}

		r.mutex.Unlock()
	}
}
