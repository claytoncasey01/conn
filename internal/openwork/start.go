package openwork

import (
	"errors"
	"strings"
	"time"

	"github.com/claytoncasey01/conn/internal/advisor"
	"github.com/claytoncasey01/conn/internal/jira"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/settings"
)

const (
	reposNotNames      = "repos must be a list of repository names"
	modelHaiku         = "haiku"
	modelSonnet        = "sonnet"
	categoryNew        = "new"
	categoryInProgress = "indeterminate"
	shTimeout          = 120 * time.Second
)

type textError string

func (e textError) Error() string { return string(e) }

func (w *Work) sh(name string, args []string, dir string, timeout time.Duration) (string, error) {
	if timeout == 0 {
		timeout = shTimeout
	}

	return w.deps.Sh(w.ctx, name, args, dir, timeout)
}

func isActive(state string) bool {
	switch state {
	case stateStarting, stateResearching, stateAsking, stateBuilding:
		return true
	}

	return false
}

// Start starts a run for a ticket of the list.
func (w *Work) Start(key string, body *js.Object) Reply {
	all := w.targetsNow(namesIn(body))

	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.on() {
		return notFound(jira.Off)
	}

	if !jira.IsKey(w.settings(), key) {
		return badRequest(key + " is not a ticket key in a Jira project listed in Settings")
	}

	model := modelOf(field(body, "model"))
	if model == "" {
		return badRequest("model must be haiku or sonnet")
	}

	choice, refusal, refused := w.choiceOf(body)
	if refused {
		return refusal
	}

	had, found := w.runs.Get(key)
	if found {
		if isActive(had.State) {
			return conflict(key + " already has a run (" + had.State + ")")
		}

		if had.State == statePROpen {
			return conflict(key + " already has a run (" + had.State + ")")
		}
	}

	if w.running[key] {
		return conflict("the last stage of " + key + " is still ending: try again in a moment")
	}

	choice.all = all

	return w.startTicket(key, model, had, js.Truthy(field(body, "force")), choice)
}

type choice struct {
	repos   []string
	layout  string
	advisor string
	all     []Target
}

func namesIn(body *js.Object) []string {
	list, _ := field(body, "repos").([]any)
	names := make([]string, 0, len(list))

	for _, item := range list {
		if name, isText := item.(string); isText {
			names = append(names, name)
		}
	}

	return names
}

func (w *Work) choiceOf(body *js.Object) (choice, Reply, bool) {
	problems := []string{}

	chosen, isNames := namesOf(field(body, "repos"))
	if !isNames {
		problems = append(problems, reposNotNames)
	}

	layout, isLayout := w.layoutOf(body)
	if !isLayout {
		problems = append(problems, "layout must be shared or split")
	}

	chosenAdvisor, isChoice := advisor.Requested(field(body, "advisor"))
	if !isChoice {
		problems = append(problems, advisor.MustBe())
	}

	if len(problems) > 0 {
		return choice{}, badRequest(strings.Join(problems, "; ")), true
	}

	return choice{repos: chosen, layout: layout, advisor: chosenAdvisor, all: nil}, Reply{}, false
}

func namesOf(value any) ([]string, bool) {
	chosen := []string{}
	if value == nil {
		return chosen, true
	}

	list, isList := value.([]any)
	if !isList {
		return nil, false
	}

	for _, item := range list {
		name, isText := item.(string)
		if !isText {
			return nil, false
		}

		chosen = append(chosen, name)
	}

	return chosen, true
}

func (w *Work) layoutOf(body *js.Object) (string, bool) {
	value, present := body.Get("layout")
	if !present {
		if w.settings().Atlassian.Jira.SessionLayout == layoutSplit {
			return layoutSplit, true
		}

		return layoutShared, true
	}

	switch value {
	case layoutShared, layoutSplit:
		layout, _ := value.(string)

		return layout, true
	}

	return "", false
}

func modelOf(value any) string {
	switch value {
	case modelSonnet:
		return modelSonnet
	case modelHaiku:
		return modelHaiku
	}

	return ""
}

func (w *Work) ticket(key string) *js.Object {
	for _, ticket := range w.list.Tickets {
		object, isObject := ticket.(*js.Object)
		if !isObject {
			continue
		}

		if field(object, "key") == key {
			return object
		}
	}

	return nil
}

func confirm(message, what string) Reply {
	reply := conflict(message)
	reply.Body.Set("needsConfirm", what)

	return reply
}

func (w *Work) startTicket(key, model string, had *Record, force bool, chose choice) Reply {
	ticket := w.ticket(key)
	if ticket == nil {
		return notFound(key + " is not in the current sprint list")
	}

	if !force {
		if refusal, refused := unconfirmed(key, ticket); refused {
			return refusal
		}
	}

	targets, problems := w.chooseTargets(chose.repos, chose.all)
	if len(problems) > 0 {
		return conflict(strings.Join(problems, " "))
	}

	if moved := w.baseMoved(key, had, targets); len(moved) > 0 {
		return conflict(strings.Join(moved, " "))
	}

	record := w.newRecord(key, model, ticket, targets, chose)
	w.runs.Set(key, record)
	w.log(record, logStatus, startedLine(record)+w.leftAsItWas(had, targets))
	w.pipeline(record)

	return ok()
}

func startedLine(record *Record) string {
	research := ", research on " + strings.ToUpper(record.Model)
	if len(record.Repos) == 1 {
		return "Run started for " + record.Key + ": branch from " + record.lead().Base + research
	}

	where := make([]string, 0, len(record.Repos))
	for _, leg := range record.Repos {
		where = append(where, leg.Repo+" from "+leg.Base)
	}

	return "Run started for " + record.Key + " in " + strings.Join(where, ", ") + research
}

func (w *Work) leftAsItWas(had *Record, targets []Target) string {
	if had == nil {
		return ""
	}

	var said strings.Builder

	for _, leg := range had.Repos {
		if !leg.WorktreeReady {
			continue
		}

		if _, shared := w.sharedTarget(had, leg, targets); shared {
			continue
		}

		said.WriteString(". " + leg.Worktree + " of the last run is left as it was")
	}

	if said.Len() == 0 {
		return ""
	}

	return said.String() + "."
}

func (w *Work) sharedTarget(had *Record, leg *Leg, targets []Target) (Target, bool) {
	repo := w.repoOf(leg)
	if repo == "" {
		if len(had.Repos) == 1 {
			return targets[0], true
		}
	}

	for _, target := range targets {
		if js.Lower(target.Repo) == js.Lower(repo) {
			return target, true
		}

		if siblingOf(target.Clone, js.Lower(had.Key)) == leg.Worktree {
			return target, true
		}
	}

	return Target{}, false
}

func (w *Work) baseMoved(key string, had *Record, targets []Target) []string {
	if w.deps.Dry {
		return nil
	}

	if had == nil {
		return nil
	}

	several := max(len(had.Repos), len(targets)) > 1
	moved := []string{}

	for _, leg := range had.Repos {
		if !leg.WorktreeReady {
			continue
		}

		target, shared := w.sharedTarget(had, leg, targets)
		if !shared {
			continue
		}

		if leg.Base == target.Base {
			continue
		}

		where := ""
		if several {
			where = " in " + target.Repo
		}

		moved = append(moved, key+" already has "+leg.Branch+" cut from "+leg.Base+where+
			", and runs start from "+target.Base+" now. Remove "+leg.Worktree+" and the "+
			"branch first.")
	}

	return moved
}

func unconfirmed(key string, ticket *js.Object) (Reply, bool) {
	if js.Truthy(field(ticket, "assignee")) {
		if !js.Truthy(field(ticket, "mine")) {
			return confirm(key+" is assigned to "+js.String(field(ticket, "assignee")),
				"assignee"), true
		}
	}

	if field(ticket, "statusCategory") != categoryNew {
		return confirm(key+" is "+jsText(ticket, "status")+", not in a To Do status",
			"status"), true
	}

	return Reply{}, false
}

func jsText(ticket *js.Object, key string) string {
	value, present := ticket.Get(key)
	if !present {
		return "undefined"
	}

	return js.String(value)
}

func text(ticket *js.Object, key string) string {
	value, _ := field(ticket, key).(string)

	return value
}

func (w *Work) newRecord(key, model string, ticket *js.Object, targets []Target,
	chose choice,
) *Record {
	layout := chose.layout
	now := w.now()
	title := text(ticket, "title")

	slug := Slug(title)
	if slug == "" {
		slug = "work"
	}

	category := text(ticket, "statusCategory")
	lower := strings.ToLower(key)

	legs := make([]*Leg, 0, len(targets))
	for _, target := range targets {
		legs = append(legs, &Leg{
			Repo: target.Repo, Clone: target.Clone, Base: target.Base, PRBase: target.Base,
			Branch: lower + "-" + slug, Worktree: siblingOf(target.Clone, lower),
			WorktreeReady: false, Session: nil, ClaudeSessionID: nil, ManualCommand: nil,
			Ahead: 0, Dirty: 0, PR: nil, Cleaned: nil,
		})
	}

	if len(legs) == 1 {
		layout = layoutShared
	}

	return &Record{
		Key: key, Title: title, Model: model, State: stateStarting, Stage: stageResearch,
		StartedAt: now, UpdatedAt: now, JiraStatus: text(ticket, "status"),
		Agents: newAgents(), Answered: []Answered{}, Questions: []*Question{}, Log: []LogLine{},
		Error: nil, Brief: "", Desc: text(ticket, "desc"), TicketStatus: text(ticket, "status"),
		TicketCategory: &category, Repos: legs, Layout: layout, Advisor: chose.advisor,
	}
}

func siblingOf(clone, lowerKey string) string {
	return joinPath(dirOf(clone), baseOf(clone)+"-"+lowerKey)
}

func (w *Work) pipeline(record *Record) {
	w.running[record.Key] = true

	w.launch(func(step *task) {
		defer delete(w.running, record.Key)

		err := w.runPipeline(step, record)
		if err == nil {
			return
		}

		if live(record) {
			w.fail(record, err.Error())
		}
	})
}

func (w *Work) pipelineRefusal(record *Record) error {
	if !w.on() {
		return textError(jira.Off)
	}

	if !jira.IsKey(w.settings(), record.Key) {
		return textError(record.Key + " is not in a Jira project listed in Settings")
	}

	if w.deps.Dry {
		return nil
	}

	if problem := w.runProblem(record); problem != "" {
		return textError(problem)
	}

	return nil
}

func (w *Work) runPipeline(step *task, record *Record) error {
	err := w.pipelineRefusal(record)
	if err != nil {
		return err
	}

	if w.deps.Dry {
		w.dryPipeline(step, record)

		return nil
	}

	made, err := w.makeWorktrees(step, record)
	if !made {
		return err
	}

	if record.TicketCategory != nil {
		if *record.TicketCategory == categoryNew {
			w.moveJira(step, record, jira.MoveStarted())
		}
	}

	if !live(record) {
		return nil
	}

	return w.research(step, record)
}

func (w *Work) makeWorktrees(step *task, record *Record) (bool, error) {
	for _, leg := range record.Repos {
		if leg.WorktreeReady {
			continue
		}

		err := w.makeWorktree(step, record, leg)
		if err != nil {
			if len(record.Repos) == 1 {
				return false, err
			}

			return false, textError(leg.Repo + ": " + err.Error())
		}

		if !live(record) {
			return false, nil
		}
	}

	return true, nil
}

func (w *Work) makeWorktree(step *task, record *Record, leg *Leg) error {
	from, valid := settings.ParseBranch(leg.Base)
	if !valid {
		return textError(leg.Base + " is not a branch name")
	}

	clone, problem := w.cloneOf(leg)
	if problem != "" {
		return textError(problem)
	}

	w.log(record, logBranch, "Fetching origin/"+from)

	var err error

	step.outside(func() { _, err = w.sh("git", []string{"fetch", "origin", from}, clone, 0) })

	if err != nil {
		return err
	}

	if exists(leg.Worktree) {
		err = w.reuseWorktree(step, record, leg)
	} else {
		err = w.addWorktree(step, record, leg, clone, from)
	}

	if err != nil {
		return err
	}

	leg.WorktreeReady = true

	w.touch(record)

	return nil
}

func (w *Work) reuseWorktree(step *task, record *Record, leg *Leg) error {
	head := ""

	step.outside(func() {
		out, err := w.sh("git", []string{argRevParse, "--abbrev-ref", "HEAD"}, leg.Worktree, 0)
		if err == nil {
			head = js.Trim(out)
		}
	})

	if head != leg.Branch {
		on := head
		if on == "" {
			on = "another checkout"
		}

		return textError(leg.Worktree + " already exists on " + on + ", not " + leg.Branch)
	}

	w.log(record, logBranch, "Reusing "+leg.Worktree)

	return nil
}

func (w *Work) addWorktree(step *task, record *Record, leg *Leg, clone, from string) error {
	branchExists := false

	step.outside(func() {
		_, err := w.sh("git", []string{
			argRevParse, "--verify", "--quiet",
			"refs/heads/" + leg.Branch,
		}, clone, 0)
		branchExists = err == nil
	})

	args := []string{argWorktree, "add", "-b", leg.Branch, leg.Worktree, "origin/" + from}
	if branchExists {
		args = []string{argWorktree, "add", leg.Worktree, leg.Branch}
	}

	var err error

	step.outside(func() { _, err = w.sh("git", args, clone, 0) })

	if err != nil {
		return err
	}

	w.log(record, logBranch, "Branch "+leg.Branch+" created from origin/"+from+" in "+
		leg.Worktree)

	return nil
}

func moveWhat(move jira.Move) string {
	if move.Named() {
		return move.Status()
	}

	if move.Started() {
		return "an In Progress status"
	}

	return "its review status"
}

func (w *Work) moveJira(step *task, record *Record, move jira.Move) {
	what := moveWhat(move)

	if !w.on() {
		w.log(record, logStatus, "Atlassian is off in Settings: "+record.Key+" stays "+
			record.JiraStatus)

		return
	}

	w.log(record, logStatus, "Moving "+record.Key+" to "+what)

	ctx, done := w.track(record.Key)

	var (
		moved jira.Moved
		err   error
	)

	step.outside(func() { moved, err = w.deps.Transition(ctx, record.Key, move) })
	done()

	if err != nil {
		w.moveFailed(record, what, err)

		return
	}

	w.moved(record, move, moved)
}

func reviewMove(move jira.Move) bool {
	if move.Named() {
		return false
	}

	return !move.Started()
}

func (w *Work) moved(record *Record, move jira.Move, moved jira.Moved) {
	record.JiraStatus = moved.To
	record.TicketStatus = moved.To

	category := ""
	if move.Started() {
		category = categoryInProgress
	}

	record.TicketCategory = &category
	w.record(moduleAtlassian, true, "Open work moved a Jira ticket")

	if reviewMove(move) {
		record.ReviewMoved = true
	}

	if moved.Moved {
		w.log(record, logStatus, "Jira "+record.Key+" is now "+record.JiraStatus)

		return
	}

	why := "it is already there"
	if reviewMove(move) {
		why = "the workflow has no single review status"
	}

	w.log(record, logStatus, "Jira "+record.Key+" was not moved: "+why+", so it stays "+
		record.JiraStatus)
}

func (w *Work) moveFailed(record *Record, what string, err error) {
	if !live(record) {
		return
	}

	refused, isRefused := errors.AsType[*jira.MoveRefusedError](err)
	_, signedOut := errors.AsType[*jira.SignedOutError](err)

	switch {
	case signedOut:
		w.record(moduleAtlassian, false, "Atlassian is signed out: sign in to the claude.ai "+
			"Atlassian connector")
	case !isRefused:
		w.record(moduleAtlassian, false, "Open work could not move a Jira ticket")
	case refused.Called:
		w.record(moduleAtlassian, true, "Open work asked Jira to move a ticket")
	}

	w.log(record, logError, "Could not move "+record.Key+" to "+what+": "+err.Error())
}

// Cancel stops a run that is working.
func (w *Work) Cancel(key string) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	if !isActive(record.State) {
		return conflict(key + " is " + record.State)
	}

	if w.runBusy(record) {
		return conflict("a pull request is being opened, wait for it to finish")
	}

	record.State = stateCancelled

	w.kill(key)

	for _, agent := range record.Agents {
		stopAgent(agent)
	}

	said := "Run cancelled. The branch and worktree stay."
	if record.Stage == stageBuild {
		said = "Run cancelled. The branch and worktree stay, and the session keeps running " +
			"until you close it."
	}

	w.log(record, logStatus, said)

	return ok()
}

// Retry starts a failed or interrupted run's pipeline again.
func (w *Work) Retry(key string) Reply {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, found := w.runs.Get(key)
	if !found {
		return notFound("no run for " + key)
	}

	switch record.State {
	case stateFailed, stateInterrupted:
	default:
		return conflict(key + " is " + record.State)
	}

	if w.running[key] {
		return conflict("the last stage of " + key + " is still ending: try again in a moment")
	}

	record.Error = nil
	record.State = stateStarting
	record.Agents = newAgents()
	w.log(record, logStatus, "Retrying")
	w.pipeline(record)

	return ok()
}
