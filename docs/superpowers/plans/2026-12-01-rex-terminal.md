# Rex as a terminal app beside cmux: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use
> checkbox (`- [ ]`) syntax for tracking.

**Goal:** Conn opens, replies to, answers, reads, focuses and closes Claude sessions in Rex as it
does in cmux, with a setting that picks the app and, for Rex, where new sessions go.

**Architecture:**
- A session's terminal becomes plain data: `termapp.Terminal{App, Group, Pane}`.
- A table of detection rules finds which app a session runs in, from its environment and its
  ancestor processes.
- Each app supplies one `termapp.Ops` value (seven function fields) and one `termapp.Opener`, and
  the code picks them by `Terminal.App`.
- `internal/cmux` and a new `internal/rex` build the calls. Rex is driven only through the `rex`
  CLI.

**Tech stack:** Go (gofumpt, golangci-lint with every linter on), Svelte and TypeScript with Bun.

**Spec:** `docs/superpowers/specs/2026-12-01-rex-terminal-design.md`. Read it first: the facts
marked *Checked* there are the ground truth for every Rex call below.

**Ships as four PRs, in this order:**

| PR | Tasks | What it does |
|---|---|---|
| A | 1 | Hosted sessions stop inheriting Rex's variables |
| B | 2 | Moves the shared session names out of `internal/cmux` |
| C | 3–5 | The terminal layer, cmux only, with no change in behaviour |
| D | 6–12 | Rex |

Each PR is a branch off `main`, opened when its tasks are done, after `make check` and
`make test` pass and `make lint` reports 0 issues.

## Global constraints

- AGENTS.md applies throughout:
  - at most 60 lines per function and 100 columns per line;
  - a named constant for every limit;
  - no `//nolint`;
  - tests are tables run with `t.Parallel()`;
  - `wantErr` is `nil` or a sentinel;
  - fixtures go in `testdata/`, and goldens are rewritten with `CONN_UPDATE_GOLDEN=1`;
  - every exported name and package has a doc comment.
- **Every limit a Rex call needs is named in `internal/rex`:**
  - `rexTimeout = 10 * time.Second`
  - `maxOutputBytes = 1 << 20`
  - `maxReadBytes = 16 << 10`
  - `maxReadCalls = 8`
  - `maxSessions = 256`
  - `maxLabelUnits = 64` (the same as `nameCap` today)
- **Every Rex call names its block explicitly** (`-s B -b B`, or the ids in the JSON). It never
  relies on `REX_BLOCK` in Conn's own environment.
- **Rex API calls that take a `session_id`** (`block.event`, `session.focus_block`) get the real
  `session:` id, read with `rex block inspect -s B B --json` right before the call.
- **The settings stay compatible:** `sessions.where` keeps `inside | terminal | command`. The new
  keys are `terminalApp` (`cmux` | `rex`, default `cmux`), `rexPlacement` (`conn` | `session`,
  default `conn`) and `rexSession` (a Rex session id, default `""`).
- **No setting names a program.** The binaries come from `CONN_CMUX` and `CONN_REX` (default
  `rex`).
- **The page contract changes in the same PR as the server:** the routes, the JSON, the error
  texts the page tests assert on, and `testdata/answers/`.
- Commit subjects say what changes, in plain English. Nothing names an organization.

## Review focus

1. **A Rex read whose last `blob_read` doesn't reach `eof` within `maxReadCalls`.** Expected: the
   read fails and nothing is sent. Pinned in Task 7 (`TestReadFailsShortOfTheEnd`).
2. **A screen tail that starts mid-character, or mid-line.** Expected: the cut first line is
   dropped, and the rest is valid UTF-8 or the read fails. Pinned in Task 6
   (`TestTailLines`).
3. **A process with both a cmux and a Rex ancestor,** such as cmux started from a Rex pane.
   Expected: the nearer ancestor decides. Pinned in Task 4 (`TestTerminalOf`).
4. **A typed answer that starts with `-`,** such as a choice typed as `-1`. Expected: Rex receives
   it as text, never as a flag. Pinned in Task 7 (`TestTypeSendsTextOnStdin`).
5. **The picked Rex session is gone, or `session.list` can't be read.** Expected: open in `conn`
   with a note, or fail with the reason and a line to paste. Never panic. Pinned in Task 6
   (`TestPlace`) and Task 9.

---

## PR A

### Task 1: Hosted sessions drop Rex's variables

**Files:**
- Modify: `internal/pty/env.go`: `deniedPrefixes()` and its doc comment, which lists each prefix
  and why.
- Test: `internal/pty/env_test.go`, `TestChildEnv`.
- Modify: `SECURITY.md`, wherever it lists the variables a hosted session drops (grep `CMUX_`).

**Interfaces:** none.

- [ ] **Step 1: Add the failing row to `TestChildEnv`.**

```go
{
	"Rex's variables go",
	[]string{"REX_BLOCK=block:1", "REX_SERVER=unix:///s", "REX_=", "H=8"},
	[]string{"H=8", "TERM=xterm-256color", "COLORTERM=truecolor"},
},
```

- [ ] **Step 2: Run it and check it fails.** `go test ./internal/pty/ -run TestChildEnv` should
  FAIL, because the `REX_` entries are kept.
- [ ] **Step 3: Add `"REX_"` after `"CMUX_"` in `deniedPrefixes()`.** Say why in the comment: a
  hosted session must never look like, or be able to drive, a Rex pane.
- [ ] **Step 4: Run it and check it passes.** Then run `make check`, `make test` and `make lint`.
- [ ] **Step 5: Commit** "Keep Rex's variables out of the sessions Conn hosts". Open PR A.

---

## PR B

### Task 2: Move the session names to `internal/sessionarg`

These are about Claude sessions, not cmux, and later `internal/rex` must not import
`internal/cmux`.

**Files:**
- Create: `internal/sessionarg/sessionarg.go`, holding `sessionID`, `unsafe`, `dashes`, `nameCap`,
  `idShown` and these functions, moved from `internal/cmux/cmux.go`.
- Create: `internal/sessionarg/sessionarg_test.go`, holding `TestResumeCommand`, moved from
  `internal/cmux/cmux_test.go`.
- Modify every user, as found with
  `grep -rn "cmux\.\(IsSessionID\|WorkspaceName\|ResumeArgs\|ResumeCommand\|ErrNotSessionID\)" internal`:
  - `internal/historyapi/api.go` and `launchresume.go`;
  - `internal/hosted/hosted.go` and `recorder.go`;
  - `internal/newsession/request.go` and `request_test.go`;
  - `internal/reviews/launchresume.go`;
  - `internal/app/lifecycle_test.go`;
  - the doc comments that name `cmux.WorkspaceName`.

**Interfaces (produced):**
- `sessionarg.IsSessionID(s string) bool`
- `sessionarg.SafeName(name, sessionID string) string` (renamed from `WorkspaceName`, because it
  also names Rex windows)
- `sessionarg.ResumeArgs(sessionID string, name *string) ([]string, error)`
- `sessionarg.ResumeCommand(args []string) string`
- `sessionarg.ErrNotSessionID`

- [ ] **Step 1: Move the code and the test.** The package doc reads: *Package sessionarg is how a
  Claude session is named on a command line: its id, a name made safe, and the arguments that
  resume it.*
- [ ] **Step 2: Update every user.** Afterwards, `grep -rn "cmux\.\(IsSessionID\|WorkspaceName\|ResumeArgs\|ResumeCommand\|ErrNotSessionID\)" internal`
  should print nothing.
- [ ] **Step 3: Run `make check`, `make test` and `make lint`.** All pass with no test changed
  except for the import and the rename.
- [ ] **Step 4: Commit** "Move the Claude session names out of the cmux package". Open PR B.

---

## PR C: the terminal layer, cmux only

### Task 3: `internal/termapp`, the shared data, with cmux's ops and opener on it

**Files:**
- Create: `internal/termapp/termapp.go`.
- Modify: `internal/cmux/cmux.go`. `Open` takes the program and its arguments as a list, and a
  new `Ops(bin string) termapp.Ops` takes over the calls `internal/sessions` makes today.
- Test: `internal/cmux/cmux_test.go` and `paste_test.go` move to the new signatures.
- Create: `internal/cmux/ops_test.go`.

**Interfaces (produced):**

```go
// App is a terminal app a session can run in.
type App string

const (
	Cmux App = "cmux"
	Rex  App = "rex"
)

// Name is how texts name the app: "cmux", "Rex".
func (a App) Name() string

// Terminal is the exact terminal a session runs in. cmux: Group is the workspace and Pane the
// surface. Rex: both are the block.
type Terminal struct {
	App   App
	Group string
	Pane  string
}

// Ops are what Conn does with a session's terminal in one app. Read's Stdout is the last lines
// of the screen joined by "\n", as `cmux read-screen` gives them.
type Ops struct {
	Paste func(ctx context.Context, at Terminal, text string) run.Result
	Type  func(ctx context.Context, at Terminal, text string) run.Result
	Enter func(ctx context.Context, at Terminal) run.Result
	Read  func(ctx context.Context, at Terminal, lines int) run.Result
	Focus func(ctx context.Context, at Terminal) run.Result
	Close func(ctx context.Context, at Terminal) run.Result
}

// Apps holds each app's ops. Of panics on an App no rule produces: that is a program bug.
type Apps struct {
	Cmux Ops
	Rex  Ops
}

func (a Apps) Of(app App) Ops

// Opened is how opening a session in an app went (moved from cmux.Opened). Note is set when
// it opened somewhere other than asked (Task 10).
type Opened struct {
	OK            bool
	Error         string
	ManualCommand string
	Note          string
}

// Opener opens a program and its arguments in a new terminal of one app.
type Opener func(ctx context.Context, name, dir string, args []string) Opened
```

- `cmux.Open(bin string) termapp.Opener`: shell-quotes `args` with `argv.ShellLine` inside, and
  keeps today's printable-ASCII refusal and line to paste.
- `cmux.Ops(bin string) termapp.Ops`: the same argv as today.
  - Paste: `send --workspace G --surface P --paste -- text`.
  - Type: `send … -- text`.
  - Enter: `send-key … enter`.
  - Read: `read-screen --workspace G --surface P --lines N`.
  - Focus: `workspace select G`.
  - Close: `workspace close G --force`.
  - Each call uses `run.Cmd` with today's `cmuxTimeout` (10 s) and `cmuxBytes` (1 MiB), which
    move here from `internal/sessions/machine.go`.

`Ops` gets a fake runner by a field-free route: `cmux.OpsWith(call func(ctx context.Context, args []string) run.Result) termapp.Ops`.
`Ops(bin)` calls it with the real runner, and tests call it with a recording fake.

- [ ] **Step 1: Write `TestOpsArgv`.** It's a table with one row per op. Each row calls the op
  through `cmux.OpsWith(recorder)` and asserts the exact argv, for example:
  - Paste of `"hi"` at `{Cmux,"W","S"}` gives
    `[]string{"send","--workspace","W","--surface","S","--paste","--","hi"}`;
  - Focus gives `[]string{"workspace","select","W"}`.
- [ ] **Step 2: Run `go test ./internal/cmux/`.** It FAILS to compile, because `OpsWith` doesn't
  exist yet.
- [ ] **Step 3: Implement `termapp` and the cmux changes.** Move `cmux.Opened` to
  `termapp.Opened` and change the `Open` signature. Update the cmux tests: the open tests pass an
  argv list where they passed a line.
- [ ] **Step 4: Run `go test ./internal/cmux/ ./internal/termapp/`.** It should PASS.
- [ ] **Step 5: Commit** "Give cmux's calls a shared shape a second terminal app can fill".

### Task 4: Sessions find and use a terminal by app

**Files:**
- Modify: `internal/sessions/session.go`:
  - `Target` becomes `termapp.Terminal`;
  - the `cmux *Target` field becomes `terminal *termapp.Terminal`;
  - `cmuxTarget` becomes `terminalOf`, `underCmux` becomes `nearestApp`, and `cmuxOf` becomes
    `terminalOf` on the store.
- Modify: `internal/sessions/store.go`, where `Deps.Cmux` becomes `Deps.Terminals termapp.Apps`.
- Modify: `internal/sessions/actions.go`, `answer.go`, `asks.go`, `loopactions.go` and
  `hostedactions.go`:
  - every `deps.Cmux(ctx, …)` becomes `deps.Terminals.Of(t.App).<Op>(ctx, t, …)`;
  - `where()` and `readScreenArgs()` are deleted;
  - `cmuxError` becomes `appError` (the same text rule);
  - each refusal text names `t.App.Name()`, which for cmux reads exactly as today;
  - `sharesWorkspace` compares `App` and `Group`.
- Modify: `internal/sessions/machine.go`, removing `Cmux()`.
- Modify: `internal/app/sessions.go`, setting `Terminals: termapp.Apps{Cmux: cmux.Ops(cfg.CmuxBin), Rex: termapp.Ops{}}`.
  Rex's ops are filled in Task 9. Until then no rule produces `Rex`.
- Tests: `internal/sessions/*_test.go`. Their argv-level cmux fakes become `termapp.Ops` fakes
  built with `cmux.OpsWith(fake)`, so the recorded argv assertions keep working unchanged.

**Interfaces:**
- Consumes `termapp.*` and `cmux.OpsWith` (Task 3).
- Produces the detection table in `internal/sessions/session.go`:

```go
// terminalRule is how one app's terminal is recognised.
type terminalRule struct {
	app       termapp.App
	ancestor  string         // the app's executable path ends with this
	groupName string         // the environment entry holding Group
	paneName  string         // the environment entry holding Pane
	id        *regexp.Regexp // both values must match it whole
}

func terminalRules() []terminalRule // PR C: the cmux row only. Task 8 adds Rex.
```

- [ ] **Step 1: Write `TestTerminalOf` in `internal/sessions/session_internal_test.go`.** It's a
  table over `(environment, process chain) → (*termapp.Terminal, found)`. Rows:
  - cmux ids, with cmux as an ancestor → `{Cmux, W, S}`;
  - cmux ids, with no cmux ancestor → nil;
  - an ancestor, but no ids → nil;
  - ids that don't match the pattern → nil;
  - a hosted parent, which stops the walk → nil;
  - a cycle in the process chain → nil.
- [ ] **Step 2: Run `go test ./internal/sessions/ -run TestTerminalOf`.** It FAILS to compile.
- [ ] **Step 3: Implement.** `nearestApp` walks the chain once, under today's cycle guard, and
  returns the first row whose `ancestor` matches. `terminalOf` then needs that row's two
  environment entries.
- [ ] **Step 4: Run `go test -race ./internal/sessions/`.** Every existing test passes unchanged
  apart from how its fakes are built.
- [ ] **Step 5: Commit** "Find a session's terminal by app, from a table of rules".

### Task 5: Launch opens through the app's opener

**Files:**
- Modify: `internal/launch/launch.go`:
  - `Deps.Cmux cmux.Opener` becomes `Deps.Openers map[termapp.App]termapp.Opener` (a lookup
    keyed by app);
  - `placeCmux` and `triedCmux` become a table, `places(app) (place, tried string)`:
    - cmux: `"in a new cmux workspace"`, `"a cmux workspace"`;
    - Rex: `"in a new Rex window"`, `"a Rex window"`.
- `startInTerminal` uses `termapp.Cmux` until Task 9 adds the setting.
- Modify: `internal/app/sessionstart.go`, `internal/app/hostedlife.go:407`,
  `internal/myprs/cmuxopener_test.go`, `internal/reviews/cmuxopener_test.go`, and the tests that
  build `cmux.Opened` (myprs, reviews, launch). They now build `termapp.Opened`.

**Interfaces:**
- Consumes `termapp.Opener` and `termapp.Opened`.
- Produces `launch.Deps.Openers`.

- [ ] **Step 1: Change `launch_test.go`'s terminal rows** to build `Deps.Openers` and assert that
  the opener gets `spec.Argv` unchanged as `args`.
- [ ] **Step 2: Run `go test ./internal/launch/`.** It FAILS.
- [ ] **Step 3: Implement.** Then update the wiring and the test helpers.
- [ ] **Step 4: Run `make check`, `make test` and `make lint`.** All pass.
- [ ] **Step 5: Commit** "Open sessions through the terminal app's opener". Open PR C, which
  makes no change in behaviour.

---

## PR D: Rex

### Task 6: `internal/rex`, the pure parts

**Files:**
- Create: `internal/rex/parse.go`, with the reply readers and the deciding functions.
- Create: `internal/rex/parse_test.go`.
- Create fixtures under `internal/rex/testdata/`, captured from a real Rex
  (`rex 0.1.0-preview` or later):
  - `format.json`;
  - `blob_read_mid.json` and `blob_read_eof.json`;
  - `session_list.json`;
  - `client_list.json`;
  - `block_inspect.json`;
  - `run.json`.

**Interfaces (produced):**

```go
// Formatted is format's reply: Total is the text's length in raw bytes.
func ParseFormat(raw []byte) (id int, total int, err error)
// Chunk is blob_read's reply.
func ParseBlob(raw []byte) (data string, eof bool, err error)
// TailLines drops everything up to the first newline (a possibly cut line), keeps the last
// lines, and fails with ErrNotText when the rest is not valid UTF-8.
func TailLines(data string, lines int) (string, error)
// Session is one Rex session from session.list.
type Session struct{ ID, Label string }
func ParseSessions(raw []byte) ([]Session, error) // at most maxSessions, else ErrTooMany
func ParseAppClients(raw []byte) (int, error)     // connected clients with info.kind "app"
func ParseBlockSession(raw []byte) (string, error) // block inspect's session_id
func ParseRun(raw []byte) (block string, err error) // rex run --json's block_ids[0]

// Placement is where a new session opens.
type Placement struct {
	SessionID string // "" when the conn session must be created
	Create    bool   // create the session labelled ConnLabel first
	Note      string // why it is not where the setting asked, "" when it is
}
const ConnLabel = "conn"
func Place(placement, picked string, sessions []Session) Placement

var ErrShape, ErrNotText, ErrTooMany = errors.New(…)
```

- [ ] **Step 1: Write the tables.**
  - `TestParse*`: every fixture reads correctly. Missing fields, wrong types, or a `session_id`
    without the `session:` prefix give `ErrShape`. A block id without the `block:` prefix gives
    `ErrShape`.
  - `TestTailLines`:
    - `"ne 9\nline 10\nline 11\n"` with 1 line gives `"line 11"`;
    - a first line cut inside `é` (`"\xa9\nok\n"`) gives `"ok"`;
    - `"\nx\xff\n"` gives `ErrNotText`;
    - fewer lines than asked gives all of them.
  - `TestPlace`:
    - `conn` with a `conn` session gives that id and no note;
    - `conn` with none gives `Create: true`;
    - `session` with the picked id present gives that id;
    - `session` with the picked id gone gives the `conn` session or `Create`, with the note
      `"opened in the Rex session conn: the Rex session you picked is gone"`;
    - `session` with `picked == ""` gives `conn` and that same note.
- [ ] **Step 2: Run `go test ./internal/rex/`.** It FAILS to compile.
- [ ] **Step 3: Implement**, reading JSON through `internal/js` as the other packages do.
- [ ] **Step 4: Run `go test ./internal/rex/`.** It PASSES.
- [ ] **Step 5: Commit** "Read Rex's replies and decide where a new session goes".

### Task 7: `internal/rex`, the calls

**Files:**
- Create: `internal/rex/rex.go`, with `OpsWith`, `Ops`, `OpenWith` and `Open`.
- Test: `internal/rex/rex_test.go`, using a scripted fake runner that answers each argv from
  `testdata/`.

**Interfaces:**
- Consumes Task 6, and `termapp.*` (Task 3).
- Produces:

```go
// Runner runs rex with args and stdin.
type Runner func(ctx context.Context, args []string, stdin string) run.Result
func OpsWith(rex Runner) termapp.Ops
func Ops(bin string) termapp.Ops // OpsWith(run.Cmd with rexTimeout, maxOutputBytes, Env: nil)
func OpenWith(rex Runner, placement func() (string, string)) termapp.Opener
func Open(bin string, placement func() (place, picked string)) termapp.Opener
func ListSessions(ctx context.Context, rex Runner) ([]Session, error) // for Task 11
```

**The argv for each op** (`B` is `Terminal.Pane`):
- **Type:** `send -s B -b B` with the text on **stdin**, so text starting with `-` is never read
  as a flag.
- **Enter:** `send-key -s B -b B enter`.
- **Paste:** `block inspect -s B B --json`, then
  `api call block.event {"session_id":S,"block_id":B,"event":{"type":"paste","payload":{"text":…}}}`.
  Build the JSON with `encoding/json`, never by concatenation.
- **Read:**
  1. `block call -s B format -b B {"format":"text","trim":true,"max_bytes":1}`;
  2. then `block call -s B blob_read -b B {"id":…,"offset":…,"max_bytes":maxReadBytes}`, starting at
     `max(0, total-maxReadBytes)` and advancing by the raw bytes received, until `eof`, at most
     `maxReadCalls` times;
  3. then `TailLines`.

  Not reaching `eof` gives a `run.Result` with `Err` set to `ErrShortRead`.
- **Focus:**
  1. `api call client.list`. With `ParseAppClients` giving 0, return
     `Err: ErrNoApp` ("the Rex app is not running") and focus nothing.
  2. `block inspect` for S.
  3. `api call session.focus_block {"session_id":S,"block_id":B}`.
  4. Bring Rex to the front (Step 3b).

  No app window is ever switched to another session (`session.select` is never called).
- **Close:** `block close -s B B`.
- **Open:**
  1. `api call session.list`, then `Place(...)`;
  2. if `Create`, run `new conn --json`;
  3. then `run -s S --focus=false --cwd DIR --label SafeName(name) --json -- args...`.

  On any failure, `Opened.Error` is the first line of stderr, cut to 200 units as `appError` cuts
  it. `ManualCommand` is `cd DIR && <argv.ShellLine(args)>` when `argv.PastableLine` allows it.
  `Opened.Note` is `Place`'s note.

- [ ] **Step 1: Write the tests.**
  - `TestOpsArgv`: the exact argv for each op, against the fake.
  - `TestTypeSendsTextOnStdin`: `"-1"` arrives as stdin, and no argument is `"-1"`.
  - `TestReadReachesTheEnd`: a `blob_read_mid` then a `blob_read_eof` give the last N lines.
  - `TestReadFailsShortOfTheEnd`: `maxReadCalls` mid replies give `ErrShortRead`.
  - `TestPasteJSONIsEncoded`: text holding `"` and `\n` arrives intact once the call's JSON
    argument is decoded.
  - `TestOpenPlaces`: `Place`'s outcomes give the right `-s`, or `new conn` first, and carry the
    note.
  - `TestOpenFailureOffersALine`.
  - `TestFocus`: 0 app clients gives `ErrNoApp` with no further call; 1 or 2 clients give
    `focus_block` on the inspected session; no argv ever holds `session.select`.
- [ ] **Step 2: Run `go test ./internal/rex/`.** It FAILS.
- [ ] **Step 3a: Implement the ops and the opener.**
- [ ] **Step 3b: Bring Rex to the front.** Find a command that brings the Rex app forward on
  macOS, and check it on this machine. Try `open -b <bundle id>`, with the bundle id from
  `osascript -e 'id of app "Rex"'`. Name the bundle id as a constant, and bound the call with
  `rexTimeout`. On Linux, skip it. If no command works, Focus does `session.focus_block` only, and
  you write down why in the code.
- [ ] **Step 4: Run `go test ./internal/rex/`.** It PASSES.
- [ ] **Step 5: Commit** "Drive Rex: send, read, focus, close and open".

### Task 8: Recognise a session running in Rex

**Files:**
- Modify: `internal/sessions/session.go`. `terminalRules()` gains the Rex row:
  - ancestor: `/Rex Server.app/Contents/MacOS/rex`;
  - both `groupName` and `paneName`: `REX_BLOCK`;
  - id: `^block:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`.
- Modify: `internal/app/sessions.go`, setting `Rex: rex.Ops(cfg.RexBin)`.
- Modify: `internal/config/config.go`, adding `RexBin` from `CONN_REX`, default `"rex"`, beside
  `CmuxBin`.
- Test: `TestTerminalOf` gets more rows, and `internal/config` gets one.

- [ ] **Step 1: Add the rows.**
  - `REX_BLOCK` with a Rex ancestor → `{Rex, B, B}`.
  - `REX_BLOCK` with no Rex ancestor → nil.
  - Rex nearer than cmux, with both ids present → Rex.
  - cmux nearer than Rex → cmux.
  - `REX_BLOCK=session:…` → nil.
  - The config row: `CONN_REX=/opt/rex` → `RexBin == "/opt/rex"`, and it is unset → `"rex"`.
- [ ] **Step 2: Run them and check they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run `go test -race ./internal/sessions/ ./internal/config/`.** They PASS.
- [ ] **Step 5: Commit** "Recognise a Claude session running in Rex".

### Task 9: The settings, and launch picking the app

**Files:**
- Modify: `internal/settings/sessions.go`:
  - `Sessions` gains `TerminalApp string` (`json:"terminalApp"`), `RexPlacement string`
    (`json:"rexPlacement"`) and `RexSession string` (`json:"rexSession"`);
  - add the constants `AppCmux = "cmux"`, `AppRex = "rex"`, `PlaceConn = "conn"` and
    `PlaceSession = "session"`;
  - `readSessions` and `validateSessions` read all three the way they read `where`;
  - `rexSession` must be `""` or match `^session:` followed by a UUID.
- Modify: the `internal/launch/launch.go` case for `WhereTerminal`. It picks
  `Openers[termapp.App(where.TerminalApp)]`, and `Opened` gains `Note`, copied from
  `termapp.Opened`.
- Modify: `internal/app/sessionstart.go`. `Openers[termapp.Rex]` is
  `rex.Open(cfg.RexBin, func() (string, string) { s := store.Get().Sessions; return s.RexPlacement, s.RexSession })`.
- Tests:
  - `internal/settings/sessions_test.go`:
    - update the defaults string to
      `{"where":"inside","resumeOnLaunch":true,"advisor":"claude-code","terminalApp":"cmux","rexPlacement":"conn","rexSession":""}`;
    - add rows to `TestASessionsSectionIsCheckedWhole`:
      - `{"terminalApp":"rex","rexPlacement":"session","rexSession":"session:<uuid>"}` comes back
        as sent;
      - `{"terminalApp":"iterm"}` gives
        `sessions.terminalApp "iterm" is not a choice: set it to cmux or rex`;
      - `{"rexPlacement":"current"}` gives
        `sessions.rexPlacement "current" is not a choice: set it to conn or session`;
      - `{"rexSession":"personal"}` gives
        `sessions.rexSession "personal" is not a Rex session id: pick a session in Settings`;
      - every problem at once.
    - In `TestAHandEditedSessionsSectionDropsWhatIsBad`: an unknown `terminalApp` gives
      `using cmux`.
  - `internal/launch/launch_test.go`: `terminalApp: rex` uses the Rex opener, and a note arrives
    in `Opened.Note`.
  - Update `testdata/answers/settings.json` wherever it holds the sessions section.
- Modify: `src/lib/settingsSessions.ts` and its test:
  - `SessionsSettings` gains the three fields;
  - `readSessions`, `sessionsSection`, `sameSessions` and `wroteSessions` carry them;
  - `WHERE_CHOICES`' terminal help reads `"Each session opens in your terminal app: a new cmux workspace, or a Rex window."`;
  - `wroteWhere` names the app: `sessions open in cmux` or `sessions open in Rex`.

- [ ] **Step 1: Write the rows (Go and TypeScript).**
- [ ] **Step 2: Run `go test ./internal/settings/ ./internal/launch/` and
  `bun run test src/lib/settingsSessions.test.ts`.** They FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run the same commands.** They PASS.
- [ ] **Step 5: Commit** "Let the person choose cmux or Rex, and where Rex sessions go".

### Task 10: Show a start's note on the page

**Files:**
- Find every route that answers with a start's outcome:
  `grep -rn "launch.Opened\|\.Open(ctx, spec)" internal --include=*.go | grep -v _test`.
  Expected:
  - `internal/newsession/newsession.go` `startedOf`;
  - `internal/historyapi/api.go` `resumed`;
  - `internal/myprs/start.go`;
  - `internal/reviews/launchresume.go` and the start;
  - `internal/openwork/slots.go`.
- Each reply struct gains `Note *string` (`json:"note,omitempty"`), set when `Opened.Note != ""`.
  Open work writes the note into the run's log line beside `Place`.
- Page: each place that shows a start's outcome shows `note` as one muted line under it. Find
  them with `grep -rn "manualCommand" src/lib src/pages`.
- Tests:
  - one Go row per route: a fake opener returning `Note: "x"` gives `"note":"x"` in the JSON, and
    no note gives no `note` key;
  - add the shared cases to `testdata/answers/sessions/new.json` and `resumed.json`, which the
    page's tests read too.

- [ ] **Step 1: Write the rows.**
- [ ] **Step 2: Run them and check they fail.**
- [ ] **Step 3: Implement the server and the page.**
- [ ] **Step 4: Run `make test`.** It PASSES.
- [ ] **Step 5: Commit** "Say where a session opened when it is not where the settings asked".

### Task 11: Pick a Rex session in Settings

**Files:**
- Modify: `internal/settingsapi/api.go`. Add `GET /api/settings/rex-sessions`, which answers
  `{"sessions":[{"id","label"}…]}` from `rex.ListSessions`. If Rex can't be run, it answers
  `{"sessions":[],"error":"…"}` with 200, so the page can say why.
- The route's deps get a `RexSessions func(ctx context.Context) ([]rex.Session, error)`, wired in
  `internal/app/wiring.go`.
- Modify: the settings card for *Where sessions open* (`grep -rln "WHERE_CHOICES" src`):
  - with `where: terminal`, it shows a choice of app;
  - with Rex, it shows *Rex session: conn* or *A session of my own*, and the latter is a list
    loaded from the route by label;
  - when the list fails, the card shows its error and keeps the saved `rexSession`;
  - a saved id that isn't in the list shows as "a session that no longer exists".
- Pure parts: `src/lib/settingsSessions.ts`, `rexSessionChoices(list, saved)`, with its test.
- Tests:
  - Go: the route answers a fake list, and a failing runner gives the empty list with the error.
  - TypeScript: `rexSessionChoices` with the saved id present, gone, or empty.

- [ ] **Step 1: Write the tests.**
- [ ] **Step 2: Run them and check they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run `make test`.** It PASSES.
- [ ] **Step 5: Commit** "Choose the Rex session new sessions open in".

### Task 12: Texts, the ask panel, a real Rex prompt, and the docs

**Files:**
- Modify the page:
  - `src/lib/ask.ts:81, 91`: the view `nocmux` becomes `noterminal`;
  - `src/lib/AskPanel.svelte:141`: the text reads
    `not running inside Conn or in a cmux or Rex terminal, so it cannot be answered here`;
  - `ask.ts:248`: `cmux workspace selected` becomes the server's focus reply text;
  - `types.ts:82`, `live.svelte.ts:55, 85` and `ReplyBox.svelte`'s title say "cmux or Rex";
  - the tests asserting on these.
- Modify `internal/sessions`: for Rex, the refusals with no terminal read
  `this session is not running in a cmux or Rex terminal, so …`. A Rex focus answers
  `done` with the text `Rex: the tab is selected in the Rex session <label>`. The label is read
  with `session.list` and falls back to the id.
- Create `testdata/ask/rex-*.txt`: a real `TailLines` read of a Claude permission prompt and of a
  question in Rex. `ask.Parse` and `PromptState` must read them as they read the matching cmux
  fixtures. To capture them, run Claude in a Rex block, start a permission prompt, then run
  `rex block call … format` and `blob_read`.
- Docs:
  - `README.md`: the requirements line about cmux, and a `CONN_REX` row in the variables table;
  - `SECURITY.md`: how Rex is identified, what Conn types into it, and the `REX_` prefix;
  - `docs/sessions.md` and `docs/settings.md`: Rex wherever cmux is named, and the placement
    setting with its fallback.

- [ ] **Step 1: Add the golden rows and update the page's tests to the new texts.**
- [ ] **Step 2: Run `make test`.** It FAILS where texts changed.
- [ ] **Step 3: Implement the texts and write the docs.**
- [ ] **Step 4: Check end to end.**
  1. Run `make check`, `make test` and `make lint`.
  2. Then `make serve`, set *My terminal → Rex → conn*, and start a New session.
  3. Confirm a `conn` Rex session appears with the window, and that the card can reply, answer a
     permission, open the terminal and close it.
  4. Repeat with *A session of my own*.
  5. Repeat with a Claude started by hand in a Rex pane.
  6. Repeat once in cmux, if it's installed, or note that it wasn't.
- [ ] **Step 5: Commit** "Name Rex beside cmux on the page and in the docs". Open PR D, which
  closes #36.
