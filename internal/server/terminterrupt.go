package server

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/claytoncasey01/conn/internal/pty"
)

// A second Ctrl-C soon after the first makes claude quit, so a quick repeat is not typed.

const (
	interruptSuffix = "/interrupt"
	interruptKey    = 0x03

	textEnded     = "the session has ended"
	textInputCap  = "too much input to this session at once: try again in a moment"
	textNotTaking = "the program is not taking input"
	textPasteShut = "a paste into the terminal was cut short and has just been closed: " +
		"interrupt again"
	textNotEmpty = "an interrupt takes no body"
	textAlready  = "an interrupt was just sent or is being sent: a second Ctrl-C so soon " +
		"could make the program quit"

	// It outlasts claude's own window for a second Ctrl-C to quit it.
	interruptRepeatWindow = 3 * time.Second
)

type interrupts struct {
	now func() time.Time

	mu   sync.Mutex
	sent map[pty.ID]time.Time
}

func newInterrupts(now func() time.Time) *interrupts {
	return &interrupts{now: now, mu: sync.Mutex{}, sent: make(map[pty.ID]time.Time)}
}

func (record *interrupts) claim(sessionID pty.ID) (time.Time, bool) {
	record.mu.Lock()
	defer record.mu.Unlock()

	now := record.now()

	for held, sentAt := range record.sent {
		if now.Sub(sentAt) >= interruptRepeatWindow {
			delete(record.sent, held)
		}
	}

	_, recent := record.sent[sessionID]
	if recent {
		return time.Time{}, false
	}

	record.sent[sessionID] = now

	return now, true
}

func (record *interrupts) release(sessionID pty.ID, claimedAt time.Time) {
	record.mu.Lock()
	defer record.mu.Unlock()

	held, found := record.sent[sessionID]
	if !found {
		return
	}

	if held.Equal(claimedAt) {
		delete(record.sent, sessionID)
	}
}

func interruptID(urlPath string) (pty.ID, bool) {
	rest, found := strings.CutSuffix(urlPath, interruptSuffix)
	if !found {
		return "", false
	}

	return terminalID(rest)
}

func (t *Terminals) interrupt(w http.ResponseWriter, r *http.Request, sessionID pty.ID) {
	if r.Method != http.MethodPost {
		sendJSON(w, http.StatusMethodNotAllowed, errorBody{Error: textMethod})

		return
	}

	if !fromOwnPage(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil {
		sendJSON(w, http.StatusBadRequest, errorBody{Error: textNotEmpty})

		return
	}

	if len(data) > 0 {
		sendJSON(w, http.StatusBadRequest, errorBody{Error: textNotEmpty})

		return
	}

	// An empty write only asks whether the host holds the session, so an unissued id is refused.
	err = t.host.Write(sessionID, nil)
	if err != nil {
		code, text := interruptFailure(err)
		sendJSON(w, code, errorBody{Error: text})

		return
	}

	t.typeInterrupt(w, sessionID)
}

func (t *Terminals) typeInterrupt(w http.ResponseWriter, sessionID pty.ID) {
	claimedAt, claimed := t.interrupts.claim(sessionID)
	if !claimed {
		sendJSON(w, http.StatusConflict, errorBody{Error: textAlready})

		return
	}

	t.budgets.join(sessionID)
	defer t.budgets.leave(sessionID)

	if !t.budgets.spend(sessionID, inputCost{bytes: 1, resize: false}) {
		t.interrupts.release(sessionID, claimedAt)
		sendJSON(w, http.StatusTooManyRequests, errorBody{Error: textInputCap})

		return
	}

	err := t.host.Write(sessionID, []byte{interruptKey})
	if err != nil {
		t.interrupts.release(sessionID, claimedAt)

		code, text := interruptFailure(err)
		sendJSON(w, code, errorBody{Error: text})

		return
	}

	sendJSON(w, http.StatusOK, interrupted{OK: true})
}

type interrupted struct {
	OK bool `json:"ok"`
}

func interruptFailure(err error) (int, string) {
	switch {
	case errors.Is(err, pty.ErrNoSession):
		return http.StatusNotFound, textNotFound
	case errors.Is(err, pty.ErrEnded):
		return http.StatusConflict, textEnded
	case errors.Is(err, pty.ErrPasteClosed):
		return http.StatusConflict, textPasteShut
	case errors.Is(err, pty.ErrInputBlocked):
		return http.StatusBadGateway, textNotTaking
	}

	return http.StatusInternalServerError, textFailed
}
