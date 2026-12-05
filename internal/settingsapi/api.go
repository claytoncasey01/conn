// Package settingsapi is the Settings HTTP API over its dependencies, with no HTTP in it.
package settingsapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/flight"
	"github.com/claytoncasey01/conn/internal/gh"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/modules"
	"github.com/claytoncasey01/conn/internal/origin"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/rex"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	maxSeen = 200

	maxRexErrorUnits = 300

	prefix = "/api/settings"
)

// Kind is what a path under /api/settings asks for.
type Kind int

// The routes.
const (
	KindNone Kind = iota
	KindGet
	KindPut
	KindBrowse
	KindCheck
	KindRexSessions
)

// Route is one path under /api/settings.
type Route struct {
	Kind    Kind
	Section string
	Module  string
}

// Method is the one HTTP method the route answers.
func (r Route) Method() string {
	switch r.Kind {
	case KindGet, KindRexSessions:
		return http.MethodGet
	case KindPut:
		return http.MethodPut
	case KindNone, KindBrowse, KindCheck:
	}

	return http.MethodPost
}

// RouteOf is the route for a path as sent, and false for one not under /api/settings.
func RouteOf(path string) (Route, bool) {
	if path == prefix {
		return Route{Kind: KindGet, Section: "", Module: ""}, true
	}

	rest, found := strings.CutPrefix(path, prefix+"/")
	if !found {
		return Route{}, false
	}

	if rest == "browse" {
		return Route{Kind: KindBrowse, Section: "", Module: ""}, true
	}

	if rest == "rex-sessions" {
		return Route{Kind: KindRexSessions, Section: "", Module: ""}, true
	}

	if module, isCheck := strings.CutPrefix(rest, "check/"); isCheck {
		if modules.IsModule(module) {
			return Route{Kind: KindCheck, Section: "", Module: module}, true
		}

		return Route{}, true
	}

	if slices.Contains(settings.Sections(), rest) {
		return Route{Kind: KindPut, Section: rest, Module: ""}, true
	}

	return Route{}, true
}

// Holder is the settings the API reads and changes: settings.Store, or a fake in a test.
type Holder interface {
	Get() settings.Settings
	Setup() bool
	Dropped() []string
	BackedUp() string
	Update(name string, body any) settings.UpdateResult
}

// Deps are what the API reads.
type Deps struct {
	Settings     Holder
	Sessions     func() []string
	MyPrRepos    func() []string
	HistoryRepos func() []string
	OriginOf     func(folder string) string
	CloneFor     func(repo string) (origin.Clone, bool)
	Gh           gh.Exec
	Modules      *modules.Statuses
	RexSessions  func(ctx context.Context) ([]rex.Session, error)
}

// API answers the Settings routes.
type API struct {
	deps     Deps
	browsing flight.Group[struct{}, Reply]
	listing  flight.Group[struct{}, Reply]
}

// New is the API over deps.
func New(deps Deps) *API {
	return &API{
		deps:     deps,
		browsing: flight.Group[struct{}, Reply]{},
		listing:  flight.Group[struct{}, Reply]{},
	}
}

// Reply is a status code and the JSON body to send with it.
type Reply struct {
	Code int
	Body any
}

// ErrorBody is the body of every refusal.
type ErrorBody struct {
	Error string `json:"error"`
}

type okBody struct {
	OK bool `json:"ok"`
}

type statusBody struct {
	Status modules.Status `json:"status"`
}

func refuse(code int, message string) Reply {
	return Reply{Code: code, Body: ErrorBody{Error: message}}
}

// Handle answers a route.
func (a *API) Handle(ctx context.Context, route Route, body any) Reply {
	switch route.Kind {
	case KindGet:
		return Reply{Code: http.StatusOK, Body: a.document()}
	case KindPut:
		return a.put(route.Section, body)
	case KindCheck:
		return a.check(ctx, route.Module)
	case KindRexSessions:
		reply, answered := a.listing.Do(ctx, struct{}{}, a.rexSessions)
		if !answered {
			return refuse(http.StatusServiceUnavailable, "the request ended before Rex answered")
		}

		return reply
	case KindBrowse:
		reply, answered := a.browsing.Do(ctx, struct{}{}, a.browse)
		if !answered {
			return refuse(http.StatusServiceUnavailable, "the request ended before gh answered")
		}

		return reply
	case KindNone:
	}

	return refuse(http.StatusNotFound, "not found")
}

type rexSession struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type rexSessionsBody struct {
	Sessions []rexSession `json:"sessions"`
	Error    string       `json:"error,omitempty"`
}

func (a *API) rexSessions(ctx context.Context) Reply {
	if a.deps.RexSessions == nil {
		return refuse(http.StatusNotFound, "not found")
	}

	listed, err := a.deps.RexSessions(ctx)
	if err != nil {
		return Reply{Code: http.StatusOK, Body: rexSessionsBody{
			Sessions: []rexSession{},
			Error:    js.Clip(err.Error(), maxRexErrorUnits),
		}}
	}

	rows := make([]rexSession, 0, min(len(listed), rex.MaxSessions))

	for _, session := range listed {
		if len(rows) >= rex.MaxSessions {
			break
		}

		rows = append(rows, rexSession{ID: session.ID, Label: session.Label})
	}

	return Reply{Code: http.StatusOK, Body: rexSessionsBody{Sessions: rows, Error: ""}}
}

func (a *API) put(section string, body any) Reply {
	result := a.deps.Settings.Update(section, body)
	if result.OK {
		return Reply{Code: http.StatusOK, Body: okBody{OK: true}}
	}

	if result.SaveFailed {
		return refuse(http.StatusInternalServerError, result.Error)
	}

	return refuse(http.StatusBadRequest, result.Error)
}

func (a *API) check(ctx context.Context, module string) Reply {
	if a.deps.Modules == nil {
		return refuse(http.StatusNotFound, "not found")
	}

	if !a.deps.Settings.Get().Switch(module) {
		return refuse(http.StatusConflict,
			label(module)+" is off: save its switch on before checking it")
	}

	return Reply{Code: http.StatusOK, Body: statusBody{Status: a.deps.Modules.Check(ctx, module)}}
}

func label(module string) string {
	switch module {
	case settings.ModuleGitHub:
		return "GitHub"
	case settings.ModuleSlack:
		return "Slack"
	}

	return "Atlassian"
}

// Seen is a repository Conn has seen, and where it was seen first.
type Seen struct {
	Repo string `json:"repo"`
	From string `json:"from"`
}

type cloneRow struct {
	Repo string      `json:"repo"`
	Path *string     `json:"path"`
	How  *origin.How `json:"how"`
}

type document struct {
	Settings settings.Settings `json:"settings"`
	Setup    bool              `json:"setup"`
	Seen     []Seen            `json:"seen"`
	Clones   []cloneRow        `json:"clones"`
	Matched  *js.Object        `json:"matched"`
	Dropped  []string          `json:"dropped"`
	BackedUp *string           `json:"backedUp"`
	Modules  *modules.All      `json:"modules,omitempty"`
}

func (a *API) document() document {
	current := a.deps.Settings.Get()
	seen := a.seen()
	allow := current.Repos.Allow

	matched := js.NewObject()
	for _, pattern := range allow {
		matched.Set(pattern, float64(countAllowed(seen, pattern)))
	}

	body := document{
		Settings: current,
		Setup:    a.deps.Settings.Setup(),
		Seen:     seen,
		Clones:   a.clones(seen, allow),
		Matched:  matched,
		Dropped:  orEmpty(a.deps.Settings.Dropped()),
		BackedUp: nil,
		Modules:  nil,
	}

	if backedUp := a.deps.Settings.BackedUp(); backedUp != "" {
		body.BackedUp = &backedUp
	}

	if a.deps.Modules != nil {
		all := a.deps.Modules.All()
		body.Modules = &all
	}

	return body
}

func countAllowed(seen []Seen, pattern string) int {
	count := 0

	for _, repo := range seen {
		if repos.Allowed(repo.Repo, []string{pattern}) {
			count++
		}
	}

	return count
}

func (a *API) clones(seen []Seen, allow []string) []cloneRow {
	rows := []cloneRow{}

	for _, repo := range seen {
		if !repos.Allowed(repo.Repo, allow) {
			continue
		}

		row := cloneRow{Repo: repo.Repo, Path: nil, How: nil}

		if a.deps.CloneFor != nil {
			if clone, found := a.deps.CloneFor(repo.Repo); found {
				row.Path = &clone.Path
				row.How = &clone.How
			}
		}

		rows = append(rows, row)
	}

	return rows
}

func (a *API) seen() []Seen {
	found := []Seen{}
	listed := map[string]bool{}

	add := func(repo, from string) {
		if len(found) >= maxSeen {
			return
		}

		if !repos.IsName(repo) {
			return
		}

		key := strings.ToLower(repo)
		if listed[key] {
			return
		}

		listed[key] = true
		found = append(found, Seen{Repo: key, From: from})
	}

	for _, folder := range call(a.deps.Sessions) {
		if a.deps.OriginOf != nil {
			add(a.deps.OriginOf(folder), "session")
		}
	}

	for _, repo := range call(a.deps.MyPrRepos) {
		add(repo, "myprs")
	}

	for _, repo := range call(a.deps.HistoryRepos) {
		add(repo, "history")
	}

	return found
}

func call(source func() []string) []string {
	if source == nil {
		return nil
	}

	return source()
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}

	return list
}
