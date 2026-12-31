package sessions

import (
	"slices"

	"github.com/claytoncasey01/conn/internal/termapp"
)

const maxServerBlocks = 64

func (s *store) heardServers(event termapp.Event) {
	known, found := s.stream.servers[event.Block]
	if slices.Equal(known, event.Servers) {
		return
	}

	if !found && len(s.stream.servers) >= maxServerBlocks {
		return
	}

	s.version++

	if len(event.Servers) == 0 {
		delete(s.stream.servers, event.Block)

		return
	}

	s.stream.servers[event.Block] = event.Servers
}

func (s *store) forgetServers() {
	if len(s.stream.servers) > 0 {
		clear(s.stream.servers)
		s.version++
	}
}

// Claude Code listens on a port of its own, which is no server to open.
func (s *store) serversOf(session *Session) []int {
	terminal := s.terminalOf(session)
	if terminal == nil || terminal.App != termapp.Rex {
		return nil
	}

	ports := []int{}

	for _, server := range s.stream.servers[terminal.Pane] {
		if server.PID != session.file.PID {
			ports = append(ports, server.Port)
		}
	}

	slices.Sort(ports)

	return slices.Compact(ports)
}
