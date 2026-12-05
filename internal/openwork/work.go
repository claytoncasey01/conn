// Package openwork is Open work: the open sprint's Jira tickets, and the runs started from them.
package openwork

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	tickEvery = 600 * time.Millisecond
	noClone   = "there is no clone to build in"
	noRepo    = "This run does not say which repository it builds in: choose a Default " +
		"repository in Settings, or start the ticket again."
)

const (
	moduleAtlassian = "atlassian"
	moduleSlack     = "slack"
)

// Found is a live session that belongs to a run: by its name or its folder.
type Found struct {
	ID        string
	PID       float64
	Status    string
	SessionID string
}

// Reply is an answer to the page: its HTTP code and its JSON body.
type Reply struct {
	Code int
	Body *js.Object
}

// Hooks are what a sprint read tells as it goes.
type Hooks struct {
	OnProgress func(line string)
	OnAuth     func(needing []string)
}

// Deps are what Work reads and calls.
type Deps struct {
	DataDir       string
	Dry           bool
	Settings      func() settings.Settings
	CloneFor      CloneFinder
	SeenRepos     func() []string
	OriginOf      func(folder string) string
	Sh            Sh
	ShInput       ShInput
	Helper        jira.Run
	FetchSprint   func(ctx context.Context, hooks Hooks) (jira.Sprint, error)
	Transition    func(ctx context.Context, key string, move jira.Move) (jira.Moved, error)
	Open          launch.Opener
	Claude        string
	HostedRunning func(hostedID string) bool
	Record        func(name string, ok bool, detail string)
	FindSession   func(name, cwd string) *Found
	Reply         func(ctx context.Context, sessionID, text string) Reply
	Bump          func()
	Now           func() float64
	Sleep         func(ctx context.Context, wait time.Duration)
	Logger        *log.Logger
}

type handle struct{ cancel context.CancelFunc }

// Work is Open work's state.
type Work struct {
	state

	deps     Deps
	ctx      context.Context
	mu       sync.Mutex
	work     sync.WaitGroup
	runsDir  string
	listFile string
}

type state struct {
	list         ticketList
	listFor      *string
	runs         *js.Map[*Record]
	handles      map[string]map[*handle]bool
	listHandle   *handle
	lastGit      map[string]float64
	busyPR       map[string]bool
	running      map[string]bool
	lastPoll     map[string]float64
	polling      map[string]bool
	pollError    map[string]string
	resumedAt    map[string]float64
	reviewMoving map[string]bool
	dryPolls     map[string]int
	dryFixed     map[string]bool
	dryHosted    map[string]string
}

// New is Work over deps: it makes the runs folder and reads the runs and the cached list.
func New(ctx context.Context, deps Deps) *Work {
	work := &Work{
		deps: deps, ctx: ctx, mu: sync.Mutex{}, work: sync.WaitGroup{},
		runsDir:  filepath.Join(deps.DataDir, "runs"),
		listFile: filepath.Join(deps.DataDir, "work-cache.json"),
	}
	work.state = state{
		list: emptyList(), listFor: nil, runs: js.NewMap[*Record](),
		handles: map[string]map[*handle]bool{}, listHandle: nil, lastGit: map[string]float64{},
		busyPR: map[string]bool{}, running: map[string]bool{}, lastPoll: map[string]float64{},
		polling: map[string]bool{}, pollError: map[string]string{},
		resumedAt: map[string]float64{}, reviewMoving: map[string]bool{},
		dryPolls: map[string]int{}, dryFixed: map[string]bool{},
		dryHosted: map[string]string{},
	}

	_ = os.MkdirAll(work.runsDir, folderMode)
	work.readCache()

	for _, record := range loadRecords(work.runsDir) {
		work.runs.Set(record.Key, record)
	}

	return work
}

// Run ticks every 600 ms until ctx ends, then waits for the work in flight.
func (w *Work) Run(ctx context.Context) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.work.Wait()

			return
		case <-ticker.C:
			w.safeTick()
		}
	}
}

// Settle waits for the work in flight.
func (w *Work) Settle() { w.work.Wait() }

// SettingsChanged takes a settings save.
func (w *Work) SettingsChanged() {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer w.recovered("open work settings change failed")

	w.sync()

	if !w.on() {
		w.offNow()
	} else if !w.deps.Dry {
		for _, key := range w.runs.Keys() {
			record, _ := w.runs.Get(key)
			if !researching(record) {
				continue
			}

			if problem := w.runProblem(record); problem != "" {
				w.interrupt(record, problem+" The research stopped; Retry starts it again once "+
					"that is fixed.")
			}
		}
	}

	w.bump()
}

func (w *Work) safeTick() {
	defer w.recovered("tick failed")

	w.Tick()
}

func (w *Work) recovered(what string) {
	failure := recover()
	if failure != nil {
		w.logf("%s %v", what, failure)
	}
}

func (w *Work) logf(format string, args ...any) {
	if w.deps.Logger != nil {
		w.deps.Logger.Printf(format, args...)
	}
}

type task struct {
	work     *Work
	borrowed bool
	handed   chan struct{}
}

// launch runs body on the caller's lock up to its first outside call, then on its own goroutine.
func (w *Work) launch(body func(step *task)) {
	running := &task{work: w, borrowed: true, handed: make(chan struct{})}

	w.work.Go(func() {
		defer running.finish()
		defer w.recovered("open work: background work failed")

		body(running)
	})

	<-running.handed
}

func (w *Work) held() *task { return &task{work: w, borrowed: false, handed: nil} }

func (t *task) outside(call func()) {
	if t.borrowed {
		t.borrowed = false
		close(t.handed)
	} else {
		t.work.mu.Unlock()
	}

	defer t.work.mu.Lock()

	call()
}

func (t *task) finish() {
	if t.borrowed {
		t.borrowed = false
		close(t.handed)

		return
	}

	t.work.mu.Unlock()
}

func (w *Work) settings() settings.Settings { return w.deps.Settings() }

func (w *Work) advisorOf(record *Record) string {
	return advisor.Or(record.Advisor, w.settings().Sessions.Advisor)
}

func (w *Work) now() float64 { return w.deps.Now() }

func (w *Work) on() bool { return jira.On(w.settings()) }

func (w *Work) moduleEnabled(name string) bool {
	current := w.settings()
	if len(current.Repos.Allow) == 0 {
		return false
	}

	return current.Switch(name)
}

func (w *Work) bump() {
	defer w.recovered("open work bump failed")

	if w.deps.Bump != nil {
		w.deps.Bump()
	}
}

func (w *Work) record(name string, ok bool, detail string) {
	if w.deps.Record != nil {
		w.deps.Record(name, ok, detail)
	}
}

func (w *Work) targetsNow(chosen []string) []Target {
	current := w.settings()
	all := BuildTargets(current, w.seen(), w.deps.CloneFor, DefaultBranch)

	for _, name := range chosen[:min(len(chosen), maxLegs)] {
		if slices.ContainsFunc(all, func(each Target) bool {
			return js.Lower(each.Repo) == js.Lower(name)
		}) {
			continue
		}

		if _, allowed := patternOf(name, current.Repos.Allow); allowed {
			all = append(all, targetFor(name, current, w.deps.CloneFor, DefaultBranch))
		}
	}

	return all
}

func (w *Work) chooseTargets(chosen []string, all []Target) ([]Target, []string) {
	return ChooseTargets(all, chosen, w.settings().Atlassian.Jira.BuildRepo)
}

func (w *Work) seen() []string {
	if w.deps.SeenRepos == nil {
		return nil
	}

	return w.deps.SeenRepos()
}

func (w *Work) allowed(repo string) bool { return repos.Allowed(repo, w.settings().Repos.Allow) }

func (w *Work) offNow() {
	if w.listHandle != nil {
		w.listHandle.cancel()
		w.listHandle = nil
		w.list.Fetching = false
		w.list.FetchStartedAt = nil
		w.list.Step = nil
	}

	for _, key := range w.runs.Keys() {
		record, _ := w.runs.Get(key)
		if researching(record) {
			w.interrupt(record, "Atlassian was turned off in Settings while this stage was "+
				"running. Retry starts it again once it is on.")
		}
	}
}

func researching(record *Record) bool {
	switch record.State {
	case stateStarting, stateResearching:
		return true
	}

	return false
}

func (w *Work) interrupt(record *Record, why string) {
	record.State = stateInterrupted
	record.Error = &why

	w.kill(record.Key)

	for _, agent := range record.Agents {
		stopAgent(agent)
	}

	w.touch(record)
}

func (w *Work) kill(key string) {
	for running := range w.handles[key] {
		running.cancel()
	}
}

func (w *Work) track(key string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(w.ctx)
	running := &handle{cancel: cancel}

	set := w.handles[key]
	if set == nil {
		set = map[*handle]bool{}
		w.handles[key] = set
	}

	set[running] = true

	return ctx, func() {
		delete(set, running)
		cancel()
	}
}
