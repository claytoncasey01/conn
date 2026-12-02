# Rex as a terminal app beside cmux

Issue #36. Tracking: #47.

## Intent

The person uses the Rex terminal now, not cmux. Conn should treat Rex as it treats cmux: open the
sessions it starts there, and reply to, answer, read, focus and close a Claude session running in
Rex, whether Conn opened it or the person did. cmux keeps working exactly as it does.

This change also lays the ground for later work that builds on a session's terminal: reading
status from Rex (#37), Rex's event stream (#38), jumping to a terminal (#39), grouping sessions
(#40), moving sessions (#41), names (#42) and theme colours (#43).

## Goals

- **Settings:** with *Where sessions open* set to the terminal, the person picks the terminal app,
  cmux or Rex. With Rex, they also pick where a new session goes:
  - **conn:** a Rex session called `conn`, with one window per Conn session. This is the
    default.
  - **a session of their own:** a window in a Rex session they pick in Settings, without
    switching to it.
- **Everything works in Rex as in cmux:** reply (a bracketed paste, then Enter), answer a
  permission prompt or a choice, read what a waiting session asks, open its terminal (focus), and
  close it.
- **Sessions the person started themselves** in either app are found and can be replied to,
  whatever the setting says.

## Non-goals

- A new Rex session for each Conn session. The person ruled this out.
- Rex's `program_status` (#37), the event stream (#38), groups (#40), moving sessions (#41),
  renaming (#42) and theming (#43). Each has its own issue.
- Talking to Rex's server socket directly. Every call goes through the `rex` CLI (see
  Approaches).
- Rex on other machines (#46).
- Finding out which Rex session the person is looking at. Rex can't say so: its app windows
  attach to every session (checked: both of the person's app windows were attached to a test
  session the moment it was created), and no call reports which session a window shows. A
  *current session* choice can come back if Rex adds such a call.

## Anti-goals

- **Typing into a terminal Conn hasn't positively identified.** Text that lands in the wrong pane
  can run in a shell. Identification must be as strict as cmux's is today.
- **A close that takes the person's own Rex session, or another window, with it.** Only the
  session's own block is ever closed, and the one empty tab of a `conn` session Conn has just
  made (see "Opening a session").
- **A read that can't be bounded,** or that hands the prompt parser half a line or a line from
  the wrong place. Every send's safety check depends on that read.
- **Any change for someone who uses cmux.** The defaults keep today's behaviour, and a saved
  settings file reads the same.

## Constraints

- AGENTS.md:
  - a named limit on every read, wait and output;
  - every problem reported at once;
  - I/O at the edges, with pure deciding functions tested by table;
  - no interface without a second implementation or a test needing it;
  - one representation per fact;
  - tables for rules with many cases;
  - golden files for contracts.
- The settings JSON, the snapshot JSON (`canReply`), the routes and the error texts the page
  shows or tests assert on are a contract with `src/`. They change together with the page.
- *No setting names a program* (`internal/settings/sessions.go:37`): a setting picks *cmux* or
  *Rex*, and the binaries come from `CONN_CMUX` and a new `CONN_REX`.
- `sessions.where` keeps its values (`inside | terminal | command`). `launch` panics on an unknown
  one (`internal/launch/launch.go:117`), and saved files already hold `terminal`.
- Rex is in beta: check the shape of every output Conn reads, and fail with a clear message
  rather than assuming it.

## Approaches

1. **One data-shaped terminal layer (chosen).**
   - A session's terminal is plain data: which app, and its ids.
   - Which app a session runs in is decided by a table of detection rules.
   - The operations are a small set of functions picked by the app.
   - A new `internal/rex` package builds Rex's calls, as `internal/cmux` does for cmux.

   An independent review recommended it. The person chose it because it is the Data Oriented
   Design form.
2. **Branch on the app wherever cmux is used.** There are no new types, but hosted sessions
   already branch at every action (`loopactions.go:153, 190, 258`), so each branch would become
   three-way. Rex's two-call read would also be repeated in the four places the screen is read
   (`asks.go:224`, `actions.go:286`, `loopactions.go:245, 287`). Rejected.
3. **Talk to Rex's server socket directly.** There'd be no process per call, and #38 would be
   easier. But the socket protocol is less settled than the CLI while Rex is in beta, and
   `rex api call` already reaches every method. `run.Cmd` already bounds each call's time and
   output. Deferred: under 1, the switch is a change inside `internal/rex` only.

## Decisions

| Question | Decided | By |
|---|---|---|
| How to build it | One data-shaped terminal layer | the person, after an independent review |
| Where new Rex sessions go | a setting: `conn` (default) or a Rex session picked in Settings | the person |
| A new Rex session per Conn session | no | the person |
| The picked session is gone | open in `conn`, and say so | the person |
| What focus does in Rex | focus the tab, bring Rex forward, switch no window | the person, and an independent review agreed |
| Settings hold the Rex session's id, not its label | id | my call |
| Where the fallback note shows | a `Note` on each start's outcome, shown by the page | my call |

## Design

### The data

A terminal is a value:

```go
// Terminal is the exact terminal a session runs in.
type Terminal struct {
	App   App    // cmux or Rex
	Group string // cmux: the workspace. Rex: the block (see below).
	Pane  string // cmux: the surface. Rex: the block.
}
```

For Rex, the block alone names the terminal. Every Rex call is scoped with `-s <block id>` and
`-b <block id>`. Checked: Rex resolves a block id given as `-s` to the session holding it, for
`send`, `send-key` and `block call`. So a target can't go stale when the person moves a tab to
another session.

The current `Target{Workspace, Surface}` (`internal/sessions/session.go:34`) becomes this type.
Code that groups by workspace (`sharesWorkspace`, `asks.go:443`, and `closeStart`) groups by
`Group`, so no two Rex sessions ever share one.

### Finding a session's terminal

A table holds one row per app. Every row is checked for every session, whatever the setting says:

| App | Ancestor executable ends with | Environment | Id pattern |
|---|---|---|---|
| cmux | `/cmux.app/Contents/MacOS/cmux` | `CMUX_WORKSPACE_ID`, `CMUX_SURFACE_ID` | 36-character UUID (today's `cmuxID`) |
| Rex | `/Rex Server.app/Contents/MacOS/rex` | `REX_BLOCK` | `block:` then a UUID |

Both parts must hold: the ids are in the process's environment, *and* the app is an ancestor.
That is today's rule (`cmuxTarget`, `underCmux`). A process with both apps up its tree, such as
cmux started from Rex, takes the nearer ancestor. A hosted session is never looked up, as today.
The lookup is still done once per session and kept.

Checked on this machine: a Claude process in Rex has `REX_BLOCK=block:<uuid>`, and its chain is
`claude ← fish ← login ← …/Rex Server.app/Contents/MacOS/rex`.

### The operations

There are seven. Each app supplies a function for each, chosen by `Terminal.App`. They sit where
`Deps.Cmux` is now (`internal/sessions/store.go:69`), and tests fake them as plain function
values.

| Operation | cmux (today) | Rex |
|---|---|---|
| paste text | `send --paste --` | `api call block.event` with `{"type":"paste","payload":{"text":…}}` (checked: arrives as a bracketed paste) |
| type keys | `send --` (choice answers, `answer.go:336`) | `send -s B -b B` (checked: plain keystrokes) |
| Enter | `send-key enter` | `send-key -s B -b B enter` |
| read the last N lines | `read-screen --lines N` | two calls, below |
| focus | `workspace select` (`loopactions.go:181`) | `session.focus_block`, then bring Rex to the front (see below) |
| close | `workspace close --force` | `api call block.close` with that block only (checked: closes the block, not its session) |
| open | `workspace create … --command` | `run -s S --focus=false --cwd DIR --label NAME --json -- ARGV…` |

`block.event` and `block.close`, called through `rex api call`, need the real `session:` id.
Checked: a block id is refused there. Conn reads the block's session from
`rex block inspect -s B B --json` (`session_id`) right before the call, because a block can move
between sessions. A close may instead use `rex block close -s B B`, which takes the block alone.
Checked: closing the only block of a session closes its window, and the session stays, empty. A
close never ends a Rex session.

Rex-only features from later issues (#37, #38) are called through `internal/rex` directly. They
never join the shared set of operations, which stays at the seven cmux can also do.

### Reading the screen

`ask.Parse` and `PromptState` expect the last N lines of the visible screen as text, joined by
newlines (`internal/ask/screen.go:193`, `internal/pty/screen.go:185`).

`rex capture` prints the whole scrollback, up to about 64 MiB, so it isn't used. Rex's read is:

1. `block call format {"format":"text","trim":true,"max_bytes":1}`. This gives `id` and `total`,
   in raw bytes.
2. `block call blob_read {"id":…, "offset":…, "max_bytes":…}`, starting at `total − maxReadBytes`
   and called again from where the last one stopped until it answers `eof: true`, at most
   `maxReadCalls` times.
   - `max_bytes` is measured on the JSON-encoded text, while `offset` and `total` count raw bytes.
     So text with escapes or non-ASCII arrives in more than one piece.
   - Checked: 4096 bytes asked of a tail of `é` lines gave about 3,800, with `eof: false`. The
     next call reached `eof: true`.
   - A read that doesn't reach `eof` within `maxReadCalls` has failed: nothing is sent, as when
     cmux's read fails.
3. A pure function drops everything up to the first newline (a possibly cut line), keeps the last
   N lines, and checks that the result is valid UTF-8.

Checked: `format` returns the oldest bytes first, and `blob_read` at an offset returns the tail.

**Cost, measured.**
- A Claude Code pane in Rex formats to about 8 KB (this session's own pane, after hours of work).
  Claude draws its screen in place, so the scrollback doesn't grow with the conversation.
- A `format` call took about 30 ms there, process start included. At Conn's rate (each waiting
  session every 2 s, plus a read before each send) that's acceptable. Rex frees each result
  after about five minutes.

- `maxReadBytes` is a named constant. About 80 lines of a wide terminal is a few KiB, so 16 KiB
  gives room. It stays under the 1 MiB output cap (`machine.go:48`).
- The two calls are not atomic. A screen that changes between them is read again on the next
  pass, and every send already re-reads right before typing.
- `trim` removes trailing spaces from each line. A golden file from a real Rex capture of a Claude permission
  prompt and a question (`testdata/`) pins that the parser reads Rex's output as it reads cmux's.

### Opening a session

The opener takes the program and its arguments as a list (`pty.Spec`), not one shell line
(`cmux.go:91`; `launch.go:287` flattens it today).

- **cmux** keeps its shell quoting and its printable-ASCII refusal inside `internal/cmux`, because
  cmux types the line into a shell.
- **Rex** passes the list as `rex run`'s arguments, so it needs neither. Checked:
  - `rex run` runs the command with the login shell's environment (`PATH` and `SHELL` were the
    person's), in `--cwd`, without switching the person's view.
  - Every argument reached the program unchanged through the person's login shell (fish):
    spaces, `$HOME`, `;`, quotes, `$(id)`, `*`, an empty argument, a backslash, a tab and
    non-ASCII text.

Where it goes is decided by a pure function from the setting and from `rex api call session.list`:

- **conn:** the Rex session labelled `conn`. Create it with `rex new conn` when it doesn't exist.
  (Amended in review.) `rex new` makes the session with one empty tab, named in its reply. Conn
  closes that tab, and no other block, once `rex run` is done, whether or not the run worked: a
  later open finds the session and makes no other, so the tab would otherwise stay. A tab Conn
  cannot close is said in the start's note.
- **One open at a time.** (Amended in review.) Two opens at once would both find no `conn`
  session and each make one, so an open waits for the one ahead of it: at most as long as that
  one may take (its four calls, each bounded), and no longer than its request lasts. One that
  gives up started nothing, and says so with the line to paste.
- **Rex is never started.** (Amended in review.) Every call passes `--autostart=false`.
- **a session of their own:** the Rex session whose id the setting holds.
- **Fallback:** if that session no longer exists, the new session opens in `conn`, and the result
  says so: "opened in the Rex session conn: the Rex session you picked is gone". (None picked
  says "opened in the Rex session conn: no Rex session is picked in Settings"; the settings never
  hold that, so it is a guard.) This is the
  person's call: the session still starts, and opening only ever adds a window, so nothing is
  typed anywhere unidentified.
- The setting holds the Rex session's **id**, not its label, so it matches exactly one session.
  Labels can be renamed or repeated. (My call.) Whether Rex keeps session ids across a restart of
  its server is unchecked. If it doesn't, a restart sends sessions to `conn`, with the note, until
  the person picks again.
- Conn never takes a Rex session from its own `REX_BLOCK`.

**Where the fallback note shows (my call).**
- Today a successful start shows no text on the page: `startedOf`
  (`internal/newsession/newsession.go:215`) and `resumed` (`internal/historyapi/api.go:521`) drop
  everything when it worked, and Open work writes `Opened.Place` only to its log.
- `Opened` gains a `Note`. Every route that answers with a start's outcome passes it on, and the
  page shows it wherever it shows that outcome: new session, history resume, My PRs, Reviews and
  Open work. That is a change to each of those routes' JSON, made together with the page.

### Opening a session's terminal (focus)

Rex can switch an app window to another session (`session.select`, per app window). But the person
may have several app windows (two today), and Rex can't say which one is in front. So Conn switches
no window. This is the person's call, and an independent review agreed. Switching every window could
change the one the person is typing in, and their next keystrokes would land in another pane.

- Conn focuses the session's block with `session.focus_block`, which makes its tab the active one
  inside its Rex session.
- It brings the Rex app to the front. The command for that isn't checked yet: the builder finds
  one, bounded like every other call. macOS chooses which Rex window comes forward.
- The result names the Rex session, so the person can switch to it if their window shows another.
- With no Rex app connected, the button says so rather than looking as if it worked.
- The decision is a pure function from the client list to an action, tested as a table: no
  clients, one, several.
- This does less than cmux, whose `workspace select` really shows the session. Switching the one
  window when exactly one is connected is left for later.

When `rex` fails, the result gives the reason and a line to paste, as cmux's does
(`cmux.go:113-131`).

The window is labelled with the session's name, kept to what `WorkspaceName` allows today.

### Settings

```json
"sessions": { "where": "terminal", "terminalApp": "rex", "rexPlacement": "session",
              "rexSession": "session:01a2…", … }
```

- `terminalApp`: `cmux` or `rex`. The default is `cmux`.
- `rexPlacement`: `conn` or `session`. The default is `conn`, because no session has been picked
  yet.
- `rexSession`: the id of the Rex session picked for `session`. It's checked against Rex's id
  pattern, and is empty when nothing is picked. `session` with no `rexSession` reads as `conn`,
  with a note.
- Both are read the same lenient way `readSessions` reads its other keys: a key that can't be read
  falls back to its default, with a note, and every problem is reported. A file without them reads
  as today.
- **The page:**
  - *My terminal* gains a choice of app.
  - The Rex placement shows only when Rex is chosen. *A session of my own* lists the person's
    Rex sessions by label, from a new route that runs `rex api call session.list`. The list has a
    named cap, the reply's shape is checked, and when Rex isn't running the page says so and
    keeps the saved choice.
  - The texts that say "cmux" (`settingsSessions.ts:19, 50`) name the chosen app.
- **`CONN_REX`:** the `rex` binary, defaulting to `rex`, in `internal/config`, beside `CONN_CMUX`.

### Environment

- Add `REX_` to the prefixes a hosted session drops (`internal/pty/env.go:148`). Today a session
  Conn hosts would inherit `REX_BLOCK` and `REX_SERVER` when Conn runs in Rex, and could drive it.
  This is a gap that exists now, and it is fixed here.
- Conn's own `rex` calls inherit Conn's environment (`run.go:119`). Every call names its block
  explicitly (`-s` and `-b`, or the ids in the JSON), so none falls back to Conn's own pane.
- Conn talks to its default Rex server. A session whose `REX_SERVER` names another server is not
  recorded with it: a call for a block that server doesn't have fails, and the reply says so.
  (My call: one Rex server on this machine is the case Conn has. Rex on other machines is #46.)

### Shared names out of `internal/cmux`

`IsSessionID`, `WorkspaceName`, `ResumeArgs` and `ResumeCommand` are about Claude sessions, not
cmux, and are imported by `historyapi`, `newsession`, `hosted` and `myprs`. They move to a package
named for what they do, so `internal/rex` doesn't import `internal/cmux`.

### Page and texts

These change together with the server:

- **The ask panel:** the `nocmux` view becomes `noterminal`, with the text "not running inside
  Conn or in a cmux or Rex terminal…" (`src/lib/ask.ts:81, 91`, `AskPanel.svelte:141`).
- **After focusing:** "cmux workspace selected" (`ask.ts:248`) names the app. For Rex it names
  the Rex session the tab is in.
- **New JSON:** the Rex sessions route, the `Note` on each start's outcome, and the focus result's
  text, with cases in `testdata/answers/` where the page's tests and the Go tests both read them.
- **Errors:** server texts such as "cmux would not send it" name the app the session runs in. The
  page's tests that assert on them (`src/lib/ask.test.ts`) move with them.
- **Comments:** `types.ts:82`, `live.svelte.ts:55, 85` and `ReplyBox.svelte`'s title say "cmux or
  Rex".

### Docs

- `README.md`: the requirements, and the `CONN_REX` row in the variables table.
- `SECURITY.md`: identification, the denied prefix, and what Conn types into Rex.
- `docs/sessions.md` and `docs/settings.md`: Rex wherever cmux is named, and the placement
  setting.

## Testing

- **Tables:**
  - finding the terminal: environment, process tree, both apps, a hosted session, ids that don't
    match;
  - choosing the placement: from `session.list` JSON, with the picked session there or gone, and
    a `conn` session there or missing;
  - choosing the focus action: from `client.list` JSON, with no app client, one, or several;
  - trimming the read: a cut first line, invalid UTF-8, fewer than N lines;
  - reading the settings: missing keys, wrong types, unknown values.
- **Golden files** in `testdata/`: Rex's `format`, `blob_read`, `session.list` and `client.list` output, and a
  Claude prompt read from Rex.
- **Operations** are faked as function values in the sessions tests. The existing argv-level cmux
  fakes (`actions_test.go`) move to the same fields.
- `make check`, `make test` and `make lint` (0 issues), as always.

## Left to the builder

- The names: the terminal type and package, the operations, and the neutral package for session
  ids.
- How Conn brings the Rex app to the front (bounded, and checked on this machine).
- The value of `maxReadBytes` (16 KiB suggested), and each Rex call's timeout and output cap, in
  line with `cmuxTimeout` and `cmuxBytes`.
- How the work splits into PRs. A sensible order:
  1. the `REX_` prefix fix;
  2. moving the shared names;
  3. the data-shaped terminal layer, with cmux only and no change in behaviour;
  4. Rex.
