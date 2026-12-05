// Package modules keeps each module's state (GitHub, Slack, Atlassian) and one line saying why.
package modules

import (
	"context"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/flight"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/settings"
)

// State is where a module stands.
type State string

// The states a module can be in.
const (
	StateUnchecked State = "unchecked"
	StateOK        State = "ok"
	StateFailing   State = "failing"
	StateOff       State = "off"
)

// The lines shown for a module that is off, and one nobody has checked.
const (
	OffText       = "Off: conn makes no calls"
	UncheckedText = "Not checked yet"
)

const (
	maxDetail = 200

	ellipsis = "..."
)

var unsafeCharacters = regexp.MustCompile(
	`[\x00-\x1f\x7f\x{061c}\x{200e}\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]`)

// Status is one module's state, as the Settings page shows it.
type Status struct {
	State  State  `json:"state"`
	Detail string `json:"detail"`
	At     *int64 `json:"at"`
}

// All is every module's status, in the order the page lists them.
type All struct {
	GitHub    Status `json:"github"`
	Slack     Status `json:"slack"`
	Atlassian Status `json:"atlassian"`
}

// ProbeResult is what one look at a module found.
type ProbeResult struct {
	OK     bool
	Detail string
}

// Probe looks at a module once.
type Probe func(ctx context.Context) (ProbeResult, error)

// Names are the modules, in the order the page lists them.
func Names() []string {
	return []string{settings.ModuleGitHub, settings.ModuleSlack, settings.ModuleAtlassian}
}

// IsModule reports whether name is a module.
func IsModule(name string) bool { return slices.Contains(Names(), name) }

// CleanDetail is text as one line of plain text, cut to maxUnits UTF-16 units with "...".
func CleanDetail(text string, maxUnits int) string {
	clean := js.Trim(js.CollapseSpace(unsafeCharacters.ReplaceAllLiteralString(text, " ")))
	if js.Len(clean) <= maxUnits {
		return clean
	}

	return js.Slice(clean, maxUnits-len(ellipsis)) + ellipsis
}

// Deps are what Statuses reads.
type Deps struct {
	// Not Store.ModuleEnabled, which is false for every module in setup.
	Enabled func(name string) bool
	Probes  map[string]Probe
	Now     func() time.Time
}

// Statuses holds every module's status.
type Statuses struct {
	mu      sync.Mutex
	known   map[string]Status
	running flight.Group[string, Status]
	deps    Deps
}

// NewStatuses holds nothing yet: every module that is on is unchecked.
func NewStatuses(deps Deps) *Statuses {
	for _, name := range Names() {
		if deps.Probes[name] == nil {
			panic("modules.NewStatuses: no probe for " + name)
		}
	}

	return &Statuses{
		mu:      sync.Mutex{},
		known:   map[string]Status{},
		running: flight.Group[string, Status]{},
		deps:    deps,
	}
}

// Get is a module's status; off when its switch is.
func (s *Statuses) Get(name string) Status {
	if !s.deps.Enabled(name) {
		return Status{State: StateOff, Detail: OffText, At: nil}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	status, found := s.known[name]
	if !found {
		return Status{State: StateUnchecked, Detail: UncheckedText, At: nil}
	}

	return status
}

// All is every module's status, as GET /api/settings sends it.
func (s *Statuses) All() All {
	return All{
		GitHub:    s.Get(settings.ModuleGitHub),
		Slack:     s.Get(settings.ModuleSlack),
		Atlassian: s.Get(settings.ModuleAtlassian),
	}
}

// Record keeps how a run that used the module went: the last one decides.
func (s *Statuses) Record(name string, worked bool, detail string) {
	if !IsModule(name) {
		return
	}

	line := CleanDetail(detail, maxDetail)
	if line == "" {
		line = "Failed"
		if worked {
			line = "Worked"
		}
	}

	state := StateFailing
	if worked {
		state = StateOK
	}

	at := s.deps.Now().UnixMilli()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.known[name] = Status{State: state, Detail: line, At: &at}
}

// Check runs the module's one probe, now, records the answer and returns the module's status.
func (s *Statuses) Check(ctx context.Context, name string) Status {
	if !IsModule(name) {
		return Status{State: StateOff, Detail: OffText, At: nil}
	}

	if !s.deps.Enabled(name) {
		return Status{State: StateOff, Detail: OffText, At: nil}
	}

	status, answered := s.running.Do(ctx, name, func(ctx context.Context) Status {
		return s.probe(ctx, name)
	})
	if !answered {
		return s.Get(name)
	}

	return status
}

func (s *Statuses) probe(ctx context.Context, name string) Status {
	result, err := s.deps.Probes[name](ctx)
	if err != nil {
		result = ProbeResult{OK: false, Detail: run.FirstLine(err.Error())}
	}

	s.Record(name, result.OK, result.Detail)

	// Read after recording: a switch turned off while the probe ran makes the module off.
	return s.Get(name)
}
