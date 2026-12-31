package sessions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/sessions"
	"github.com/claytoncasey01/conn/internal/termapp"
	"github.com/claytoncasey01/conn/internal/testtime"
)

func serversEvent(block string, servers ...termapp.Server) termapp.Event {
	return termapp.Event{Kind: termapp.EventServers, Block: block, Servers: servers}
}

func shownServers(t *testing.T, loop *sessions.Loop) []int {
	t.Helper()

	got, _ := read(t, loop)
	if len(got.Sessions) != 1 {
		t.Fatalf("%d sessions, want 1", len(got.Sessions))
	}

	return got.Sessions[0].Servers
}

func TestASessionsServersAreListed(t *testing.T) {
	t.Parallel()

	own, dev := termapp.Server{Port: 5000, PID: 30}, termapp.Server{Port: 5173, PID: 31}
	tests := []struct {
		name   string
		events []termapp.Event
		want   []int
	}{
		{"a dev server, sorted and once for each port", []termapp.Event{
			serversEvent(rexBlockOf(30), termapp.Server{Port: 8080, PID: 32}, dev, dev),
		}, []int{5173, 8080}},
		{"not Claude Code's own port", []termapp.Event{
			serversEvent(rexBlockOf(30), own, dev),
		}, []int{5173}},
		{"not another terminal's", []termapp.Event{
			serversEvent(rexBlockOf(31), dev), serversEvent(rexBlockOf(30)),
		}, nil},
		{"gone when it stops", []termapp.Event{
			serversEvent(rexBlockOf(30), dev), serversEvent(rexBlockOf(30)),
		}, nil},
		{"gone when the stream is lost", []termapp.Event{
			serversEvent(rexBlockOf(30), dev), eventOf(termapp.EventEnded),
		}, nil},
		{"gone at a new ready, which lists them again", []termapp.Event{
			serversEvent(rexBlockOf(30), dev), eventOf(termapp.EventReady),
		}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stream, loop := readyStream(t, newRexTerm(nil, idleBox))
			first := serversEvent(rexBlockOf(30), termapp.Server{Port: 1, PID: 99})
			stream.send(t, first)
			waitUntil(t, "the first server", func() bool {
				return slices.Equal(shownServers(t, loop), []int{1})
			})

			for _, event := range tt.events {
				stream.send(t, event)
			}

			waitUntil(t, "the servers", func() bool {
				return slices.Equal(shownServers(t, loop), tt.want)
			})
		})
	}
}

func TestServersAreKeptForALimitedNumberOfTerminals(t *testing.T) {
	t.Parallel()

	stream, loop := readyStream(t, newRexTerm(nil, idleBox))
	dev := termapp.Server{Port: 5173, PID: 31}
	other := func(index int) string { return rexBlockOf(1000 + index) }

	for index := range sessions.MaxServerBlocks {
		stream.send(t, serversEvent(other(index), dev))
	}

	stream.send(t, serversEvent(rexBlockOf(30), dev))
	time.Sleep(testtime.Scaled(quietPeriod))

	if got := shownServers(t, loop); len(got) != 0 {
		t.Fatalf("servers = %v past the limit, want none", got)
	}

	stream.send(t, serversEvent(other(0)))
	stream.send(t, serversEvent(rexBlockOf(30), dev))
	waitUntil(t, "a closed terminal to make room", func() bool {
		return slices.Equal(shownServers(t, loop), []int{5173})
	})
}

const serversGolden = "../../testdata/answers/sessions/servers.json"

func TestServersKeepTheirContract(t *testing.T) {
	t.Parallel()

	stream, loop := readyStream(t, newRexTerm(nil, idleBox))
	servers := make([]termapp.Server, 0, 4)

	for index := range cap(servers) {
		servers = append(servers, termapp.Server{Port: 5173 + index, PID: 31})
	}

	stream.send(t, serversEvent(rexBlockOf(30), servers...))
	waitUntil(t, "the servers", func() bool { return len(shownServers(t, loop)) == len(servers) })

	got := js.Marshal(map[string]any{"servers": shownServers(t, loop)})
	checkGolden(t, serversGolden, append(got, '\n'))
}
