// Package rex is the Rex terminal app. It opens a session in a new window of a Rex session, and
// does what Conn does with a session's terminal there (paste, type, press Enter, read, focus,
// close), as the shapes in termapp, by running the rex command. The part that needs no process
// reads what rex answers in JSON and decides which Rex session a new Conn session opens in.
// Every reader takes the reply's bytes and gives plain values, or ErrShape when the reply is not
// the shape Conn was written against, so a change in Rex stops a read instead of misreading it.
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

	// MaxSessions bounds how many sessions one session.list reply may hold, and so how many Rex
	// sessions Settings offers to pick from.
	MaxSessions = 256

	// maxClients bounds how many clients one client.list reply may hold.
	maxClients = 1000

	// maxCount bounds a count in a reply (a block's text length in bytes, a blob's id). Rex
	// holds at most about 64 MiB of text for a block, so a count past this is not Rex's.
	maxCount = 1 << 30

	// goneNote is why a new session is not in the Rex session the person picked.
	goneNote = "opened in the Rex session conn: the Rex session you picked is gone"

	// unpickedNote is why a new session set to open in a Rex session of the person's own is not
	// there: none is picked. The settings never hold that, so it is a guard.
	unpickedNote = "opened in the Rex session conn: no Rex session is picked in Settings"

	// kindApp is the info.kind of a client that is the Rex app.
	kindApp = "app"
	// transportLocal is the principal.transport of a client on this machine, through Rex's
	// socket. Only such an app can be brought to the front here.
	transportLocal = "unix"
	// platformLocal is the info.platform of a Rex app that open -b can bring to the front.
	platformLocal = "macos"
	// stateConnected is the connection_state of a client that is still there.
	stateConnected = "connected"
)

// ErrShape is that a reply is not the JSON Rex answers with.
var ErrShape = errors.New("the reply from Rex is not in the shape Conn reads")

// ErrNotText is that the screen read from Rex is not valid UTF-8.
var ErrNotText = errors.New("the screen read from Rex is not valid UTF-8 text")

// ErrTooMany is that a reply from Rex lists more than Conn reads.
var ErrTooMany = errors.New("the reply from Rex lists more than Conn reads")

// Session is one Rex session from session.list. Label is empty for a session without one.
type Session struct{ ID, Label string }

// Placement is where a new session opens.
type Placement struct {
	// SessionID is the Rex session to open in, empty when the conn session must be created.
	SessionID string
	// Create is that the Rex session labelled ConnLabel is made first.
	Create bool
	// Note is why it is not where the setting asked, empty when it is.
	Note string
}

// shapeError is ErrShape with what was wrong.
func shapeError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrShape, fmt.Sprintf(format, args...))
}

// readObject is the reply as a JSON object.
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

// member is the value at key, nil when the key is absent.
func member(object *js.Object, key string) any {
	value, _ := object.Get(key)

	return value
}

// stringField is the text at key.
func stringField(object *js.Object, key string) (string, error) {
	text, isText := member(object, key).(string)
	if !isText {
		return "", shapeError("%s is missing or not text", key)
	}

	return text, nil
}

// optionalString is the text at key, empty when the key is absent.
func optionalString(object *js.Object, key string) (string, error) {
	_, present := object.Get(key)
	if !present {
		return "", nil
	}

	return stringField(object, key)
}

// countField is the whole number at key, from 0 up to maxCount.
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

// listField is the array at key.
func listField(object *js.Object, key string) ([]any, error) {
	list, isList := member(object, key).([]any)
	if !isList {
		return nil, shapeError("%s is missing or not a list", key)
	}

	return list, nil
}

// checkID is whether text is prefix followed by a lowercase UUID.
func checkID(text, prefix string) error {
	if !termapp.IsRexID(text, prefix) {
		return shapeError("%q is not an id starting with %s", text, prefix)
	}

	return nil
}

// ParseFormat reads the reply of the format call: the id of the text it made and the
// text's length in raw bytes (its total).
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

// ParseBlob reads the reply of the blob_read call: a piece of the text, and whether it is the
// last.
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

// TailLines keeps the last lines of data and fails with ErrNotText when what it keeps is not
// valid UTF-8. When cut is true the read began inside the text, so the first line may be cut and
// everything up to the first newline is dropped (a text without a newline is then one possibly
// cut line, and nothing is kept); when cut is false the first line is whole and is kept. One
// final newline is not a line. Bytes in the lines dropped do not matter, because they are not
// what is read. A line count under 1 is a bug in the caller.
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

// ParseSessions reads session.list's reply, at most MaxSessions, else ErrTooMany. Each id is
// listed once, else it is ErrShape: the ids are what Settings offers to pick from, one each.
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

// readSession is one entry of session.list.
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

// ParseAppClients reads client.list's reply and counts the clients that are connected and are
// the Rex app on this machine: info.kind "app", principal.transport "unix", and info.platform
// "macos" when it names one. A client without info, of another kind such as the command line, on
// another machine, or that does not say how it connects is not counted: bringing Rex to the
// front with none of those would start it. More than maxClients is ErrTooMany.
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

// isAppClient is whether one entry of client.list is a connected Rex app on this machine.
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

// isLocal is whether an app client is on this machine: connected through Rex's socket, and on
// macOS when its info names a platform.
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

// optionalObject is the object at key, and false when the key is absent.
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

// ParseFormatWhole reads the format call's reply when the whole text fit in it: the text, and
// true. Such a reply has eof true and the text in content, and no id to read the text from (an
// empty screen, or a text no longer than the max_bytes asked). A total, when the reply has one,
// must be the content's length in raw bytes, else it is ErrShape. A reply without eof, or with
// eof false, is false: ParseFormat reads it.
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

// checkWholeTotal is whether the total a whole text's reply gives, when it gives one, is the
// content's length in raw bytes: a content cut short, or with more than Rex counted, is not the
// whole text.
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

// ParseNewTab reads the reply of rex new --json: the block of the tab the session was made
// with, the first block of its first window.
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

// ParseSessionID reads a reply that names one Rex session at its top, in session_id: block
// inspect's (the session the block is in) and rex new --json's (the session it made).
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

// Place decides where a new session opens, from the setting (settings.PlaceConn or
// settings.PlaceSession), the id of the session the person picked, and the sessions Rex has.
// The conn setting, and any setting it does not know, opens in the first session labelled
// ConnLabel, or says to make one. The session setting opens in the picked session, and falls
// back to conn with a note saying why: none was picked, or it is gone.
func Place(placement, picked string, sessions []Session) Placement {
	if placement != settings.PlaceSession {
		return inConn(sessions, "")
	}

	if picked == "" {
		return inConn(sessions, unpickedNote)
	}

	for _, session := range sessions {
		if session.ID == picked {
			return Placement{SessionID: picked, Create: false, Note: ""}
		}
	}

	return inConn(sessions, goneNote)
}

// inConn is the placement in the conn session, with note.
func inConn(sessions []Session, note string) Placement {
	for _, session := range sessions {
		if session.Label == ConnLabel {
			return Placement{SessionID: session.ID, Create: false, Note: note}
		}
	}

	return Placement{SessionID: "", Create: true, Note: note}
}
