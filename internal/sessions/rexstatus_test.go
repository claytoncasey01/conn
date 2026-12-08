package sessions_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

const (
	rexVersion   = "2.1.333"
	rexStartedAt = 1000
	rexReported  = 5000

	blockPIDDigits = 12
)

var errNoStatus = errors.New("rex failed")

type rexTerm struct {
	mutex    sync.Mutex
	status   *termapp.Status
	err      error
	screen   string
	typed    []string
	reads    int
	calls    int
	inFlight int
	most     int
	gate     chan struct{}
}

func newRexTerm(status *termapp.Status, screen string) *rexTerm {
	return &rexTerm{
		mutex: sync.Mutex{}, status: status, err: nil, screen: screen, typed: nil, reads: 0,
		calls: 0, inFlight: 0, most: 0, gate: nil,
	}
}

func done(stdout string) run.Result {
	return run.Result{
		Stdout: stdout, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

func (r *rexTerm) ops() termapp.Ops {
	return termapp.Ops{
		Paste: nil, Focus: nil, Close: nil,
		Type: func(_ context.Context, _ termapp.Terminal, text string) run.Result {
			r.mutex.Lock()
			defer r.mutex.Unlock()

			r.typed = append(r.typed, text)

			return done("")
		},
		Enter: func(context.Context, termapp.Terminal) run.Result { return done("") },
		Read: func(context.Context, termapp.Terminal, int) run.Result {
			r.mutex.Lock()
			defer r.mutex.Unlock()

			r.reads++

			return done(r.screen)
		},
		Status: r.read,
	}
}

// A status with no owner pid stands for every terminal: each read is owned by the block's pid.
func (r *rexTerm) read(_ context.Context, terminal termapp.Terminal) (*termapp.Status, error) {
	r.mutex.Lock()
	r.calls++
	r.inFlight++
	r.most = max(r.most, r.inFlight)
	gate := r.gate
	r.mutex.Unlock()

	if gate != nil {
		<-gate
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.inFlight--

	if r.status == nil {
		return nil, r.err
	}

	copied := *r.status
	if copied.OwnerPID == 0 {
		pid, err := strconv.Atoi(terminal.Pane[len(terminal.Pane)-blockPIDDigits:])
		if err != nil {
			return nil, fmt.Errorf("the block's pid: %w", err)
		}

		copied.OwnerPID = float64(pid)
	}

	return &copied, r.err
}

func (r *rexTerm) set(status *termapp.Status, err error) {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	r.status, r.err = status, err
}

func rexStatus(pid int, state, kind, message string) *termapp.Status {
	return &termapp.Status{
		State: state, Kind: kind, Message: message, OwnerPID: float64(pid), OwnerName: rexVersion,
		UpdatedAt: rexReported,
	}
}

func rexBlockOf(pid int) string {
	return fmt.Sprintf("block:00000000-0000-4000-8000-%012d", pid)
}

func (w *world) rexAt(pid int, sessionID, repo string) {
	w.t.Helper()

	if len(w.procs) == 1 {
		w.procs = append(w.procs, "700 1 /Applications/Rex Server.app/Contents/MacOS/rex",
			"710 700 /bin/zsh")
	}

	w.procs = append(w.procs, strconv.Itoa(pid)+" 710 claude")
	w.envs[float64(pid)] = "claude REX_BLOCK=" + rexBlockOf(pid)
	w.register(strconv.Itoa(pid)+".json", map[string]any{
		"pid": pid, "sessionId": sessionID, "cwd": w.folder("rex-"+strconv.Itoa(pid), repo),
		"name": "n" + strconv.Itoa(pid), "status": "busy", "statusUpdatedAt": 1,
		"startedAt": rexStartedAt, "version": rexVersion,
	})
}

func (w *world) rexWaiting(pid int, waitingFor string) {
	w.t.Helper()

	w.register(strconv.Itoa(pid)+".json", map[string]any{
		"pid": pid, "sessionId": "s1", "cwd": w.folder("rex-"+strconv.Itoa(pid), ""),
		"name": "n" + strconv.Itoa(pid), "status": "waiting", "waitingFor": waitingFor,
		"statusUpdatedAt": 1, "startedAt": rexStartedAt, "version": rexVersion,
	})
}

func (r *rexTerm) screenReads() int {
	r.mutex.Lock()
	defer r.mutex.Unlock()

	return r.reads
}

type rexCard struct {
	ID         string  `json:"id"`
	Status     string  `json:"status"`
	WaitingFor *string `json:"waitingFor"`
	Activity   string  `json:"activity"`
	Ask        *struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Options []any  `json:"options"`
	} `json:"ask"`
}

func (c rexCard) String() string {
	waiting := "nil"
	if c.WaitingFor != nil {
		waiting = *c.WaitingFor
	}

	return c.Status + "/" + waiting
}

func cardOf(t *testing.T, loop *sessions.Loop, pid int) rexCard {
	t.Helper()

	data, err := loop.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var got struct {
		Sessions []rexCard `json:"sessions"`
	}

	err = json.Unmarshal(data, &got)
	if err != nil {
		t.Fatal(err)
	}

	for _, card := range got.Sessions {
		if card.ID == strconv.Itoa(pid) {
			return card
		}
	}

	t.Fatalf("session %d is not shown: %s", pid, data)

	return rexCard{}
}

func waitForCard(t *testing.T, loop *sessions.Loop, pid int, ready func(rexCard) bool) rexCard {
	t.Helper()

	deadline := time.Now().Add(testtime.Scaled(12 * time.Second))
	card := cardOf(t, loop, pid)

	for !ready(card) {
		if time.Now().After(deadline) {
			t.Fatalf("session %d never got there, last %s", pid, card)
		}

		time.Sleep(20 * time.Millisecond)

		card = cardOf(t, loop, pid)
	}

	return card
}

func listening(t *testing.T, loop *sessions.Loop) {
	t.Helper()

	client := loop.Hub().Join()

	t.Cleanup(func() { loop.Hub().Leave(client) })
}

func rexWorld(t *testing.T, pid int, term *rexTerm) *sessions.Loop {
	t.Helper()

	fake := newWorld(t)
	fake.rexAt(pid, "s1", "")
	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)

	return loop
}

func showing(want string) func(rexCard) bool {
	return func(card rexCard) bool { return card.String() == want }
}

func TestRexStatusDecidesTheStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status *termapp.Status
		want   string
	}{
		{
			"blocked on a permission", rexStatus(30, "blocked", "permission", ""),
			"waiting/permission prompt",
		},
		{"blocked on a question", rexStatus(30, "blocked", "question", ""), "waiting/input needed"},
		{"blocked on a password", rexStatus(30, "blocked", "auth", ""), "waiting/password"},
		{"blocked on something new", rexStatus(30, "blocked", "sudo", ""), "waiting/input needed"},
		{"done", rexStatus(30, "done", "", ""), "idle/nil"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			loop := rexWorld(t, 30, newRexTerm(tt.status, idleBox))

			waitForCard(t, loop, 30, showing(tt.want))
		})
	}
}

func TestRexMessageIsTheActivity(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(31, "working", "", "Running the Go tests"), idleBox)
	loop := rexWorld(t, 31, term)

	waitForCard(t, loop, 31, func(card rexCard) bool {
		return card.Activity == "Running the Go tests"
	})

	term.set(rexStatus(31, "idle", "", "Running the Go tests"), nil)

	waitForCard(t, loop, 31, func(card rexCard) bool { return card.Status == "idle" })

	if card := cardOf(t, loop, 31); card.Activity != "" {
		t.Errorf("activity = %q, want the transcript's, none", card.Activity)
	}
}

func TestRexStatusFallsBackToTheRegistry(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status *termapp.Status
		err    error
	}{
		{"rex failing", nil, errNoStatus},
		{"no record", nil, nil},
		{"another process's record", rexStatus(99, "blocked", "permission", ""), nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			term := newRexTerm(rexStatus(32, "blocked", "permission", ""), idleBox)
			loop := rexWorld(t, 32, term)

			waitForCard(t, loop, 32, showing("waiting/permission prompt"))
			term.set(tt.status, tt.err)
			waitForCard(t, loop, 32, showing("busy/nil"))
		})
	}
}

func TestRexStatusIsDroppedWhenNoPageListens(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	fake.rexAt(33, "s1", "")
	fake.rex = newRexTerm(rexStatus(33, "blocked", "permission", ""), idleBox).ops()

	loop := start(t, fake)
	client := loop.Hub().Join()

	waitForCard(t, loop, 33, showing("waiting/permission prompt"))
	loop.Hub().Leave(client)
	waitForCard(t, loop, 33, showing("busy/nil"))
}

func TestRexAnswerWhileTheRegistryIsBusy(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(34, "blocked", "permission", ""), permissionScreen("ls"))
	loop := rexWorld(t, 34, term)

	card := waitForCard(t, loop, 34, func(card rexCard) bool {
		return card.Ask != nil && card.Ask.Kind == "permission"
	})

	reply := loop.Answer(t.Context(), "34", sessions.AnswerBody{
		AskID: card.Ask.ID, Choice: "1", Text: nil, HasChoice: true, HasText: false,
	})
	if reply.Code != 200 {
		t.Fatalf("answer = %d %s", reply.Code, body(reply))
	}

	term.mutex.Lock()
	defer term.mutex.Unlock()

	if fmt.Sprint(term.typed) != "[1]" {
		t.Errorf("typed %q, want [1]", term.typed)
	}
}

func TestRexPromptWithoutAMatchingKindHasNoButtons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		kind string
	}{
		{"a password", "auth"},
		{"no kind", ""},
		{"a question", "question"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			term := newRexTerm(rexStatus(35, "blocked", tt.kind, ""), permissionScreen("ls"))
			loop := rexWorld(t, 35, term)

			card := waitForCard(t, loop, 35, func(card rexCard) bool { return card.Ask != nil })
			if card.Ask.Kind != "unknown" {
				t.Errorf("kind = %q, want unknown", card.Ask.Kind)
			}

			if len(card.Ask.Options) != 0 {
				t.Errorf("options = %v, want none", card.Ask.Options)
			}
		})
	}
}

func TestRexPasswordPromptTakesNoText(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(36, "blocked", "auth", ""), idleBox)
	loop := rexWorld(t, 36, term)

	card := waitForCard(t, loop, 36, func(card rexCard) bool { return card.Ask != nil })
	if card.Ask.Kind != "unknown" {
		t.Errorf("kind = %q, want unknown", card.Ask.Kind)
	}

	text := "hunter2"
	reply := loop.Answer(t.Context(), "36", sessions.AnswerBody{
		AskID: card.Ask.ID, Choice: "", Text: &text, HasChoice: false, HasText: true,
	})

	if reply.Code == 200 {
		t.Fatalf("a text answer to a password prompt was sent: %s", body(reply))
	}

	term.mutex.Lock()
	defer term.mutex.Unlock()

	if len(term.typed) != 0 {
		t.Errorf("typed %q, want nothing", term.typed)
	}
}

func TestRexDoesNotUnlockATerminalOnlyPrompt(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		kind   string
		screen string
	}{
		{"no kind, an empty input box", "", idleBox},
		{"a permission, a permission prompt", "permission", permissionScreen("ls")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fake := newWorld(t)
			fake.rexAt(39, "s1", "")
			fake.rexWaiting(39, "sandbox request")

			term := newRexTerm(rexStatus(39, "blocked", tt.kind, ""), tt.screen)
			fake.rex = term.ops()

			loop := start(t, fake)
			listening(t, loop)

			card := waitForCard(t, loop, 39, func(card rexCard) bool { return card.Ask != nil })
			if card.String() != "waiting/sandbox request" {
				t.Errorf("card = %s, want waiting/sandbox request", card)
			}

			if len(card.Ask.Options) != 0 {
				t.Errorf("options = %v, want none", card.Ask.Options)
			}

			if reply := loop.Reply(t.Context(), "39", "yes"); reply.Code == 200 {
				t.Errorf("a reply was sent: %s", body(reply))
			}
		})
	}
}

func TestTheScreenIsNotReadWhileRexSaysTheSessionWorks(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	fake.rexAt(29, "s1", "")
	fake.rexWaiting(29, "input needed")

	term := newRexTerm(rexStatus(29, "working", "", ""), idleBox)
	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)

	waitForCard(t, loop, 29, showing("busy/nil"))
	time.Sleep(testtime.Scaled(500 * time.Millisecond))

	before := term.screenReads()

	time.Sleep(testtime.Scaled(2500 * time.Millisecond))

	if after := term.screenReads(); after != before {
		t.Errorf("the screen was read %d times while Rex said working", after-before)
	}
}

func TestTheScreenIsReadOnceRexSaysTheSessionWaits(t *testing.T) {
	t.Parallel()

	term := newRexTerm(rexStatus(28, "blocked", "question", ""), idleBox)
	loop := rexWorld(t, 28, term)

	waitForCard(t, loop, 28, showing("waiting/input needed"))

	deadline := time.Now().Add(testtime.Scaled(12 * time.Second))
	for term.screenReads() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the screen was never read while Rex said blocked and the file busy")
		}

		time.Sleep(20 * time.Millisecond)
	}
}

func TestRexReportIsNotCarriedAcrossAClear(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	fake.rexAt(37, "s1", "")

	term := newRexTerm(rexStatus(37, "blocked", "permission", ""), idleBox)
	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)

	waitForCard(t, loop, 37, showing("waiting/permission prompt"))

	term.mutex.Lock()
	term.gate = make(chan struct{})
	gate := term.gate
	term.mutex.Unlock()

	t.Cleanup(func() { close(gate) })

	fake.rexAt(37, "s2", "")
	waitForCard(t, loop, 37, showing("busy/nil"))
}

func TestHiddenRexSessionsAreNotAsked(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	fake.rexAt(38, "s1", "acme/hidden")

	term := newRexTerm(rexStatus(38, "blocked", "permission", ""), idleBox)
	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)
	read(t, loop)
	time.Sleep(testtime.Scaled(1500 * time.Millisecond))

	term.mutex.Lock()
	defer term.mutex.Unlock()

	if term.calls != 0 {
		t.Errorf("status read %d times, want none", term.calls)
	}
}

func TestStatusReadsAreBounded(t *testing.T) {
	t.Parallel()

	fake := newWorld(t)
	term := newRexTerm(nil, idleBox)
	term.gate = make(chan struct{})

	for pid := 40; pid < 46; pid++ {
		fake.rexAt(pid, "s"+strconv.Itoa(pid), "")
	}

	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)
	t.Cleanup(func() { close(term.gate) })

	time.Sleep(testtime.Scaled(1500 * time.Millisecond))

	term.mutex.Lock()
	defer term.mutex.Unlock()

	if term.most != 4 {
		t.Errorf("at most %d reads at once, want 4", term.most)
	}
}

func manyRexSessions(t *testing.T, count int, term *rexTerm) *sessions.Loop {
	t.Helper()

	fake := newWorld(t)
	for pid := 100; pid < 100+count; pid++ {
		fake.rexAt(pid, "s"+strconv.Itoa(pid), "")
	}

	fake.rex = term.ops()

	loop := start(t, fake)
	listening(t, loop)

	return loop
}

func TestEveryRexSessionGetsRead(t *testing.T) {
	t.Parallel()

	const count = 20

	term := newRexTerm(rexStatus(0, "blocked", "permission", ""), idleBox)
	loop := manyRexSessions(t, count, term)

	for pid := 100; pid < 100+count; pid++ {
		waitForCard(t, loop, pid, showing("waiting/permission prompt"))
	}
}

func TestAReportRexStopsRefreshingExpires(t *testing.T) {
	t.Parallel()

	const count = 6

	term := newRexTerm(rexStatus(0, "blocked", "permission", ""), idleBox)
	loop := manyRexSessions(t, count, term)

	for pid := 100; pid < 100+count; pid++ {
		waitForCard(t, loop, pid, showing("waiting/permission prompt"))
	}

	term.mutex.Lock()
	term.gate = make(chan struct{})
	gate := term.gate
	term.mutex.Unlock()

	t.Cleanup(func() { close(gate) })

	for pid := 100; pid < 100+count; pid++ {
		waitForCard(t, loop, pid, showing("busy/nil"))
	}
}
