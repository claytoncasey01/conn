// Package newsession answers /api/sessions/new: where a session may start, and the start.
package newsession

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/launch"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/repos"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	// Path is the route: GET lists the choices, POST starts a session.
	Path                 = "/api/sessions/new"
	defaultStartCooldown = 10 * time.Second
	gitName              = ".git"
	hooksName            = "hooks"
	claudeName           = ".claude"
)

var errNotAClone = errors.New("not a clone of its own")

// Deps are what the API reads and starts.
type Deps struct {
	Settings     func() settings.Settings
	Repos        func(current settings.Settings) []string
	CloneFor     func(repo string, current settings.Settings) (string, bool)
	CloneChecker func() func(folder string) error
	OriginOf     func(folder string) string
	Resolve      func(path string) string
	Open         launch.Opener
	Claude       string
	Dry          bool
	Room         func() pty.Room
	NewID        func() (string, error)
	Now          func() time.Time
	Cooldown     time.Duration
}

// Reply is a handler's answer.
type Reply struct {
	Code int
	Body any
}

// Choices are what the page's form offers.
type Choices struct {
	Repos []string `json:"repos"`
	Where string   `json:"where"`
	Dry   bool     `json:"dry"`
}

// Started is a start's answer, as History's resume answers.
type Started struct {
	OK            bool    `json:"ok"`
	ID            *string `json:"id,omitempty"`
	Dry           *bool   `json:"dry,omitempty"`
	Command       *string `json:"command,omitempty"`
	Error         *string `json:"error,omitempty"`
	ManualCommand *string `json:"manualCommand,omitempty"`
	Note          *string `json:"note,omitempty"`
}

type errorBody struct {
	Error string `json:"error"`
}

func refuse(code int, message string) *Reply {
	return &Reply{Code: code, Body: errorBody{Error: message}}
}

// API answers /api/sessions/new.
type API struct {
	deps     Deps
	mutex    sync.Mutex
	opening  map[string]bool
	openedAt map[string]time.Time
}

// New is the API over deps.
func New(deps Deps) *API {
	if deps.Cooldown == 0 {
		deps.Cooldown = defaultStartCooldown
	}

	return &API{
		deps: deps, mutex: sync.Mutex{}, opening: map[string]bool{},
		openedAt: map[string]time.Time{},
	}
}

// Choices are the repositories a start may name now.
func (a *API) Choices() Reply {
	current := a.deps.Settings()
	check := a.deps.CloneChecker()
	offered := []string{}

	for _, repo := range a.deps.Repos(current) {
		_, refused := a.folderOf(repo, current, check)
		if refused == nil {
			offered = append(offered, repo)
		}
	}

	return Reply{Code: http.StatusOK, Body: Choices{
		Repos: offered, Where: current.Sessions.Where, Dry: a.deps.Dry,
	}}
}

// Start starts a session from body; an unexpected failure is the error, for a 500.
func (a *API) Start(ctx context.Context, body *js.Object) (Reply, error) {
	request, problems := parseRequest(body)
	if len(problems) > 0 {
		return *refuse(http.StatusBadRequest, strings.Join(problems, " ")), nil
	}

	current := a.deps.Settings()
	request.Advisor = advisor.Or(request.Advisor, current.Sessions.Advisor)

	check := a.deps.CloneChecker()

	folder, refused := a.folderOf(request.Repo, current, check)
	if refused != nil {
		return *refused, nil
	}

	sessionID, err := a.deps.NewID()
	if err != nil {
		return Reply{}, fmt.Errorf("choosing the conversation id: %w", err)
	}

	spec := specOf(a.deps.Claude, sessionID, folder, request)

	if a.deps.Dry {
		dry := true
		command := launch.PasteLine(spec)

		return Reply{Code: http.StatusOK, Body: Started{
			OK: true, ID: nil, Dry: &dry, Command: &command, Error: nil, ManualCommand: nil,
			Note: nil,
		}}, nil
	}

	key := js.Lower(request.Repo)
	if refused := a.claim(key, request.Repo, current.Sessions.Where); refused != nil {
		return *refused, nil
	}

	// Checked again right before the start, so a change since the first check starts nothing.
	if refused := a.cloneProblem(request.Repo, folder, check); refused != nil {
		a.release(key, false)

		return *refused, nil
	}

	opened := a.deps.Open(ctx, spec)
	a.release(key, opened.OK)

	return Reply{Code: http.StatusOK, Body: startedOf(opened)}, nil
}

func startedOf(opened launch.Opened) Started {
	if !opened.OK {
		var manual *string
		if opened.ManualCommand != "" {
			manual = &opened.ManualCommand
		}

		return Started{
			OK: false, ID: nil, Dry: nil, Command: nil, Error: &opened.Error,
			ManualCommand: manual, Note: nil,
		}
	}

	var hostedID *string

	if opened.HostedID != "" {
		id := string(opened.HostedID)
		hostedID = &id
	}

	var note *string
	if opened.Note != "" {
		note = &opened.Note
	}

	return Started{
		OK: true, ID: hostedID, Dry: nil, Command: nil, Error: nil, ManualCommand: nil,
		Note: note,
	}
}

func (a *API) folderOf(repo string, current settings.Settings,
	check func(folder string) error,
) (string, *Reply) {
	if !repos.Allowed(repo, current.Repos.Allow) {
		return "", refuse(http.StatusBadRequest,
			repo+" is not an allowed repository: add it in Settings.")
	}

	clone, found := a.deps.CloneFor(repo, current)
	if !found {
		return "", refuse(http.StatusConflict,
			"No local clone of "+repo+": set a folder in Settings.")
	}

	folder := a.deps.Resolve(clone)
	if !filepath.IsAbs(folder) {
		return "", refuse(http.StatusConflict, "The clone of "+repo+" cannot be used: "+clone+
			" could not be made an absolute path.")
	}

	if refused := a.cloneProblem(repo, folder, check); refused != nil {
		return "", refused
	}

	return folder, nil
}

// The origin is read last, once no one else can change the folder.
func (a *API) cloneProblem(repo, folder string, check func(folder string) error) *Reply {
	err := check(folder)
	if err != nil {
		return refuse(http.StatusConflict,
			"The clone of "+repo+" cannot be used: "+err.Error()+".")
	}

	origin := a.deps.OriginOf(folder)
	if js.Lower(origin) != js.Lower(repo) {
		return refuse(http.StatusConflict, "The clone of "+repo+" cannot be used: "+folder+
			" is a clone of "+originOrNone(origin)+", not of "+repo+": set its folder in Settings.")
	}

	return nil
}

func originOrNone(origin string) string {
	if origin == "" {
		return "no GitHub repository"
	}

	return origin
}

// CheckClone returns every reason a session may not start in folder, a clone's real path, or nil.
func CheckClone(folder string, checkFolder func(folder string) error) error {
	problems := []error{checkFolder(folder)}

	gitFolder := filepath.Join(folder, gitName)

	info, err := os.Lstat(gitFolder)

	switch {
	case err != nil:
		problems = append(problems, fmt.Errorf("%w: %s cannot be read: %w", errNotAClone,
			gitFolder, err))
	case info.Mode().IsRegular():
		problems = append(problems, fmt.Errorf("%w: %s is a file that points at a git folder "+
			"elsewhere (a worktree or a --separate-git-dir clone): set the main clone's folder in "+
			"Settings", errNotAClone, gitFolder))
	default:
		problems = append(problems, checkFolder(gitFolder))
		problems = append(problems, checkIfThere(filepath.Join(gitFolder, hooksName), checkFolder))
	}

	problems = append(problems, checkIfThere(filepath.Join(folder, claudeName), checkFolder))

	return joinOnce(problems)
}

func checkIfThere(path string, checkFolder func(folder string) error) error {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}

	return checkFolder(path)
}

func joinOnce(problems []error) error {
	said := map[string]bool{}
	kept := []error{}

	for _, problem := range problems {
		for _, each := range flatten(problem) {
			if said[each.Error()] {
				continue
			}

			said[each.Error()] = true
			kept = append(kept, each)
		}
	}

	return errors.Join(kept...)
}

func flatten(err error) []error {
	if err == nil {
		return nil
	}

	joined, isJoined := err.(interface{ Unwrap() []error })
	if !isJoined {
		return []error{err}
	}

	return joined.Unwrap()
}

// The check and the mark are one step, so two presses at once open one session.
func (a *API) claim(key, repo, where string) *Reply {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	now := a.deps.Now()
	maps.DeleteFunc(a.openedAt, func(_ string, at time.Time) bool {
		return now.Sub(at) >= a.deps.Cooldown
	})

	if a.opening[key] {
		return refuse(http.StatusConflict, justStarted(repo))
	}

	if _, recent := a.openedAt[key]; recent {
		return refuse(http.StatusConflict, justStarted(repo))
	}

	if where == settings.WhereInside {
		room := a.deps.Room()
		if room.Running >= room.MaxSessions {
			return refuse(http.StatusConflict, fmt.Sprintf("Conn already runs %d sessions, "+
				"the most it runs at once: stop one, then start a new one.", room.MaxSessions))
		}
	}

	a.opening[key] = true

	return nil
}

func (a *API) release(key string, opened bool) {
	a.mutex.Lock()
	defer a.mutex.Unlock()

	delete(a.opening, key)

	if opened {
		a.openedAt[key] = a.deps.Now()
	}
}

func justStarted(repo string) string {
	return "A session was just started in " + repo + ": give it a few seconds to appear."
}
