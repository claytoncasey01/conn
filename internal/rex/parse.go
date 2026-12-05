// Package rex opens and drives sessions in the Rex terminal app through the rex command.
package rex

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/settings"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	// ConnLabel is the label of the Rex session Conn opens its sessions in.
	ConnLabel = "conn"

	// MaxSessions bounds the sessions one session.list reply may hold.
	MaxSessions = 256

	maxClients = 1000
	maxCount   = 1 << 30
	goneNote   = "opened in the Rex session conn: the Rex session you picked is gone"

	kindApp        = "app"
	transportLocal = "unix"
	platformLocal  = "macos"
	stateConnected = "connected"
)

// ErrShape is that a reply is not the JSON Rex answers with.
var ErrShape = errors.New("the reply from Rex is not in the shape Conn reads")

// ErrNotText is that the screen read from Rex is not valid UTF-8.
var ErrNotText = errors.New("the screen read from Rex is not valid UTF-8 text")

// ErrTooMany is that a reply from Rex lists more than Conn reads.
var ErrTooMany = errors.New("the reply from Rex lists more than Conn reads")

// Session is one Rex session from session.list.
type Session struct{ ID, Label string }

// Placement is where a new session opens.
type Placement struct {
	SessionID string
	Create    bool
	Note      string
}

func shapeError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrShape, fmt.Sprintf(format, args...))
}

func readObject(raw []byte) (*js.Object, error) {
	parsed, err := js.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrShape, err)
	}

	object, isObject := parsed.(*js.Object)
	if !isObject {
		return nil, shapeError("the reply is not a JSON object")
	}

	return object, nil
}

func member(object *js.Object, key string) any {
	value, _ := object.Get(key)

	return value
}

func stringField(object *js.Object, key string) (string, error) {
	text, isText := member(object, key).(string)
	if !isText {
		return "", shapeError("%s is missing or not text", key)
	}

	return text, nil
}

func optionalString(object *js.Object, key string) (string, error) {
	_, present := object.Get(key)
	if !present {
		return "", nil
	}

	return stringField(object, key)
}

func countField(object *js.Object, key string) (int, error) {
	number, isNumber := member(object, key).(float64)
	if !isNumber {
		return 0, shapeError("%s is missing or not a number", key)
	}

	whole := number == math.Trunc(number)
	if !whole || number < 0 || number > maxCount {
		return 0, shapeError("%s is not a whole number from 0 to %d", key, maxCount)
	}

	return int(number), nil
}

func listField(object *js.Object, key string) ([]any, error) {
	list, isList := member(object, key).([]any)
	if !isList {
		return nil, shapeError("%s is missing or not a list", key)
	}

	return list, nil
}

func checkID(text, prefix string) error {
	if !termapp.IsRexID(text, prefix) {
		return shapeError("%q is not an id starting with %s", text, prefix)
	}

	return nil
}

// ParseFormat reads the format call's reply: the text's id and its length in raw bytes.
func ParseFormat(raw []byte) (int, int, error) {
	object, err := readObject(raw)
	if err != nil {
		return 0, 0, err
	}

	identifier, err := countField(object, "id")
	if err != nil {
		return 0, 0, err
	}

	total, err := countField(object, "total")
	if err != nil {
		return 0, 0, err
	}

	return identifier, total, nil
}

// ParseBlob reads a blob_read reply: a piece of the text, and whether it is the last.
func ParseBlob(raw []byte) (string, bool, error) {
	object, err := readObject(raw)
	if err != nil {
		return "", false, err
	}

	data, err := stringField(object, "data")
	if err != nil {
		return "", false, err
	}

	eof, isBool := member(object, "eof").(bool)
	if !isBool {
		return "", false, shapeError("eof is missing or not true or false")
	}

	return data, eof, nil
}

// TailLines keeps the last lines of data, dropping the first line when cut is true.
func TailLines(data string, cut bool, lines int) (string, error) {
	if lines < 1 {
		panic(fmt.Sprintf("rex.TailLines: lines is %d, want at least 1", lines))
	}

	rest := data

	if cut {
		_, after, found := strings.Cut(data, "\n")
		if !found {
			return "", nil
		}

		rest = after
	}

	all := strings.Split(strings.TrimSuffix(rest, "\n"), "\n")
	all = all[max(0, len(all)-lines):]
	kept := strings.Join(all, "\n")

	if !utf8.ValidString(kept) {
		return "", ErrNotText
	}

	return kept, nil
}

// ParseSessions reads session.list's reply, refusing too many sessions or a repeated id.
func ParseSessions(raw []byte) ([]Session, error) {
	object, err := readObject(raw)
	if err != nil {
		return nil, err
	}

	entries, err := listField(object, "sessions")
	if err != nil {
		return nil, err
	}

	if len(entries) > MaxSessions {
		return nil, fmt.Errorf("%w: %d sessions, at most %d", ErrTooMany, len(entries), MaxSessions)
	}

	sessions := make([]Session, 0, len(entries))
	seen := make(map[string]bool, len(entries))

	for index, entry := range entries {
		session, err := readSession(entry)
		if err != nil {
			return nil, fmt.Errorf("session %d: %w", index, err)
		}

		if seen[session.ID] {
			return nil, shapeError("session %d repeats the id %s", index, session.ID)
		}

		seen[session.ID] = true
		sessions = append(sessions, session)
	}

	return sessions, nil
}

func readSession(entry any) (Session, error) {
	object, isObject := entry.(*js.Object)
	if !isObject {
		return Session{}, shapeError("the session is not an object")
	}

	identifier, err := stringField(object, "session_id")
	if err != nil {
		return Session{}, err
	}

	err = checkID(identifier, termapp.RexSessionPrefix)
	if err != nil {
		return Session{}, err
	}

	label, err := optionalString(object, "label")
	if err != nil {
		return Session{}, err
	}

	return Session{ID: identifier, Label: label}, nil
}

// ParseAppClients counts the connected Rex apps on this machine in client.list's reply.
func ParseAppClients(raw []byte) (int, error) {
	object, err := readObject(raw)
	if err != nil {
		return 0, err
	}

	entries, err := listField(object, "clients")
	if err != nil {
		return 0, err
	}

	if len(entries) > maxClients {
		return 0, fmt.Errorf("%w: %d clients, at most %d", ErrTooMany, len(entries), maxClients)
	}

	apps := 0

	for index, entry := range entries {
		isApp, err := isAppClient(entry)
		if err != nil {
			return 0, fmt.Errorf("client %d: %w", index, err)
		}

		if isApp {
			apps++
		}
	}

	return apps, nil
}

func isAppClient(entry any) (bool, error) {
	object, isObject := entry.(*js.Object)
	if !isObject {
		return false, shapeError("the client is not an object")
	}

	state, err := stringField(object, "connection_state")
	if err != nil {
		return false, err
	}

	info, present, err := optionalObject(object, "info")
	if err != nil || !present {
		return false, err
	}

	kind, err := optionalString(info, "kind")
	if err != nil {
		return false, err
	}

	if state != stateConnected || kind != kindApp {
		return false, nil
	}

	return isLocal(object, info)
}

func isLocal(client, info *js.Object) (bool, error) {
	platform, err := optionalString(info, "platform")
	if err != nil {
		return false, err
	}

	principal, present, err := optionalObject(client, "principal")
	if err != nil || !present {
		return false, err
	}

	transport, err := optionalString(principal, "transport")
	if err != nil {
		return false, err
	}

	onMac := platform == "" || platform == platformLocal

	return transport == transportLocal && onMac, nil
}

func optionalObject(object *js.Object, key string) (*js.Object, bool, error) {
	value, present := object.Get(key)
	if !present {
		return nil, false, nil
	}

	inner, isObject := value.(*js.Object)
	if !isObject {
		return nil, false, shapeError("%s is not an object", key)
	}

	return inner, true, nil
}

// ParseFormatWhole reads a format reply that holds the whole text, and false for any other.
func ParseFormatWhole(raw []byte) (string, bool, error) {
	object, err := readObject(raw)
	if err != nil {
		return "", false, err
	}

	eof, present := object.Get("eof")
	if !present {
		return "", false, nil
	}

	isEnd, isBool := eof.(bool)
	if !isBool {
		return "", false, shapeError("eof is not true or false")
	}

	if !isEnd {
		return "", false, nil
	}

	content, err := stringField(object, "content")
	if err != nil {
		return "", false, err
	}

	err = checkWholeTotal(object, content)
	if err != nil {
		return "", false, err
	}

	return content, true, nil
}

func checkWholeTotal(object *js.Object, content string) error {
	_, present := object.Get("total")
	if !present {
		return nil
	}

	total, err := countField(object, "total")
	if err != nil {
		return err
	}

	if total != len(content) {
		return shapeError("the content holds %d bytes, and total says %d", len(content), total)
	}

	return nil
}

// ParseNewTab reads the block of the first tab from rex new --json's reply.
func ParseNewTab(raw []byte) (string, error) {
	object, err := readObject(raw)
	if err != nil {
		return "", err
	}

	windows, err := listField(object, "initial_windows")
	if err != nil {
		return "", err
	}

	if len(windows) == 0 {
		return "", shapeError("initial_windows is empty")
	}

	window, isObject := windows[0].(*js.Object)
	if !isObject {
		return "", shapeError("the first window is not an object")
	}

	blocks, err := listField(window, "block_ids")
	if err != nil {
		return "", err
	}

	if len(blocks) == 0 {
		return "", shapeError("the first window has no block")
	}

	block, isText := blocks[0].(string)
	if !isText {
		return "", shapeError("the first block id is not text")
	}

	err = checkID(block, termapp.RexBlockPrefix)
	if err != nil {
		return "", err
	}

	return block, nil
}

// ParseSessionID reads the Rex session id from rex's JSON reply.
func ParseSessionID(raw []byte) (string, error) {
	object, err := readObject(raw)
	if err != nil {
		return "", err
	}

	identifier, err := stringField(object, "session_id")
	if err != nil {
		return "", err
	}

	err = checkID(identifier, termapp.RexSessionPrefix)
	if err != nil {
		return "", err
	}

	return identifier, nil
}

// Place decides which Rex session a new session opens in.
func Place(placement, picked string, sessions []Session) Placement {
	if placement != settings.PlaceSession {
		return inConn(sessions, "")
	}

	for _, session := range sessions {
		if session.ID == picked {
			return Placement{SessionID: picked, Create: false, Note: ""}
		}
	}

	return inConn(sessions, goneNote)
}

func inConn(sessions []Session, note string) Placement {
	for _, session := range sessions {
		if session.Label == ConnLabel {
			return Placement{SessionID: session.ID, Create: false, Note: note}
		}
	}

	return Placement{SessionID: "", Create: true, Note: note}
}
