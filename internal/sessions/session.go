package sessions

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/transcript"
)

const (
	cmuxApp = "/cmux.app/Contents/MacOS/cmux"
	rexApp  = "/Rex Server.app/Contents/MacOS/rex"

	jsonlExt     = ".jsonl"
	metaExt      = ".meta.json"
	subagents    = "subagents"
	nestedDepth  = 2
	teammateType = "teammate"
	background   = "background"
)

var cmuxID = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)

func isRexBlock(value string) bool { return termapp.IsRexID(value, termapp.RexBlockPrefix) }

type terminalRule struct {
	app       termapp.App
	ancestor  string
	groupName string
	paneName  string
	isID      func(value string) bool
}

func terminalRules() []terminalRule {
	return []terminalRule{
		{
			app: termapp.Cmux, ancestor: cmuxApp, groupName: workspaceName,
			paneName: surfaceName, isID: cmuxID.MatchString,
		},
		{
			app: termapp.Rex, ancestor: rexApp, groupName: rexBlockName, paneName: rexBlockName,
			isID: isRexBlock,
		},
	}
}

type agentEntry struct {
	path  string
	tail  *transcript.Tail
	state *transcript.AgentState
}

// Session is one live session: its registry entry and its transcripts, read as they grow.
type Session struct {
	// reg is what the rest of Conn reads: file, the registry's record, with Rex's report over it.
	reg       Reg
	file      Reg
	rex       *rexReport
	lead      *transcript.LeadState
	leadTail  *transcript.Tail
	leadPath  string
	agents    []*agentEntry
	known     map[string]bool
	firstAt   float64
	terminal  *termapp.Terminal
	looked    bool
	finder    *Finder
	scannedAt float64
	teammates []string
	tagRead   *tagRead
	claim     *teamClaim
	// It is set from the host's own record of the process, never from what the process prints.
	hosted pty.ID
}

type tagRead struct {
	size  int64
	tag   *TeamTag
	final bool
}

type teamClaim struct {
	at    float64
	value *snapshot.Team
}

func newSession(reg Reg) *Session {
	return &Session{
		reg: reg, file: reg, rex: nil, lead: transcript.NewLeadState(0), leadTail: nil,
		leadPath: "", agents: nil,
		known: map[string]bool{}, firstAt: 0, terminal: nil, looked: false, finder: nil,
		scannedAt: negativeInfinity(), teammates: nil, tagRead: nil, claim: nil, hosted: "",
	}
}

func (s *Session) parts() snapshot.Parts {
	agents := make([]*transcript.AgentState, 0, len(s.agents))
	for _, entry := range s.agents {
		agents = append(agents, entry.state)
	}

	return snapshot.Parts{Lead: s.lead, Agents: agents}
}

func (s *Session) poll(projects string, now float64, leads *Leads) bool {
	changed := false

	if s.leadTail == nil {
		s.leadPath = transcriptOf(projects, s.reg.Cwd, s.reg.SessionID)
		if s.leadPath != "" {
			s.leadTail = transcript.NewTail(s.leadPath)
		}
	}

	if s.leadTail != nil {
		for _, line := range s.leadTail.ReadAll() {
			s.lead.Feed(line)
			s.noteFirst(line)

			changed = true
		}
	}

	if s.leadPath != "" {
		s.addSubagents(s.leadPath, "")
		s.findTeammates(now, leads)

		for _, path := range s.teammates {
			s.addSubagents(path, strings.TrimSuffix(filepath.Base(path), jsonlExt))
		}
	}

	for _, entry := range s.agents {
		for _, line := range entry.tail.ReadAll() {
			entry.state.Feed(line)

			changed = true
		}
	}

	return changed
}

// Timestamps are parsed as Date.parse reads them.
func (s *Session) noteFirst(line any) {
	if js.Truthy(s.firstAt) {
		return
	}

	object, isObject := line.(*js.Object)
	if !isObject {
		return
	}

	stamp, _ := object.Get("timestamp")
	if js.Truthy(stamp) {
		s.firstAt = js.DateParse(js.String(stamp))
	}
}

func (s *Session) addSubagents(parentPath, parentID string) {
	for _, found := range subagentFiles(parentPath, parentID, s.known) {
		s.known[found.path] = true
		s.agents = append(s.agents, &agentEntry{
			path: found.path, tail: transcript.NewTail(found.path),
			state: transcript.NewAgentState(found.id, found.meta),
		})
	}
}

type subagentFile struct {
	path string
	id   string
	meta transcript.AgentMeta
}

// SubagentFile is one subagent transcript with what its meta file says.
type SubagentFile = subagentFile

// SubagentFiles are the subagent transcripts beside a transcript, in name order.
func SubagentFiles(parentPath, parentID string) []SubagentFile {
	return subagentFiles(parentPath, parentID, map[string]bool{})
}

func (f subagentFile) Path() string               { return f.path }
func (f subagentFile) ID() string                 { return f.id }
func (f subagentFile) Meta() transcript.AgentMeta { return f.meta }

func subagentFiles(parentPath, parentID string, known map[string]bool) []subagentFile {
	dir := filepath.Join(strings.TrimSuffix(parentPath, jsonlExt), subagents)
	names := listDir(dir)
	slices.SortStableFunc(names, js.CompareUTF16)

	found := []subagentFile{}

	for _, name := range names {
		if !strings.HasSuffix(name, jsonlExt) {
			continue
		}

		path := filepath.Join(dir, name)
		if known[path] {
			continue
		}

		meta := readMeta(strings.TrimSuffix(path, jsonlExt) + metaExt)

		if parentID != "" {
			if meta.SpawnDepth < nestedDepth {
				id := parentID
				meta.ParentID = &id
				meta.SpawnDepth = nestedDepth
			}
		}

		found = append(found, subagentFile{
			path: path, id: strings.TrimPrefix(strings.TrimSuffix(name, jsonlExt), "agent-"),
			meta: meta,
		})
	}

	return found
}

func readMeta(path string) transcript.AgentMeta {
	meta := transcript.AgentMeta{
		AgentType: nil, Description: nil, ToolUseID: nil, SpawnDepth: 0, RequestShape: nil,
		ParentID: nil,
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return meta
	}

	parsed, err := js.Parse([]byte(js.DecodeUTF8(data, false)))
	if err != nil {
		return meta
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return meta
	}

	meta.AgentType = optionalText(object, "agentType")
	meta.Description = optionalText(object, "description")
	meta.ToolUseID = optionalText(object, "toolUseId")
	meta.RequestShape = optionalText(object, "requestShape")
	meta.ParentID = optionalText(object, "parentId")

	depth := optionalNumber(object, "spawnDepth")
	if depth != nil {
		meta.SpawnDepth = *depth
	}

	return meta
}

func nearestApp(
	pid float64, procs map[float64]Proc, hosted map[float64]pty.ID,
) (terminalRule, bool) {
	rules := terminalRules()
	seen := map[float64]bool{}

	for proc, found := procs[pid]; found; proc, found = procs[proc.PPID] {
		if seen[proc.PPID] {
			return terminalRule{}, false
		}

		for _, rule := range rules {
			if strings.HasSuffix(proc.Path, rule.ancestor) {
				return rule, true
			}
		}

		if _, isHosted := hosted[proc.PPID]; isHosted {
			return terminalRule{}, false
		}

		seen[proc.PPID] = true
	}

	return terminalRule{}, false
}

func (s *store) terminalOf(session *Session) *termapp.Terminal {
	return session.terminalOf(s.procs, s.deps.Env, s.hosts.byPID)
}

// Match the exact terminal, never a name: text typed into the wrong pane can land in a shell.
func (s *Session) terminalOf(
	procs map[float64]Proc, env func(pid float64) ([]string, error), hosted map[float64]pty.ID,
) *termapp.Terminal {
	// A hosted session runs on Conn's own terminal: its environment is never read.
	if s.hosted != "" {
		return nil
	}

	if s.looked {
		return s.terminal
	}

	if _, alive := procs[s.reg.PID]; !alive {
		return nil
	}

	s.looked = true

	rule, found := nearestApp(s.reg.PID, procs, hosted)
	if !found {
		return nil
	}

	environment, err := env(s.reg.PID)
	if err != nil {
		return nil
	}

	group, found := idOf(environment, rule.groupName, rule.isID)
	if !found {
		return nil
	}

	pane, found := idOf(environment, rule.paneName, rule.isID)
	if !found {
		return nil
	}

	s.terminal = &termapp.Terminal{App: rule.app, Group: group, Pane: pane}

	return s.terminal
}

const (
	workspaceName = "CMUX_WORKSPACE_ID"
	surfaceName   = "CMUX_SURFACE_ID"
)

const rexBlockName = "REX_BLOCK"

func idOf(environment []string, name string, isID func(value string) bool) (string, bool) {
	value, found := environmentValue(environment, name)
	if !found {
		return "", false
	}

	if !isID(value) {
		return "", false
	}

	return value, true
}

// A teammate runs on its own, so a parent that got a result back never marks it done.
func (s *Session) findTeammates(now float64, leads *Leads) {
	if len(s.lead.Teams) == 0 {
		return
	}

	if now-s.scannedAt < teamScanMs {
		return
	}

	s.scannedAt = now

	if s.finder == nil {
		since := 0.0
		if js.Truthy(s.firstAt) {
			since = s.firstAt - slackMs
		}

		s.finder = NewFinder(leads, s.leadPath, since, 0)
	}

	for _, mate := range s.finder.Find(s.lead.Teams) {
		if s.known[mate.Path] {
			continue
		}

		s.known[mate.Path] = true
		s.teammates = append(s.teammates, mate.Path)

		kind, name, shape := teammateType, mate.Name, background
		meta := transcript.AgentMeta{
			AgentType: &kind, Description: &name, ToolUseID: nil, SpawnDepth: 0,
			RequestShape: &shape, ParentID: nil,
		}
		s.agents = append(s.agents, &agentEntry{
			path: mate.Path, tail: transcript.NewTail(mate.Path),
			state: transcript.NewAgentState(strings.TrimSuffix(filepath.Base(mate.Path), jsonlExt),
				meta),
		})
	}
}

func (s *Session) teamTag() *TeamTag {
	var size int64
	if s.leadTail != nil {
		size = s.leadTail.Size
	}

	if s.tagStale(size) {
		head := ReadTeamHead(s.leadPath)
		s.tagRead = &tagRead{size: size, tag: head.Tag, final: head.Decided}
	}

	return s.tagRead.tag
}

func (s *Session) tagStale(size int64) bool {
	if s.tagRead == nil {
		return true
	}

	if s.tagRead.tag != nil {
		return false
	}

	if s.tagRead.final {
		return false
	}

	return s.tagRead.size != size
}

// The archive reads uncapped: a final row must not rest on a lookup that ran out of reads.
func (s *Session) team(now float64, leads *Leads, fresh bool) *snapshot.Team {
	if s.leadPath == "" {
		return nil
	}

	tag := s.teamTag()
	if tag == nil {
		return nil
	}

	if tag.Name == teamLead {
		return nil
	}

	if s.claim == nil {
		s.claim = &teamClaim{at: negativeInfinity(), value: nil}
	}

	if fresh {
		s.claim.at = negativeInfinity()
	}

	if now-s.claim.at >= teamScanMs {
		s.claim = &teamClaim{at: now, value: nil}

		limit := 0
		if fresh {
			limit = -1
		}

		lead := leads.Path(s.leadPath, *tag, LeadOpts{Limit: limit, FirstAt: nil, First: ""})
		if lead != "" {
			s.claim.value = &snapshot.Team{
				Name: tag.Team, LeadSessionID: strings.TrimSuffix(filepath.Base(lead), jsonlExt),
				LeadID: nil,
			}
		}
	}

	return s.claim.value
}
