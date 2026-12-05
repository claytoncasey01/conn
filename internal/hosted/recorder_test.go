package hosted_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/claytoncasey01/conn/internal/hosted"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
)

var errDiskFull = errors.New("no space left on device")

type world struct {
	mu       sync.Mutex
	live     []pty.Info
	linked   map[pty.ID]string
	writes   [][]hosted.Record
	writeErr error
	failures []error
}

func newWorld() *world {
	return &world{mu: sync.Mutex{}, live: nil, linked: map[pty.ID]string{}}
}

func (w *world) recorder() *hosted.Recorder {
	return hosted.NewRecorder(hosted.RecorderDeps{
		Dir: "/data",
		Live: func() []pty.Info {
			w.mu.Lock()
			defer w.mu.Unlock()

			return slices.Clone(w.live)
		},
		Linked: func() map[pty.ID]string {
			w.mu.Lock()
			defer w.mu.Unlock()

			return w.linked
		},
		Write: func(_ string, records []hosted.Record) error {
			w.mu.Lock()
			defer w.mu.Unlock()

			w.writes = append(w.writes, slices.Clone(records))

			return w.writeErr
		},
		Failed: func(err error) { w.failures = append(w.failures, err) },
	})
}

func (w *world) run(index int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.live = append(w.live, pty.Info{ID: pty.ID(hostID(index)), Name: "", Dir: "", PID: 0})
}

func (w *world) stopping(index int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for position := range w.live {
		if w.live[position].ID == pty.ID(hostID(index)) {
			w.live[position].Stopping = true
		}
	}
}

func (w *world) end(index int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	code := 0

	for position := range w.live {
		if w.live[position].ID == pty.ID(hostID(index)) {
			w.live[position].ExitCode = &code
		}
	}
}

func (w *world) liveNow() []pty.Info {
	w.mu.Lock()
	defer w.mu.Unlock()

	return slices.Clone(w.live)
}

func (w *world) last() []hosted.Record {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(w.writes) == 0 {
		return nil
	}

	return w.writes[len(w.writes)-1]
}

func (w *world) writeCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()

	return len(w.writes)
}

func started(recorder *hosted.Recorder, index int) hosted.Record {
	want := record(index)
	want.ClaudeSessionID = ""
	recorder.Started(want.Owner, pty.ID(want.ID), pty.Spec{
		Argv: []string{"/opt/claude"}, Dir: want.Dir, Env: nil, Name: want.Name,
	}, "")

	return want
}

func TestRecorderWritesASessionAsItStarts(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)

	want := started(recorder, 0)

	if !slices.Equal(setting.last(), []hosted.Record{want}) {
		t.Errorf("wrote %+v, want %+v", setting.last(), []hosted.Record{want})
	}
}

func TestRecorderDropsASessionOnceItEnds(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)
	setting.run(1)
	started(recorder, 0)
	kept := started(recorder, 1)

	setting.end(0)
	recorder.Sync()

	if !slices.Equal(setting.last(), []hosted.Record{kept}) {
		t.Errorf("wrote %+v, want only %+v", setting.last(), kept)
	}
}

func TestRecorderKeepsWhatRanAtTheFreeze(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)
	setting.run(1)

	first := started(recorder, 0)
	second := started(recorder, 1)

	recorder.Freeze()

	writes := setting.writeCount()

	setting.end(0)
	setting.end(1)
	recorder.Sync()
	recorder.Freeze()

	if setting.writeCount() != writes {
		t.Errorf("wrote %d times after the freeze", setting.writeCount()-writes)
	}

	if !slices.Equal(setting.last(), []hosted.Record{first, second}) {
		t.Errorf("the record is %+v, want both sessions", setting.last())
	}
}

func TestRecorderDoesNotRecordASessionBeingStoppedAtTheFreeze(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)
	setting.run(1)
	started(recorder, 0)
	kept := started(recorder, 1)

	setting.stopping(0)
	recorder.Freeze()

	if !slices.Equal(setting.last(), []hosted.Record{kept}) {
		t.Errorf("the record is %+v, want only %+v", setting.last(), kept)
	}
}

func TestRecorderDoesNotRecordASessionThatEndedBeforeTheFreeze(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)
	setting.run(1)
	started(recorder, 0)
	kept := started(recorder, 1)

	setting.end(0)
	recorder.Freeze()

	if !slices.Equal(setting.last(), []hosted.Record{kept}) {
		t.Errorf("the record is %+v, want only %+v", setting.last(), kept)
	}
}

func TestRecorderTakesClaudesIDOnceLinked(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	setting.run(0)

	want := started(recorder, 0)

	setting.mu.Lock()
	setting.linked[pty.ID(want.ID)] = otherClaude
	setting.mu.Unlock()

	recorder.Sync()

	want.ClaudeSessionID = otherClaude
	if !slices.Equal(setting.last(), []hosted.Record{want}) {
		t.Errorf("wrote %+v, want %+v", setting.last(), want)
	}
}

func TestRecorderReplacesAnEarlierLaunchsRecordOnItsFirstSync(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()

	recorder.Sync()

	if setting.writeCount() != 1 {
		t.Fatalf("wrote %d times, want once", setting.writeCount())
	}

	if len(setting.last()) != 0 {
		t.Errorf("wrote %+v, want no sessions", setting.last())
	}

	recorder.Sync()

	if setting.writeCount() != 1 {
		t.Errorf("an unchanged record was written again")
	}
}

func TestRecorderSaysAWriteThatFailedAndTriesAgain(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	setting.writeErr = errDiskFull
	recorder := setting.recorder()

	recorder.Sync()

	if len(setting.failures) != 1 {
		t.Fatalf("said %d failures, want 1", len(setting.failures))
	}

	setting.mu.Lock()
	setting.writeErr = nil
	setting.mu.Unlock()

	recorder.Sync()

	if setting.writeCount() != 2 {
		t.Errorf("wrote %d times, want a second try", setting.writeCount())
	}
}

func TestRecorderOpenerRecordsOnlyHostedSessions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		opened   launch.Opened
		wantKept int
	}{
		{"inside Conn", launch.Opened{OK: true, HostedID: pty.ID(hostID(0))}, 1},
		{"in a terminal app", launch.Opened{OK: true, HostedID: ""}, 0},
		{"a line to paste", launch.Opened{OK: false, ManualCommand: "claude"}, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting := newWorld()
			setting.run(0)
			recorder := setting.recorder()
			open := func(context.Context, pty.Spec) launch.Opened { return tt.opened }

			got := recorder.Opener(hosted.OwnerReviews, open)(t.Context(), pty.Spec{
				Argv: []string{"/opt/claude"}, Dir: "/data/reviews/pr/repo", Env: nil,
				Name: "pr-1",
			})

			if got != tt.opened {
				t.Errorf("the opener answered %+v, want %+v", got, tt.opened)
			}

			if len(recorder.Records()) != tt.wantKept {
				t.Errorf("recorded %d, want %d", len(recorder.Records()), tt.wantKept)
			}
		})
	}
}

func TestRecorderDoesNotRecordWhatItCouldNotReadBack(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	setting.run(0)
	recorder := setting.recorder()

	recorder.Started(hosted.OwnerReviews, pty.ID(hostID(0)), pty.Spec{
		Argv: []string{"/opt/claude"}, Dir: "relative/folder", Env: nil, Name: "pr-1",
	}, "")

	if len(recorder.Records()) != 0 {
		t.Errorf("recorded %+v", recorder.Records())
	}

	if len(setting.failures) != 1 {
		t.Errorf("said %d failures, want 1", len(setting.failures))
	}
}

func TestRecorderKeepsTheConversationAResumeStartedOn(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	setting.run(0)
	recorder := setting.recorder()
	want := record(0)

	recorder.Started(want.Owner, pty.ID(want.ID), pty.Spec{
		Argv: []string{"/opt/claude"}, Dir: want.Dir, Env: nil, Name: want.Name,
	}, want.ClaudeSessionID)

	if !slices.Equal(setting.last(), []hosted.Record{want}) {
		t.Errorf("wrote %+v, want %+v", setting.last(), want)
	}
}

func resumedFrom(recorder *hosted.Recorder, index, newIndex int) hosted.Record {
	from := record(index)
	recorder.Resumed(from, pty.ID(hostID(newIndex)), pty.Spec{
		Argv: []string{"/opt/claude"}, Dir: from.Dir, Env: nil, Name: from.Name,
	})

	want := from
	want.ID = hostID(newIndex)

	return want
}

func TestRecorderCarriesTheRecordsNotYetResumed(t *testing.T) {
	t.Parallel()

	const newIndex = 20

	setting := newWorld()
	recorder := setting.recorder()
	recorder.Carry(manyRecords(3))

	setting.run(newIndex)

	resumed := resumedFrom(recorder, 1, newIndex)

	want := []hosted.Record{resumed, record(0), record(2)}
	if !slices.Equal(setting.last(), want) {
		t.Errorf("wrote %+v, want %+v", setting.last(), want)
	}
}

func TestRecorderFreezesWhatItCarries(t *testing.T) {
	t.Parallel()

	const newIndex = 20

	setting := newWorld()
	recorder := setting.recorder()
	recorder.Carry(manyRecords(2))
	setting.run(newIndex)

	resumed := resumedFrom(recorder, 0, newIndex)

	recorder.Freeze()
	setting.end(newIndex)
	recorder.Sync()

	want := []hosted.Record{resumed, record(1)}
	if !slices.Equal(setting.last(), want) {
		t.Errorf("the record is %+v, want %+v", setting.last(), want)
	}
}

func TestRecorderDropsWhatItNoLongerCarries(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()
	recorder.Carry(manyRecords(2))
	recorder.Carry(nil)
	recorder.Sync()

	if len(setting.last()) != 0 {
		t.Errorf("wrote %+v, want no sessions", setting.last())
	}
}

func TestRecorderDoesNotRecordASessionStartedAfterTheFreeze(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	recorder := setting.recorder()
	recorder.Freeze()

	writes := setting.writeCount()

	setting.run(0)
	started(recorder, 0)
	resumedFrom(recorder, 1, 0)

	if len(recorder.Records()) != 0 {
		t.Errorf("recorded %+v after the freeze", recorder.Records())
	}

	if setting.writeCount() != writes {
		t.Errorf("wrote %d times after the freeze", setting.writeCount()-writes)
	}
}

func TestRecorderCarriesOnlyWhatFits(t *testing.T) {
	t.Parallel()

	const ownIndex = 20

	setting := newWorld()
	recorder := setting.recorder()
	recorder.Carry(manyRecords(hosted.MaxRecords()))
	setting.run(ownIndex)

	own := started(recorder, ownIndex)

	want := slices.Concat([]hosted.Record{own}, manyRecords(hosted.MaxRecords()-1))
	if !slices.Equal(setting.last(), want) {
		t.Errorf("wrote %d records, want %d with the module's own first", len(setting.last()),
			len(want))
	}
}

func TestRecorderOpenerRecordsTheConversationItResumes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		argv []string
		want string
	}{
		{"a resumed conversation", []string{"/opt/claude", "--resume", claudeID}, claudeID},
		{"a resumed conversation after rules", []string{
			"/opt/claude", "--disallowedTools", "Bash(git push:*)", "--resume", claudeID,
			"--name", "x",
		}, claudeID},
		{"a new conversation", []string{"/opt/claude", "--name", "x"}, ""},
		{"an id that is not a UUID", []string{"/opt/claude", "--resume", "--continue"}, ""},
		{"--resume last", []string{"/opt/claude", "--resume"}, ""},
		{"a new conversation Conn named", []string{
			"/opt/claude", "--session-id", claudeID, "--name", "x",
		}, claudeID},
		{"a session id that is not a UUID", []string{"/opt/claude", "--session-id", "x"}, ""},
		{"--session-id last", []string{"/opt/claude", "--session-id"}, ""},
		{"--resume before --session-id", []string{
			"/opt/claude", "--resume", claudeID, "--session-id", otherClaude,
		}, claudeID},
		{"--session-id before --resume", []string{
			"/opt/claude", "--session-id", otherClaude, "--resume", claudeID,
		}, claudeID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			setting := newWorld()
			setting.run(0)
			recorder := setting.recorder()
			open := func(context.Context, pty.Spec) launch.Opened {
				return launch.Opened{OK: true, HostedID: pty.ID(hostID(0))}
			}

			recorder.Opener(hosted.OwnerHistory, open)(t.Context(), pty.Spec{
				Argv: tt.argv, Dir: "/work/widgets", Env: nil, Name: "fix widget",
			})

			records := recorder.Records()
			if len(records) != 1 {
				t.Fatalf("recorded %+v, want the session", records)
			}

			if records[0].ClaudeSessionID != tt.want {
				t.Errorf("recorded conversation %q, want %q", records[0].ClaudeSessionID, tt.want)
			}
		})
	}
}

func TestRecorderSaysTheSameWriteFailureOnce(t *testing.T) {
	t.Parallel()

	setting := newWorld()
	setting.writeErr = errDiskFull
	recorder := setting.recorder()

	recorder.Sync()
	recorder.Sync()
	recorder.Sync()

	if len(setting.failures) != 1 {
		t.Fatalf("said %d failures, want 1", len(setting.failures))
	}

	setting.mu.Lock()
	setting.writeErr = nil
	setting.mu.Unlock()

	recorder.Sync()
	setting.run(0)

	setting.mu.Lock()
	setting.writeErr = errDiskFull
	setting.mu.Unlock()

	started(recorder, 0)

	if len(setting.failures) != 2 {
		t.Errorf("said %d failures, want the new one said", len(setting.failures))
	}
}

func TestRecorderSaysAFolderAtTheRecordsNameOnce(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	err := os.Mkdir(filepath.Join(dir, hosted.FileName), 0o700)
	if err != nil {
		t.Fatal(err)
	}

	var failures []error

	recorder := hosted.NewRecorder(hosted.RecorderDeps{
		Dir: dir, Live: func() []pty.Info { return nil },
		Linked: func() map[pty.ID]string { return nil }, Write: hosted.Write,
		Failed: func(err error) { failures = append(failures, err) },
	})

	recorder.Sync()
	recorder.Sync()
	recorder.Sync()

	if len(failures) != 1 {
		t.Errorf("said %d failures, want 1: %v", len(failures), failures)
	}
}

func TestRecorderRefusesARecordThatWouldNotReadBack(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	setting := newWorld()

	var failures []error

	recorder := hosted.NewRecorder(hosted.RecorderDeps{
		Dir: dir, Live: func() []pty.Info { return setting.live },
		Linked: func() map[pty.ID]string { return nil }, Write: hosted.Write,
		Failed: func(err error) { failures = append(failures, err) },
	})

	for index := range 3 {
		setting.run(index)

		spec := pty.Spec{
			Argv: []string{"/opt/claude"}, Dir: record(index).Dir, Env: nil,
			Name: record(index).Name,
		}
		if index == 1 {
			spec.Name = strings.Repeat("\xff", hosted.MaxNameBytes/2)
		}

		recorder.Started(hosted.OwnerOpenWork, pty.ID(hostID(index)), spec, "")
	}

	recorder.Freeze()

	records, err := hosted.Read(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 2 {
		t.Errorf("the record holds %d sessions, want the two it can write", len(records))
	}

	if len(failures) != 1 {
		t.Errorf("said %d failures, want the one record refused: %v", len(failures), failures)
	}
}

func worstRecord(index int) (pty.ID, pty.Spec) {
	return pty.ID(hostID(index)), pty.Spec{
		Argv: []string{"/opt/claude"}, Dir: "/" + strings.Repeat("<", hosted.MaxDirBytes-1),
		Env: nil, Name: strings.Repeat("&", hosted.MaxNameBytes),
	}
}

func startWorst(setting *world, recorder *hosted.Recorder, first, count int) {
	for index := first; index < first+count; index++ {
		setting.run(index)

		hostedID, spec := worstRecord(index)
		recorder.Started(hosted.OwnerOpenWork, hostedID, spec, "")
	}
}

func writingRecorder(dir string, setting *world, failures *[]error) *hosted.Recorder {
	return hosted.NewRecorder(hosted.RecorderDeps{
		Dir: dir, Live: setting.liveNow, Linked: func() map[pty.ID]string { return nil },
		Write: hosted.Write, Failed: func(err error) { *failures = append(*failures, err) },
	})
}

func TestRecorderKeepsTheMostSessionsOfTheLongestRecords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		more         int
		ended        bool
		wantRecords  int
		wantFailures int
	}{
		{"as many as a host runs", 0, false, hosted.MaxRecords(), 0},
		{"one more", 1, false, hosted.MaxRecords(), 1},
		{"one more, then one ends and another starts", 1, true, hosted.MaxRecords(), 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir, setting := t.TempDir(), newWorld()

			var failures []error

			recorder := writingRecorder(dir, setting, &failures)
			startWorst(setting, recorder, 0, hosted.MaxRecords()+tt.more)

			if tt.ended {
				setting.end(0)
				startWorst(setting, recorder, recordsTried, 1)
			}

			records, err := hosted.Read(dir)
			if err != nil {
				t.Fatal(err)
			}

			if len(records) != tt.wantRecords {
				t.Errorf("the record holds %d sessions, want %d", len(records), tt.wantRecords)
			}

			if len(failures) != tt.wantFailures {
				t.Errorf("said %d failures, want %d: %v", len(failures), tt.wantFailures, failures)
			}

			newest := slices.ContainsFunc(records, func(each hosted.Record) bool {
				return each.ID == hostID(recordsTried)
			})
			if newest != tt.ended {
				t.Errorf("the session started after one ended is recorded: %v, want %v", newest,
					tt.ended)
			}
		})
	}
}
