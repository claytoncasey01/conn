package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/claytoncasey01/conn/internal/argv"
	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/run"
	"github.com/claytoncasey01/conn/internal/sessionarg"
	"github.com/claytoncasey01/conn/internal/termapp"
)

const (
	// rexTimeout bounds one rex call, and bringing Rex to the front. rex ends a request itself
	// after its own --timeout, 10 s by default, and says why on stderr; Conn's bound exceeds
	// it so that Conn receives rex's own error rather than stopping rex first. It still stops
	// a rex that hangs past its own limit.
	rexTimeout = 15 * time.Second

	// maxOutputBytes caps what one rex call may print. A read asks for maxReadBytes at a time.
	maxOutputBytes = 1 << 20

	// maxReadBytes is how much of the end of a block's text a read asks for, in raw bytes. About
	// 80 lines of a wide terminal is a few KiB.
	maxReadBytes = 16 << 10

	// maxEscapedBytes is the most bytes JSON writes for one raw byte of text: a control
	// character, as \u001b. Rex counts a reply's max_bytes on the JSON text.
	maxEscapedBytes = 6

	// minReplyBytes is the fewest raw bytes a blob_read reply that is not the last carries:
	// maxReadBytes of JSON at maxEscapedBytes each, less a character it stops short of, since a
	// reply ends on a character.
	minReplyBytes = maxReadBytes/maxEscapedBytes - (utf8.UTFMax - 1)

	// tailReplies is the most replies a tail of maxReadBytes takes.
	tailReplies = (maxReadBytes + minReplyBytes - 1) / minReplyBytes

	// maxReadCalls bounds the blob_read calls of one read: the replies of the tail, and
	// utf8.UTFMax-1 more that step a start falling inside a character onto the next one.
	maxReadCalls = tailReplies + utf8.UTFMax - 1

	// maxErrorUnits is how much of rex's error an open shows, as the sessions' app errors are cut.
	maxErrorUnits = 200

	// codeNone is the exit code of a failure Conn finds itself, when no program failed.
	codeNone = -1

	// maxOpenCalls is the most rex calls one open makes: session.list, new, run and the close
	// of the new conn session's empty tab.
	maxOpenCalls = 4

	// openWaitTimeout bounds how long an open waits for the one ahead of it: as long as that one
	// may take, each of its calls bounded by rexTimeout.
	openWaitTimeout = maxOpenCalls * rexTimeout

	// rexBundleID is the Rex app's bundle id on macOS, from `osascript -e 'id of app "Rex"'`.
	rexBundleID = "com.superlogical.rex"

	// openProgram is macOS's open, which brings an app that is running to the front.
	openProgram = "/usr/bin/open"

	// replacement is what Rex gives for each byte of a character a read starts inside.
	replacement = string(utf8.RuneError)

	// blockCommand is the rex command that acts on blocks.
	blockCommand = "block"

	// jsonFlag asks rex for its reply as JSON.
	jsonFlag = "--json"

	// noAutostart tells rex not to start a Rex server when none is running (rex's global
	// --autostart, true by default).
	noAutostart = "--autostart=false"

	// tabNote starts the note of a new conn session whose empty tab Conn could not close.
	tabNote = "the new Rex session conn keeps an empty tab, which Conn could not close: "

	// noLine is why a failed open offers no command to paste.
	noLine = "; the folder or the command holds a character other than printable ASCII, so " +
		"there is no command to paste"
)

// ErrShortRead is that a read of the screen did not reach the end of the text.
var ErrShortRead = errors.New("the screen read from Rex did not reach its end")

// ErrNoApp is that no Rex app is connected, so nothing can be brought to the front.
var ErrNoApp = errors.New("the Rex app is not running")

// ErrPasteNotText is that the text to paste is not valid UTF-8, which JSON would change.
var ErrPasteNotText = errors.New("the text to paste is not valid UTF-8 text")

// ErrOpenBusy is that an open waited openWaitTimeout, or until its request ended, while
// another open in Rex ran, and so started nothing.
var ErrOpenBusy = errors.New("another session was still opening in Rex")

// ErrNotBlock is that a terminal does not name a Rex block. rex falls back to Conn's own block,
// or the focused one, when none is named, so nothing is called.
var ErrNotBlock = errors.New("the terminal is not a Rex block")

// Runner runs rex with args, and stdin as its input.
type Runner func(ctx context.Context, args []string, stdin string) run.Result

// Command runs the rex program bin, each call bounded in time and in what it may print. Rex
// gets Conn's environment: every call names its block or session, so none falls back to the
// block Conn itself runs in.
func Command(bin string) Runner {
	return func(ctx context.Context, args []string, stdin string) run.Result {
		return run.Cmd(ctx, bin, args, run.Opts{
			Dir: "", Timeout: rexTimeout, MaxOutputBytes: maxOutputBytes, Stdin: stdin, Env: nil,
		})
	}
}

// withoutAutostart is rex with every call told not to start a Rex server. Conn never starts
// one: when Rex is not running, the call fails, and what rex said is the reason.
func withoutAutostart(rex Runner) Runner {
	return func(ctx context.Context, args []string, stdin string) run.Result {
		return rex(ctx, append([]string{noAutostart}, args...), stdin)
	}
}

// Ops are what Conn does with a session's terminal in Rex, through the rex program bin. Focus
// brings the Rex app to the front with bringForward.
func Ops(bin string) termapp.Ops { return OpsWith(Command(bin), bringForward) }

// OpsWith is Ops over rex, with front as the way the Rex app is brought to the front. Tests give
// both as fakes. Every op first checks that its terminal names a block.
func OpsWith(rex Runner, front func(ctx context.Context) run.Result) termapp.Ops {
	rex = withoutAutostart(rex)

	return termapp.Ops{
		Paste: func(ctx context.Context, at termapp.Terminal, text string) run.Result {
			return onBlock(at, func(block string) run.Result {
				return paste(ctx, rex, block, text)
			})
		},
		// The text goes on stdin, so a text starting with "-" is never read as a flag.
		Type: func(ctx context.Context, at termapp.Terminal, text string) run.Result {
			return onBlock(at, func(block string) run.Result {
				return rex(ctx, scoped("send", block), text)
			})
		},
		Enter: func(ctx context.Context, at termapp.Terminal) run.Result {
			return onBlock(at, func(block string) run.Result {
				return rex(ctx, append(scoped("send-key", block), "enter"), "")
			})
		},
		Read: func(ctx context.Context, at termapp.Terminal, lines int) run.Result {
			return onBlock(at, func(block string) run.Result {
				return read(ctx, rex, block, lines)
			})
		},
		Focus: func(ctx context.Context, at termapp.Terminal) run.Result {
			return onBlock(at, func(block string) run.Result {
				return focus(ctx, rex, front, block)
			})
		},
		// block close takes the block alone, and closing a session's last block leaves the
		// session: a close never ends a Rex session.
		Close: func(ctx context.Context, at termapp.Terminal) run.Result {
			return onBlock(at, func(block string) run.Result {
				return closeBlock(ctx, rex, block)
			})
		},
	}
}

// closeBlock closes block alone. Closing a session's last block leaves the session.
func closeBlock(ctx context.Context, rex Runner, block string) run.Result {
	return rex(ctx, []string{blockCommand, "close", "-s", block, block}, "")
}

// onBlock is action on the block terminal names, or ErrNotBlock when it names none.
func onBlock(terminal termapp.Terminal, action func(block string) run.Result) run.Result {
	err := checkID(terminal.Pane, termapp.RexBlockPrefix)
	if err != nil {
		return failure(fmt.Errorf("%w: %q", ErrNotBlock, terminal.Pane))
	}

	return action(terminal.Pane)
}

// apiCall is a call of the server's method with argument, a JSON object, or none.
func apiCall(method string, argument ...string) []string {
	return append([]string{"api", "call", method}, argument...)
}

// blockCall is a call of block's method with argument, a JSON object.
func blockCall(block, method, argument string) []string {
	return []string{blockCommand, "call", "-s", block, method, "-b", block, argument}
}

// scoped is the start of a rex command aimed at block. A block id given as the session scope
// is read as the block's session, so both name the block, and rex never falls back to another.
func scoped(command, block string) []string {
	return []string{command, "-s", block, "-b", block}
}

// failure is a result Conn found failed itself, with the reason as its error output, where
// the page reads why.
func failure(err error) run.Result {
	return run.Result{
		Stdout: "", Stderr: err.Error(), Code: codeNone, Err: err, Spawn: "", Killed: false,
		Signal: "", Overflowed: "", OutputLeftOpen: false,
	}
}

// answered is a result that succeeded with stdout.
func answered(stdout string) run.Result {
	return run.Result{
		Stdout: stdout, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

// ask runs one rex call, what, and reads its reply with parse. A call that fails is returned as
// it is; a reply parse refuses is a failure naming the call.
func ask[T any](
	ctx context.Context, rex Runner, what string, args []string, parse func([]byte) (T, error),
) (T, run.Result) {
	var zero T

	result := rex(ctx, args, "")
	if result.Err != nil {
		return zero, result
	}

	value, err := parse([]byte(result.Stdout))
	if err != nil {
		return zero, failure(fmt.Errorf("%s: %w", what, err))
	}

	return value, result
}

// encode is value as JSON. The values are structs of text and numbers, which always encode, so
// a failure is a bug.
func encode(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("rex: encoding %T: %v", value, err))
	}

	return string(data)
}

// blockSession is the session block is in, read right before each call that needs it, since
// a block can move between sessions.
func blockSession(ctx context.Context, rex Runner, block string) (string, run.Result) {
	args := []string{blockCommand, "inspect", "-s", block, block, jsonFlag}

	return ask(ctx, rex, "rex block inspect", args, ParseSessionID)
}

// pastePayload, pasteEvent and blockEvent are the argument of block.event for a paste, which
// Rex hands the block as a bracketed paste. Their fields are in the order Rex is sent them.
type pastePayload struct {
	Text string `json:"text"`
}

type pasteEvent struct {
	Type    string       `json:"type"`
	Payload pastePayload `json:"payload"`
}

type blockEvent struct {
	SessionID string     `json:"session_id"`
	BlockID   string     `json:"block_id"`
	Event     pasteEvent `json:"event"`
}

// paste pastes text into block. block.event takes the block's session, not the block alone.
func paste(ctx context.Context, rex Runner, block, text string) run.Result {
	if !utf8.ValidString(text) {
		return failure(ErrPasteNotText)
	}

	session, result := blockSession(ctx, rex, block)
	if result.Err != nil {
		return result
	}

	event := blockEvent{
		SessionID: session, BlockID: block,
		Event: pasteEvent{Type: "paste", Payload: pastePayload{Text: text}},
	}

	return rex(ctx, apiCall("block.event", encode(event)), "")
}

// formatArgs and blobArgs are the arguments of the format and blob_read block calls.
type formatArgs struct {
	Format   string `json:"format"`
	Trim     bool   `json:"trim"`
	MaxBytes int    `json:"max_bytes"`
}

type blobArgs struct {
	ID       int `json:"id"`
	Offset   int `json:"offset"`
	MaxBytes int `json:"max_bytes"`
}

// piece is one blob_read reply: some of the text, and whether it is the last.
type piece struct {
	data string
	eof  bool
}

// parsePiece is ParseBlob as one value.
func parsePiece(raw []byte) (piece, error) {
	data, eof, err := ParseBlob(raw)

	return piece{data: data, eof: eof}, err
}

// read is the last lines of block's screen. format makes the text and gives its id and length,
// asking for 1 byte of it, so a text that fits in that comes whole in the reply; any other is
// read from its end by blob_read.
func read(ctx context.Context, rex Runner, block string, lines int) run.Result {
	format := encode(formatArgs{Format: "text", Trim: true, MaxBytes: 1})

	result := rex(ctx, blockCall(block, "format", format), "")
	if result.Err != nil {
		return result
	}

	content, whole, err := ParseFormatWhole([]byte(result.Stdout))
	if err != nil {
		return failure(fmt.Errorf("rex block call format: %w", err))
	}

	if whole {
		return lastLines(content, false, lines)
	}

	identifier, total, err := ParseFormat([]byte(result.Stdout))
	if err != nil {
		return failure(fmt.Errorf("rex block call format: %w", err))
	}

	text, start, result := readEnd(ctx, rex, block, identifier, total)
	if result.Err != nil {
		return result
	}

	return lastLines(text, start > 0, lines)
}

// lastLines is the result of a read: the last lines of text, which is cut when it starts inside
// the block's text.
func lastLines(text string, cut bool, lines int) run.Result {
	kept, err := TailLines(text, cut, lines)
	if err != nil {
		return failure(err)
	}

	return answered(kept)
}

// readEnd reads the last maxReadBytes of the text identifier, total raw bytes long, and gives it
// with the offset it starts at. Each call goes on from where the last stopped, until eof, at
// most maxReadCalls times. Offsets count raw bytes, and a reply ends on a character, so its
// length in bytes is how far it went; only the first can start inside a character, where Rex
// gives one replacement character for each byte, and the start then steps on a byte.
func readEnd(
	ctx context.Context, rex Runner, block string, identifier, total int,
) (string, int, run.Result) {
	start := max(0, total-maxReadBytes)
	offset := start
	steps := 0

	var text strings.Builder

	for range maxReadCalls {
		argument := encode(blobArgs{ID: identifier, Offset: offset, MaxBytes: maxReadBytes})
		args := blockCall(block, "blob_read", argument)

		next, result := ask(ctx, rex, "rex block call blob_read", args, parsePiece)
		if result.Err != nil {
			return "", 0, result
		}

		insideCharacter := start > 0 && text.Len() == 0 && strings.HasPrefix(next.data, replacement)
		if insideCharacter && steps < utf8.UTFMax-1 {
			start++
			offset++
			steps++

			continue
		}

		text.WriteString(next.data)
		offset += len(next.data)

		if next.eof {
			return endOfText(text.String(), start, offset, total)
		}

		if next.data == "" {
			return "", 0, failure(fmt.Errorf("%w: a reply held no text", ErrShortRead))
		}
	}

	return "", 0, failure(ErrShortRead)
}

// endOfText is the text read once Rex says it is at the end, which must be where the text's
// length says.
func endOfText(text string, start, offset, total int) (string, int, run.Result) {
	if offset != total {
		err := shapeError("the text read ends at byte %d, and Rex said it holds %d", offset, total)

		return "", 0, failure(err)
	}

	return text, start, answered("")
}

// focusBlock is the argument of session.focus_block.
type focusBlock struct {
	SessionID string `json:"session_id"`
	BlockID   string `json:"block_id"`
}

// focus makes block the active tab in its Rex session and brings Rex to the front, and says
// the Rex session's name. It switches no app window to another session (session.select):
// Rex cannot say which of several windows the person is typing in. With no Rex app connected
// there is nothing to bring forward, and it says so.
func focus(
	ctx context.Context, rex Runner, front func(ctx context.Context) run.Result, block string,
) run.Result {
	args := apiCall("client.list")

	apps, result := ask(ctx, rex, "rex api call client.list", args, ParseAppClients)
	if result.Err != nil {
		return result
	}

	if apps == 0 {
		return failure(ErrNoApp)
	}

	session, result := blockSession(ctx, rex, block)
	if result.Err != nil {
		return result
	}

	argument := encode(focusBlock{SessionID: session, BlockID: block})

	result = rex(ctx, apiCall("session.focus_block", argument), "")
	if result.Err != nil {
		return result
	}

	result = front(ctx)
	if result.Err != nil {
		return result
	}

	return answered(sessionName(ctx, rex, session))
}

// sessionName is the label of the Rex session session, or its id when it has no label or
// session.list cannot say. The name only tells the person where to look, and the block is
// focused already, so a failed list does not fail the focus.
func sessionName(ctx context.Context, rex Runner, session string) string {
	sessions, err := listSessions(ctx, rex)
	if err != nil {
		return session
	}

	for _, each := range sessions {
		if each.ID == session && each.Label != "" {
			return each.Label
		}
	}

	return session
}

// bringForward brings the Rex app to the front. On macOS, open -b activates the app with that
// bundle id. It is called only once a Rex app on this machine is connected (ParseAppClients),
// so Rex is running here and open does not start it. Checked on this machine: open -b
// com.superlogical.rex exits 0 at once and adds no app client, session or window, and the
// end-to-end run saw the running Rex come to the front. macOS chooses which Rex window comes
// forward. ParseAppClients counts only an app on macOS, so focus fails before this anywhere
// else; the check keeps open from ever being run off macOS all the same.
func bringForward(ctx context.Context) run.Result {
	if runtime.GOOS != "darwin" {
		return answered("")
	}

	return run.Cmd(ctx, openProgram, []string{"-b", rexBundleID}, run.Opts{
		Dir: "", Timeout: rexTimeout, MaxOutputBytes: maxOutputBytes, Stdin: "", Env: nil,
	})
}

// reasonError is a rex call that failed, said as its reason (reasonOf) rather than in the words
// that name the command, with the call's own error inside it.
type reasonError struct {
	reason string
	err    error
}

func (e *reasonError) Error() string { return e.reason }

func (e *reasonError) Unwrap() error { return e.err }

// ListSessions is the Rex sessions, from session.list. A failure says why as an open's error
// does: the first line of what rex said, cut.
func ListSessions(ctx context.Context, rex Runner) ([]Session, error) {
	return listSessions(ctx, withoutAutostart(rex))
}

// listSessions is ListSessions over a rex already told not to start a server.
func listSessions(ctx context.Context, rex Runner) ([]Session, error) {
	args := apiCall("session.list")

	sessions, result := ask(ctx, rex, "rex api call session.list", args, ParseSessions)
	if result.Err != nil {
		return nil, &reasonError{reason: reasonOf(result), err: result.Err}
	}

	return sessions, nil
}

// Setting is where the settings one start read ask a new session to open: Placement is
// settings.PlaceConn or settings.PlaceSession, and Picked is the Rex session picked for
// settings.PlaceSession.
type Setting struct {
	Placement string
	Picked    string
}

// Opener opens a program and its arguments in a new window of a Rex session, in the Rex session
// setting says. It is termapp.Opener with the setting of the start that calls it.
type Opener func(
	ctx context.Context, setting Setting, name, dir string, args []string,
) termapp.Opened

// Open is an Opener through the rex program bin.
func Open(bin string) Opener {
	return OpenWith(Command(bin))
}

// OpenWith is Open over rex. rex run is given the program and its arguments as its own
// arguments, with no shell between, so they need no quoting. The window does not take the
// focus, and is labelled with the session's name made safe. A failed open says why, with the
// line to paste instead, and has no note: it opened nowhere.
//
// One open runs at a time through an Opener, from listing the Rex sessions to closing the new
// conn session's empty tab. Two opens at once would otherwise both find no conn session and each
// make one. Whether an open makes it is known only once the list is read, so every open waits
// its turn: at most openWaitTimeout, and no longer than its request lasts. One that gives up
// started nothing, and says so with the line to paste (ErrOpenBusy).
func OpenWith(rex Runner) Opener {
	rex = withoutAutostart(rex)

	turn := make(chan struct{}, 1)

	return func(
		ctx context.Context, setting Setting, name, dir string, args []string,
	) termapp.Opened {
		if len(args) == 0 {
			panic("rex.Open: no program to run")
		}

		waiting, cancel := context.WithTimeout(ctx, openWaitTimeout)
		defer cancel()

		select {
		case turn <- struct{}{}:
		case <-waiting.Done():
			return failedOpen(failure(ErrOpenBusy), dir, args)
		}

		defer func() { <-turn }()

		return openIn(ctx, rex, setting, name, dir, args)
	}
}

// openIn opens args in the Rex session setting says, making the conn session first when it must.
func openIn(
	ctx context.Context, rex Runner, setting Setting, name, dir string, args []string,
) termapp.Opened {
	where, tab, result := placeSession(ctx, rex, setting)
	if result.Err != nil {
		return failedOpen(result, dir, args)
	}

	runArgs := append([]string{
		"run", "-s", where.SessionID, "--focus=false", "--cwd", dir,
		"--label", sessionarg.SafeName(name, ""), jsonFlag, "--",
	}, args...)

	// rex run exiting 0 has opened the window and started the program, whatever it printed: its
	// reply is not read, so a reply Conn does not understand never offers a line that would
	// start the same program a second time. The new conn session's empty tab is closed either
	// way: a later open finds the session and makes no other, so the tab would otherwise stay.
	result = rex(ctx, runArgs, "")

	tabLeft := ""
	if where.Create {
		tabLeft = closeTab(ctx, rex, tab)
	}

	if result.Err != nil {
		return failedOpen(result, dir, args)
	}

	note := joinNotes(where.Note, tabLeft)

	return termapp.Opened{OK: true, Error: "", ManualCommand: "", Note: note}
}

// newTab is the empty tab rex new made the conn session with, or why its reply named none.
type newTab struct {
	block string
	err   error
}

// created is rex new's reply: the session, and the tab it was made with.
type created struct {
	session string
	tab     newTab
}

// parseCreated reads rex new's reply. A reply without a tab still made the session.
func parseCreated(raw []byte) (created, error) {
	session, err := ParseSessionID(raw)
	if err != nil {
		return created{session: "", tab: newTab{block: "", err: nil}}, err
	}

	block, err := ParseNewTab(raw)
	if err != nil {
		err = fmt.Errorf("rex new: %w", err)
	}

	return created{session: session, tab: newTab{block: block, err: err}}, nil
}

// placeSession is where a new session opens, with the conn session made first when it must be,
// and the empty tab that made it.
func placeSession(
	ctx context.Context, rex Runner, setting Setting,
) (Placement, newTab, run.Result) {
	none := newTab{block: "", err: nil}

	args := apiCall("session.list")

	sessions, result := ask(ctx, rex, "rex api call session.list", args, ParseSessions)
	if result.Err != nil {
		return Placement{SessionID: "", Create: false, Note: ""}, none, result
	}

	where := Place(setting.Placement, setting.Picked, sessions)
	if !where.Create {
		return where, none, result
	}

	made, result := ask(ctx, rex, "rex new", []string{"new", ConnLabel, jsonFlag}, parseCreated)
	where.SessionID = made.session

	return where, made.tab, result
}

// closeTab closes the empty tab a new conn session was made with, once the session's own window
// is open beside it, and closes no other block. It is "" when the tab closed, else the note
// saying the tab stays: the session opened all the same.
func closeTab(ctx context.Context, rex Runner, tab newTab) string {
	if tab.err != nil {
		return tabNote + firstLine(tab.err.Error())
	}

	result := closeBlock(ctx, rex, tab.block)
	if result.Err != nil {
		return tabNote + reasonOf(result)
	}

	return ""
}

// joinNotes is both notes, either of which may be empty.
func joinNotes(first, second string) string {
	if first == "" || second == "" {
		return first + second
	}

	return first + "; " + second
}

// reasonOf is why a rex call failed: the first line of what it said, cut.
func reasonOf(result run.Result) string {
	why := js.Trim(result.Stderr)
	if why == "" {
		why = js.Trim(result.Err.Error())
	}

	return firstLine(why)
}

// firstLine is the first line of text, cut to maxErrorUnits.
func firstLine(text string) string {
	line, _, _ := strings.Cut(js.Trim(text), "\n")

	return js.Cut(line, maxErrorUnits)
}

// failedOpen is the outcome of an open that failed: the first line of why, and the line to
// paste instead, unless it holds a byte other than printable ASCII (argv.PastableLine).
func failedOpen(result run.Result, dir string, args []string) termapp.Opened {
	why := reasonOf(result)

	line := argv.ShellLine([]string{"cd", dir}) + " && " + argv.ShellLine(args)
	if !argv.PastableLine(line) {
		return termapp.Opened{OK: false, Error: why + noLine, ManualCommand: "", Note: ""}
	}

	return termapp.Opened{OK: false, Error: why, ManualCommand: line, Note: ""}
}
