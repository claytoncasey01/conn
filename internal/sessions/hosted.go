package sessions

import (
	"context"
	"strconv"
	"strings"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/pty"
	"github.com/claytoncasey01/conn/internal/snapshot"
)

// Nothing a process prints or holds in its environment can make a session hosted.

type hostedState struct {
	live     []pty.Info
	byPID    map[float64]pty.ID
	seen     string
	lastRows map[pty.ID]snapshot.Detail
}

func newHostedState() hostedState {
	return hostedState{
		live: nil, byPID: map[float64]pty.ID{}, seen: "",
		lastRows: map[pty.ID]snapshot.Detail{},
	}
}

type hostedRow struct {
	info    pty.Info
	key     string
	session *Session
}

func (s *store) refreshHosted() bool {
	if s.deps.Host == nil {
		return false
	}

	live := s.deps.Host.Live()
	present := map[pty.ID]bool{}
	byPID := map[float64]pty.ID{}

	var seen strings.Builder

	for _, info := range live {
		present[info.ID] = true
		seen.WriteString(string(info.ID) + exitText(info.ExitCode) + nul)

		if info.ExitCode == nil {
			byPID[float64(info.PID)] = info.ID
		}
	}

	for id := range s.hosts.lastRows {
		if !present[id] {
			delete(s.hosts.lastRows, id)
		}
	}

	changed := seen.String() != s.hosts.seen
	s.hosts.live = live
	s.hosts.byPID = byPID
	s.hosts.seen = seen.String()

	return changed
}

func exitText(code *int) string {
	if code == nil {
		return "running"
	}

	return strconv.Itoa(*code)
}

func (s *store) markHosted() {
	for _, key := range s.order {
		session := s.sessions[key]
		if session.hosted != "" {
			continue
		}

		hostedID, hosted := s.hosts.byPID[session.reg.PID]
		if !hosted {
			continue
		}

		session.hosted = hostedID
	}
}

func (s *store) rowID(key string) string {
	hostedID := s.sessions[key].hosted
	if hostedID != "" {
		return string(hostedID)
	}

	return key
}

func (s *store) hostedRow(hostedID pty.ID) (hostedRow, bool) {
	for _, info := range s.hosts.live {
		if info.ID == hostedID {
			return s.rowOf(info), true
		}
	}

	return hostedRow{info: pty.Info{}, key: "", session: nil}, false
}

func (s *store) rowOf(info pty.Info) hostedRow {
	row := hostedRow{info: info, key: "", session: nil}
	if info.ExitCode != nil {
		return row
	}

	key := js.Number(float64(info.PID))

	session, found := s.sessions[key]
	if !found {
		return row
	}

	if session.hosted != info.ID {
		return row
	}

	row.key = key
	row.session = session

	return row
}

// Conn started it, so it is never hidden for being in a repository off the allowlist.
func (s *store) hostedDetail(
	ctx context.Context, info pty.Info, now float64, runKeys map[string]bool,
) snapshot.Detail {
	row := s.rowOf(info)
	if row.session != nil {
		detail := s.detail(ctx, row.session, now, runKeys, rowFacts{
			id: string(info.ID), canReply: true, ask: s.askOf(row.key, row.session),
			hosted: true, exitCode: nil,
		})
		s.hosts.lastRows[info.ID] = detail

		return detail
	}

	if info.ExitCode == nil {
		return s.unregisteredDetail(ctx, info, now, runKeys)
	}

	last, had := s.hosts.lastRows[info.ID]
	if !had {
		last = s.unregisteredDetail(ctx, info, now, runKeys)
	}

	return endedDetail(last, *info.ExitCode)
}

func (s *store) unregisteredDetail(
	ctx context.Context, info pty.Info, now float64, runKeys map[string]bool,
) snapshot.Detail {
	name := info.Name
	started := float64(info.StartedAt.UnixMilli())
	session := newSession(Reg{
		PID: float64(info.PID), SessionID: "", Cwd: info.Dir, Name: &name, Status: regIdle,
		WaitingFor: nil, StartedAt: &started, UpdatedAt: &started, StatusUpdatedAt: nil,
		Version: nil,
	})
	session.hosted = info.ID

	return s.detail(ctx, session, now, runKeys, rowFacts{
		id: string(info.ID), canReply: true, ask: nil, hosted: true, exitCode: nil,
	})
}

func endedDetail(last snapshot.Detail, exitCode int) snapshot.Detail {
	ended := last
	ended.Status = snapshot.StatusIdle
	ended.WaitingFor = nil
	ended.Ask = nil
	ended.CanReply = false
	ended.ExitCode = &exitCode

	return ended
}

func (s *store) readHostedAsks(now float64) {
	if s.deps.Host == nil {
		return
	}

	for _, key := range s.order {
		session := s.sessions[key]
		if session.hosted == "" {
			continue
		}

		if session.reg.Status != regWaiting {
			continue
		}

		lines, mark, err := s.deps.Host.ScreenLines(session.hosted, askLines)
		if err != nil {
			continue
		}

		stamp := statusStamp(session.reg)
		found := withInputs(s.screenAsk(key, session, ask.ScreenText(lines), stamp), mark.Inputs)
		s.record(key, session, stamp, s.keepAnswered(key, session, stamp, found), now)
	}
}
