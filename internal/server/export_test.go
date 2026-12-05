package server

import (
	"context"
	"net/http"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
)

func MarshalJSON(v any) []byte { return marshalJSON(v) }

func ServeWith(s *Server, next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, next) })
}

const (
	MaxInputFrameBytes     = maxInputFrameBytes
	MaxFrameBytes          = maxFrameBytes
	InputBytesBurst        = inputBytesBurst
	InputFramesBurst       = inputFramesBurst
	MaxConnections         = maxConnections
	MaxInputQueueFrames    = maxInputQueueFrames
	InputResizesBurst      = inputResizesBurst
	MaxReplayBytesInFlight = maxReplayBytesInFlight
)

type TerminalTimes struct {
	PingInterval       time.Duration
	PingTimeout        time.Duration
	FrameWriteTimeout  time.Duration
	ReplayWriteTimeout time.Duration
	Now                func() time.Time
}

func NewTerminalsTimed(ctx context.Context, host TerminalHost, times TerminalTimes) *Terminals {
	terminals := NewTerminals(ctx, host)

	if times.PingInterval > 0 {
		terminals.times.pingInterval = times.PingInterval
	}

	if times.PingTimeout > 0 {
		terminals.times.pingTimeout = times.PingTimeout
	}

	if times.FrameWriteTimeout > 0 {
		terminals.times.frameWriteTimeout = times.FrameWriteTimeout
	}

	if times.ReplayWriteTimeout > 0 {
		terminals.times.replayWriteTimeout = times.ReplayWriteTimeout
	}

	if times.Now != nil {
		terminals.budgets = newBudgets(times.Now)
		terminals.interrupts = newInterrupts(times.Now)
	}

	return terminals
}

const InterruptRepeatWindow = interruptRepeatWindow

func BudgetsKept(terminals *Terminals) int { return terminals.budgets.count() }

func SetTerminalEnded(terminals *Terminals, ended func(pty.ID)) { terminals.ended = ended }

func ActiveTerminals(terminals *Terminals) int {
	terminals.activeMu.Lock()
	defer terminals.activeMu.Unlock()

	return terminals.active
}
