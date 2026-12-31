package reviews

import "math"

// The decisions about a finished review session.
const (
	DecisionClose = "close"
	DecisionWait  = "wait"
)

// CloseFacts are what the close decision is made on. Finished means nothing is left to wait for.
type CloseFacts struct {
	IdleForMs           float64 `json:"idleForMs"`
	InputEmpty          bool    `json:"inputEmpty"`
	ReviewedSinceLaunch bool    `json:"reviewedSinceLaunch"`
	Finished            bool    `json:"finished"`
	AfterMs             float64 `json:"afterMs"`
	CapMs               float64 `json:"capMs"`
}

// CloseDecision is whether a review or self-review session Conn launched should close now.
func CloseDecision(facts CloseFacts) string {
	if !facts.InputEmpty {
		return DecisionWait
	}

	if math.IsNaN(facts.IdleForMs) {
		return DecisionWait
	}

	if math.IsInf(facts.IdleForMs, 0) {
		return DecisionWait
	}

	if facts.IdleForMs < 0 {
		return DecisionWait
	}

	if facts.Finished {
		return DecisionClose
	}

	if facts.ReviewedSinceLaunch {
		if facts.IdleForMs >= facts.AfterMs {
			return DecisionClose
		}
	}

	if facts.IdleForMs >= facts.CapMs {
		return DecisionClose
	}

	return DecisionWait
}
