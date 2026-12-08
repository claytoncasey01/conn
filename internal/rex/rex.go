package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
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
	// rex stops a call after its own 10 s timeout; this exceeds it so rex's own error comes back.
	rexTimeout = 15 * time.Second

	maxOutputBytes = 1 << 20
	maxReadBytes   = 16 << 10

	// Rex counts max_bytes on the JSON text, where one raw byte can take six (\u001b).
	maxEscapedBytes = 6

	// A reply ends on a character, so it can stop up to UTFMax-1 bytes short.
	minReplyBytes = maxReadBytes/maxEscapedBytes - (utf8.UTFMax - 1)

	tailReplies     = (maxReadBytes + minReplyBytes - 1) / minReplyBytes
	maxReadCalls    = tailReplies + utf8.UTFMax - 1
	maxErrorUnits   = 200
	codeNone        = -1
	maxOpenCalls    = 4
	openWaitTimeout = maxOpenCalls * rexTimeout
	rexBundleID     = "com.superlogical.rex"
	openProgram     = "/usr/bin/open"

	// Rex gives one of these for each byte of a character a read starts inside.
	replacement = string(utf8.RuneError)

	blockCommand = "block"
	jsonFlag     = "--json"
	noAutostart  = "--autostart=false"
	tabNote      = "the new Rex session conn keeps an empty tab, which Conn could not close: "
	noLine       = "; the folder or the command holds a character other than printable ASCII, so " +
		"there is no command to paste"
)

// ErrShortRead is that a read of the screen did not reach the end of the text.
var ErrShortRead = errors.New("the screen read from Rex did not reach its end")

// ErrNoApp is that no Rex app is connected, so nothing can be brought to the front.
var ErrNoApp = errors.New("the Rex app is not running")

// ErrPasteNotText is that the text to paste is not valid UTF-8, which JSON would change.
var ErrPasteNotText = errors.New("the text to paste is not valid UTF-8 text")

// ErrOpenBusy is that an open gave up waiting for another open in Rex.
var ErrOpenBusy = errors.New("another session was still opening in Rex")

// ErrNotBlock is that a terminal does not name a Rex block.
var ErrNotBlock = errors.New("the terminal is not a Rex block")

// Runner runs rex with args, and stdin as its input.
type Runner func(ctx context.Context, args []string, stdin string) run.Result

// Command runs the rex program, each call bounded in time and output.
func Command(program Program) Runner {
	return func(ctx context.Context, args []string, stdin string) run.Result {
		bin, err := locate(program, exec.LookPath, isExecutable)
		if err != nil {
			return failure(err)
		}

		return run.Cmd(ctx, bin, args, run.Opts{
			Dir: "", Timeout: rexTimeout, MaxOutputBytes: maxOutputBytes, Stdin: stdin, Env: nil,
		})
	}
}

func withoutAutostart(rex Runner) Runner {
	return func(ctx context.Context, args []string, stdin string) run.Result {
		return rex(ctx, append([]string{noAutostart}, args...), stdin)
	}
}

// Ops are what Conn does with a session's terminal in Rex, through the rex program.
func Ops(program Program) termapp.Ops { return OpsWith(Command(program), bringForward) }

// OpsWith is Ops over rex, with front as the way the Rex app is brought to the front.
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
		Close: func(ctx context.Context, at termapp.Terminal) run.Result {
			return onBlock(at, func(block string) run.Result {
				return closeBlock(ctx, rex, block)
			})
		},
		Status: func(ctx context.Context, at termapp.Terminal) (*termapp.Status, error) {
			return programStatus(ctx, rex, at)
		},
	}
}

func programStatus(
	ctx context.Context, rex Runner, terminal termapp.Terminal,
) (*termapp.Status, error) {
	err := checkID(terminal.Pane, termapp.RexBlockPrefix)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrNotBlock, terminal.Pane)
	}

	args := blockCall(terminal.Pane, "program_status", "{}")
	found, result := ask(ctx, rex, "rex block call program_status", args, parseStatus)

	return found, result.Err
}

func closeBlock(ctx context.Context, rex Runner, block string) run.Result {
	return rex(ctx, []string{blockCommand, "close", "-s", block, block}, "")
}

func onBlock(terminal termapp.Terminal, action func(block string) run.Result) run.Result {
	err := checkID(terminal.Pane, termapp.RexBlockPrefix)
	if err != nil {
		return failure(fmt.Errorf("%w: %q", ErrNotBlock, terminal.Pane))
	}

	return action(terminal.Pane)
}

func apiCall(method string, argument ...string) []string {
	return append([]string{"api", "call", method}, argument...)
}

func blockCall(block, method, argument string) []string {
	return []string{blockCommand, "call", "-s", block, method, "-b", block, argument}
}

// A block id as the session scope means the block's session, so rex never falls back.
func scoped(command, block string) []string {
	return []string{command, "-s", block, "-b", block}
}

func failure(err error) run.Result {
	return run.Result{
		Stdout: "", Stderr: err.Error(), Code: codeNone, Err: err, Spawn: "", Killed: false,
		Signal: "", Overflowed: "", OutputLeftOpen: false,
	}
}

func answered(stdout string) run.Result {
	return run.Result{
		Stdout: stdout, Stderr: "", Code: 0, Err: nil, Spawn: "", Killed: false, Signal: "",
		Overflowed: "", OutputLeftOpen: false,
	}
}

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

func encode(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("rex: encoding %T: %v", value, err))
	}

	return string(data)
}

func blockSession(ctx context.Context, rex Runner, block string) (string, run.Result) {
	args := []string{blockCommand, "inspect", "-s", block, block, jsonFlag}

	return ask(ctx, rex, "rex block inspect", args, ParseSessionID)
}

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

type piece struct {
	data string
	eof  bool
}

func parsePiece(raw []byte) (piece, error) {
	data, eof, err := ParseBlob(raw)

	return piece{data: data, eof: eof}, err
}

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

func lastLines(text string, cut bool, lines int) run.Result {
	kept, err := TailLines(text, cut, lines)
	if err != nil {
		return failure(err)
	}

	return answered(kept)
}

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

func endOfText(text string, start, offset, total int) (string, int, run.Result) {
	if offset != total {
		err := shapeError("the text read ends at byte %d, and Rex said it holds %d", offset, total)

		return "", 0, failure(err)
	}

	return text, start, answered("")
}

type focusBlock struct {
	SessionID string `json:"session_id"`
	BlockID   string `json:"block_id"`
}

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

func bringForward(ctx context.Context) run.Result {
	if runtime.GOOS != "darwin" {
		return answered("")
	}

	return run.Cmd(ctx, openProgram, []string{"-b", rexBundleID}, run.Opts{
		Dir: "", Timeout: rexTimeout, MaxOutputBytes: maxOutputBytes, Stdin: "", Env: nil,
	})
}

type reasonError struct {
	reason string
	err    error
}

func (e *reasonError) Error() string { return e.reason }

func (e *reasonError) Unwrap() error { return e.err }

// ListSessions is the Rex sessions, from session.list.
func ListSessions(ctx context.Context, rex Runner) ([]Session, error) {
	return listSessions(ctx, withoutAutostart(rex))
}

func listSessions(ctx context.Context, rex Runner) ([]Session, error) {
	args := apiCall("session.list")

	sessions, result := ask(ctx, rex, "rex api call session.list", args, ParseSessions)
	if result.Err != nil {
		return nil, &reasonError{reason: reasonOf(result), err: result.Err}
	}

	return sessions, nil
}

// Setting is where a new session opens: a settings placement, and the Rex session picked.
type Setting struct {
	Placement string
	Picked    string
}

// Opener opens a program and its arguments in a new window of the Rex session setting says.
type Opener func(
	ctx context.Context, setting Setting, name, dir string, args []string,
) termapp.Opened

// Open is an Opener through the rex program.
func Open(program Program) Opener {
	return OpenWith(Command(program))
}

// OpenWith is Open over rex, one open at a time so two never both make the conn session.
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

	// The reply is unread: a misread one must not offer a line that runs the program twice.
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

type newTab struct {
	block string
	err   error
}

type created struct {
	session string
	tab     newTab
}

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

func joinNotes(first, second string) string {
	if first == "" || second == "" {
		return first + second
	}

	return first + "; " + second
}

func reasonOf(result run.Result) string {
	why := js.Trim(result.Stderr)
	if why == "" {
		why = js.Trim(result.Err.Error())
	}

	return firstLine(why)
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(js.Trim(text), "\n")

	return js.Cut(line, maxErrorUnits)
}

func failedOpen(result run.Result, dir string, args []string) termapp.Opened {
	why := reasonOf(result)

	line := argv.ShellLine([]string{"cd", dir}) + " && " + argv.ShellLine(args)
	if !argv.PastableLine(line) {
		return termapp.Opened{OK: false, Error: why + noLine, ManualCommand: "", Note: ""}
	}

	return termapp.Opened{OK: false, Error: why, ManualCommand: line, Note: ""}
}
