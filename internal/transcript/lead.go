package transcript

import (
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
)

// Consult is one call to the advisor.
type Consult struct {
	ID      string  `json:"id"`
	At      js.Num  `json:"at"`
	EndedAt *js.Num `json:"endedAt"`
	By      string  `json:"by"`
	ByLabel string  `json:"byLabel"`
	Before  string  `json:"before"`
	After   string  `json:"after"`
}

// ConsultTracker follows the advisor calls of one asker.
type ConsultTracker struct {
	List    []*Consult
	byID    map[string]*Consult
	thought string
	waiting []*Consult
	by      string
	byLabel string
}

// NewConsultTracker tracks the calls of the asker by, shown as byLabel.
func NewConsultTracker(by, byLabel string) *ConsultTracker {
	return &ConsultTracker{
		List: []*Consult{}, byID: map[string]*Consult{}, thought: "", waiting: nil,
		by: by, byLabel: byLabel,
	}
}

// Step records that the asker said or did something.
func (c *ConsultTracker) Step(desc string) {
	c.thought = js.Clip(desc, thoughtUnits)
	for _, waiting := range c.waiting {
		waiting.After = c.thought
	}

	c.waiting = nil
}

// Call records a call made at at.
func (c *ConsultTracker) Call(callID string, when float64) {
	consult := &Consult{
		ID: callID, At: js.Num(when), EndedAt: nil, By: c.by, ByLabel: c.byLabel,
		Before: c.thought, After: "",
	}
	c.List = append(c.List, consult)
	c.byID[callID] = consult
}

// Result records the answer to a call, come at at.
func (c *ConsultTracker) Result(id string, when float64) {
	consult, ok := c.byID[id]
	if !ok {
		return
	}

	ended := js.Num(when)
	consult.EndedAt = &ended
	c.waiting = append(c.waiting, consult)
}

// LeadState is what the lead's own transcript tells.
type LeadState struct {
	Conversation        Conversation
	Mode, Branch, Model string
	Calls, Errors       int
	AdvisorCalls        int
	CtxTokens           float64
	Activity            string
	LastAt, StartedAt   float64
	Tools               *js.Object
	Task                string
	Meter               *UsageMeter
	ToolCalls           []*ToolCall
	Consults            *ConsultTracker
	ResultIDs           map[string]bool
	OwesReply           bool
	Title               string
	FinalText           string
	Cwd                 string
	Teams               []string

	advisorModel   string
	byID           map[string]*ToolCall
	hasCustomTitle bool
	maxToolCalls   int
}

// NewLeadState is an empty lead keeping its last maxToolCalls calls: 0 is 600, below 0 all.
func NewLeadState(maxToolCalls int) *LeadState {
	if maxToolCalls == 0 {
		maxToolCalls = toolCallsKept
	}

	return &LeadState{
		Conversation: Conversation{},
		Mode:         "default", Branch: "", Model: "", Calls: 0, Errors: 0, AdvisorCalls: 0,
		CtxTokens: 0, Activity: "", LastAt: 0, StartedAt: 0, Tools: js.NewObject(), Task: "",
		Meter: NewUsageMeter(), ToolCalls: []*ToolCall{},
		Consults: NewConsultTracker("lead", "LEAD"), ResultIDs: map[string]bool{},
		OwesReply: false, Title: "", FinalText: "", Cwd: "", Teams: []string{},
		advisorModel: "", byID: map[string]*ToolCall{}, hasCustomTitle: false,
		maxToolCalls: maxToolCalls,
	}
}

// AdvisorModel is the model the session's advisor runs on, "" when none was seen.
func (l *LeadState) AdvisorModel() string {
	if l.advisorModel != "" {
		return l.advisorModel
	}

	return l.Meter.advisorModel
}

// TokensOut is the output tokens of the lead's model.
func (l *LeadState) TokensOut() float64 { return l.Meter.Output }

// InCall is whether a tool call of the lead has no result yet.
func (l *LeadState) InCall() bool {
	return slices.ContainsFunc(l.ToolCalls, func(call *ToolCall) bool {
		return !l.ResultIDs[call.ID]
	})
}

// Feed reads one transcript line.
func (l *LeadState) Feed(raw any) {
	line, ok := raw.(*js.Object)
	if !ok {
		return
	}

	when := timeOf(line)
	if js.Truthy(when) {
		l.LastAt = max(l.LastAt, when)
		if l.StartedAt == 0 {
			l.StartedAt = when
		}
	}

	l.readContext(line)

	if truthy(line, "isSidechain") {
		return
	}

	switch kind, _ := text(line, "type"); kind {
	case typeAssistant:
		l.assistant(line, when)
	case typeUser:
		l.user(line, when)
	}
}

func (l *LeadState) readContext(line *js.Object) {
	if truthy(line, "gitBranch") {
		l.Branch = coalesce(line, "gitBranch")
	}

	cwd, isText := text(line, "cwd")
	if isText {
		if cwd != "" {
			l.Cwd = cwd
		}
	}

	l.readTitle(line)
}

func (l *LeadState) readTitle(line *js.Object) {
	switch kind, _ := text(line, "type"); kind {
	case "permission-mode":
		if truthy(line, "permissionMode") {
			l.Mode = coalesce(line, "permissionMode")
		}
	case "custom-title":
		title, _ := text(line, "customTitle")
		if js.Trim(title) != "" {
			l.Title = js.Trim(title)
			l.hasCustomTitle = true
		}
	case "agent-name":
		name, _ := text(line, "agentName")
		if js.Trim(name) != "" {
			if !l.hasCustomTitle {
				l.Title = js.Trim(name)
			}
		}
	}
}

func (l *LeadState) assistant(line *js.Object, when float64) {
	message, _ := line.Get(keyMessage)

	model, ok := modelOf(message)
	if ok {
		l.Model = model
	}

	advisor, _ := text(line, keyAdvisorModel)
	if shownModel(advisor) {
		l.advisorModel = advisor
	}

	meterAdd(l.Meter, message)

	usage, _ := field(message, "usage")
	if js.Truthy(usage) {
		object, _ := usage.(*js.Object)
		l.CtxTokens = number(object, "input_tokens") +
			number(object, "cache_creation_input_tokens") +
			number(object, "cache_read_input_tokens")
	}

	list := blocks(line)
	for _, block := range list {
		l.block(block, when)
	}

	if hasKind(list, typeToolUse, typeServerUse) {
		l.OwesReply = true
	} else if hasKind(list, typeText) {
		l.OwesReply = false
	}
}

func (l *LeadState) block(block *js.Object, when float64) {
	switch kindOf(block) {
	case typeToolUse:
		l.toolUse(block, when)
	case typeServerUse:
		name, _ := text(block, "name")
		if name == nameAdvisor {
			l.AdvisorCalls++
			l.Consults.Call(idOf(block, "id"), when)
		}
	case typeAdvisor:
		l.Consults.Result(idOf(block, "tool_use_id"), when)
	case typeText:
		said, _ := text(block, typeText)
		if js.Trim(said) != "" {
			l.Conversation.add(typeAssistant, said, when)
			l.Activity = js.Clip(said, ActivityUnits)
			l.Consults.Step(said)
			l.FinalText = js.Cut(js.Trim(said), finalUnits)
		}
	}
}

func (l *LeadState) toolUse(block *js.Object, when float64) {
	l.Calls++
	name := toolName(block)
	count(l.Tools, name)

	input, _ := block.Get("input")
	summary := Summarize(name, input)
	l.Activity = js.Trim(name + "  " + summary)
	l.Consults.Step(l.Activity)

	call := newCall(block, name, summary, when)
	l.ToolCalls = append(l.ToolCalls, call)
	l.byID[call.ID] = call

	if l.maxToolCalls > 0 {
		if len(l.ToolCalls) > l.maxToolCalls {
			delete(l.byID, l.ToolCalls[0].ID)
			l.ToolCalls = l.ToolCalls[1:]
		}
	}
}

func (l *LeadState) user(line *js.Object, when float64) {
	prompt := promptText(line)
	if typed(line, prompt) {
		l.Conversation.add(typeUser, prompt, when)
	}

	if l.Task == "" {
		l.Task = js.Cut(prompt, taskUnits)
	}

	list := blocks(line)
	l.OwesReply = owesAfterUser(line, list, l.OwesReply)

	spawn, spawned := SpawnOf(line)
	if spawned {
		if len(l.Teams) < maxTeams {
			if !slices.Contains(l.Teams, spawn.Team) {
				l.Teams = append(l.Teams, spawn.Team)
			}
		}
	}

	for _, block := range list {
		if kindOf(block) != typeToolRes {
			continue
		}

		id := idOf(block, "tool_use_id")
		l.ResultIDs[id] = true

		call, found := l.byID[id]
		if found {
			settle(call, block, when)
		}

		if truthy(block, "is_error") {
			l.Errors++
		}
	}
}

func toolResults(list []*js.Object) (int, bool) {
	results := 0

	for _, block := range list {
		if kindOf(block) != typeToolRes {
			continue
		}

		results++

		value, _ := block.Get(keyContent)
		if interrupted(resultText(value)) {
			return results, true
		}
	}

	return results, false
}

func owesAfterUser(line *js.Object, list []*js.Object, owes bool) bool {
	message, _ := line.Get(keyMessage)
	content, _ := field(message, keyContent)

	said, isText := content.(string)
	if !isText {
		said = joinText(list, "")
	}

	said = strings.TrimLeftFunc(said, js.IsSpace)

	if interrupted(said) {
		return false
	}

	results, cut := toolResults(list)
	if cut {
		return false
	}

	if results > 0 {
		return true
	}

	if localCommand(said) {
		return false
	}

	if truthy(line, "isMeta") {
		return owes
	}

	if said != "" {
		return true
	}

	if rawBlocks(line) > 0 {
		return true
	}

	return owes
}
