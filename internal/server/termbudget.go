package server

import (
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
)

const (
	inputBytesPerSecond   = 1 << 20
	inputBytesBurst       = 1 << 20
	inputFramesPerSecond  = 250
	inputFramesBurst      = 500
	inputResizesPerSecond = 10
	inputResizesBurst     = 20
)

type inputCost struct {
	bytes  int
	resize bool
}

type inputBudget struct {
	bytes   float64
	frames  float64
	resizes float64
	at      time.Time
}

func fullBudget(now time.Time) inputBudget {
	return inputBudget{
		bytes: inputBytesBurst, frames: inputFramesBurst, resizes: inputResizesBurst, at: now,
	}
}

func refillInput(budget inputBudget, now time.Time) inputBudget {
	elapsed := max(now.Sub(budget.at), 0).Seconds()

	refilled := inputBudget{
		bytes:   min(inputBytesBurst, budget.bytes+elapsed*inputBytesPerSecond),
		frames:  min(inputFramesBurst, budget.frames+elapsed*inputFramesPerSecond),
		resizes: min(inputResizesBurst, budget.resizes+elapsed*inputResizesPerSecond),
		at:      budget.at,
	}
	if now.After(budget.at) {
		refilled.at = now
	}

	return refilled
}

func spendInput(budget inputBudget, now time.Time, cost inputCost) (inputBudget, bool) {
	refilled := refillInput(budget, now)

	if refilled.frames < 1 {
		return refilled, false
	}

	if refilled.bytes < float64(cost.bytes) {
		return refilled, false
	}

	if cost.resize {
		if refilled.resizes < 1 {
			return refilled, false
		}

		refilled.resizes--
	}

	refilled.frames--
	refilled.bytes -= float64(cost.bytes)

	return refilled, true
}

func isFull(budget inputBudget) bool {
	if budget.bytes < inputBytesBurst {
		return false
	}

	if budget.frames < inputFramesBurst {
		return false
	}

	return budget.resizes >= inputResizesBurst
}

// A budget outlives its last viewer until refilled, so overspending cannot buy a full one.
type budgets struct {
	now func() time.Time

	mu   sync.Mutex
	held map[pty.ID]*heldBudget
}

type heldBudget struct {
	budget  inputBudget
	holders int
}

func newBudgets(now func() time.Time) *budgets {
	return &budgets{now: now, mu: sync.Mutex{}, held: make(map[pty.ID]*heldBudget)}
}

func (b *budgets) join(sessionID pty.ID) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.forgetFull()

	held, found := b.held[sessionID]
	if !found {
		held = &heldBudget{budget: fullBudget(b.now()), holders: 0}
		b.held[sessionID] = held
	}

	held.holders++
}

func (b *budgets) leave(sessionID pty.ID) {
	b.mu.Lock()
	defer b.mu.Unlock()

	held := b.mustHold(sessionID)
	held.holders--

	b.forgetFull()
}

func (b *budgets) spend(sessionID pty.ID, cost inputCost) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	held := b.mustHold(sessionID)

	var allowed bool

	held.budget, allowed = spendInput(held.budget, b.now(), cost)

	return allowed
}

func (b *budgets) forgetFull() {
	now := b.now()

	for sessionID, held := range b.held {
		if held.holders > 0 {
			continue
		}

		if isFull(refillInput(held.budget, now)) {
			delete(b.held, sessionID)
		}
	}
}

func (b *budgets) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.held)
}

func (b *budgets) mustHold(sessionID pty.ID) *heldBudget {
	held, found := b.held[sessionID]
	if !found {
		panic("server: an input budget was used by a viewer that never joined")
	}

	if held.holders <= 0 {
		panic("server: an input budget was used by a viewer that never joined")
	}

	return held
}
