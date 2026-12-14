package sessions

import (
	"cmp"
	"slices"

	"github.com/claytoncasey01/conn/internal/codingtool"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/snapshot"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/transcript"
)

// Only the stream tells of another tool's terminals, so Conn keeps at most this many.
const maxToolTerminals = 32

// toolTerminal is a Rex terminal running a coding tool other than Claude Code.
type toolTerminal struct {
	folder string
	status termapp.Status
	// comm is the owner's name in the process table when first seen there, as Rex can name a
	// program by the file a link leads to.
	comm string
}

// Ready lists every terminal running a tool, so it replaces what Conn knew.
func (s *store) heardTools(terminals []termapp.Event) {
	clear(s.tools)

	for _, terminal := range terminals {
		s.heardTool(terminal)
	}

	s.version++
}

// heardTool keeps what an event says of a terminal no shown Claude session runs in.
func (s *store) heardTool(event termapp.Event) {
	known, found := s.tools[event.Block]

	if event.Kind != termapp.EventStatus || !codingtool.IsListed(event.Status.App) {
		if found {
			delete(s.tools, event.Block)
			s.version++
		}

		return
	}

	if !found && len(s.tools) >= maxToolTerminals {
		return
	}

	folder := event.Folder
	if folder == "" {
		folder = known.folder
	}

	comm := ""
	if found && known.status.OwnerPID == event.Status.OwnerPID {
		comm = known.comm
	}

	s.tools[event.Block] = s.pinned(toolTerminal{
		folder: folder, status: *event.Status, comm: comm,
	})
	s.version++
}

func (s *store) pinned(tool toolTerminal) toolTerminal {
	proc, found := s.procs[tool.status.OwnerPID]
	if tool.comm == "" && found {
		tool.comm = proc.Comm
	}

	return tool
}

// A tool that has quit can leave its last status on the terminal, so its program must still run.
func (s *store) toolRuns(tool toolTerminal) bool {
	proc, found := s.procs[tool.status.OwnerPID]

	return found && tool.comm != "" && proc.Comm == tool.comm
}

// A program not in the process table yet is pinned at the next read, which is after it started.
func (s *store) forgetQuitTools() {
	for block, tool := range s.tools {
		pinned := s.pinned(tool)
		if !s.toolRuns(pinned) {
			delete(s.tools, block)
			s.version++

			continue
		}

		s.tools[block] = pinned
	}
}

// Without the stream nothing keeps the rows true, and ready brings them back.
func (s *store) forgetTools() {
	if len(s.tools) > 0 {
		clear(s.tools)
		s.version++
	}
}

func (s *store) toolRows() []snapshot.ToolRow {
	rows := []snapshot.ToolRow{}

	for block, tool := range s.tools {
		repo := s.folderRepo(tool.folder)

		// A folder Conn cannot place could be in a repository the allowlist leaves out.
		hidden := tool.folder == "" || repo != "" && !s.deps.Hooks.RepoVisible(repo)
		if hidden || !s.toolRuns(tool) {
			continue
		}

		rows = append(rows, toolRow(block, tool, repo))
	}

	slices.SortFunc(rows, func(left, right snapshot.ToolRow) int {
		return cmp.Or(cmp.Compare(right.UpdatedAt, left.UpdatedAt), cmp.Compare(left.ID, right.ID))
	})

	return rows
}

func toolRow(block string, tool toolTerminal, repo string) snapshot.ToolRow {
	status, waitingFor := regIdle, (*string)(nil)

	switch tool.status.State {
	case termapp.StateWorking:
		status = regBusy
	case termapp.StateBlocked:
		status, waitingFor = regWaiting, waitingForKind(tool.status.Kind)
		if waitingFor == nil {
			waitingFor = new(defaultWaiting)
		}
	}

	var shownRepo *string
	if repo != "" {
		shownRepo = &repo
	}

	return snapshot.ToolRow{
		ID: block, Tool: tool.status.App, Cwd: tool.folder,
		Project: snapshot.ProjectOf(tool.folder), Repo: shownRepo, Status: status,
		WaitingFor: waitingFor, Activity: js.Clip(tool.status.Message, transcript.ActivityUnits),
		UpdatedAt: tool.status.UpdatedAt,
	}
}
