# Other AI coding tools: what Conn would need

This is the research step of [#45](https://github.com/claytoncasey01/conn/issues/45): how Codex,
Antigravity and OpenCode keep their sessions, and what Conn would need in order to show them
beside Claude Code's. The levels are the issue's: 1 **Listed** (tool, folder and status),
2 **Answerable** (Conn reads and answers its prompts), 3 **Full** (cost, history, start and resume).

The versions checked were Codex 0.160.0 (installed) and its source at `rust-v0.160.0` and
`rust-v0.177.4` (the latest); the Antigravity CLI `agy` 1.5.20, which is closed source and
updated itself to 1.5.30 before Conn was tried with it; and
OpenCode 2.5.1 from source only, since it is not installed here (`sst/opencode` now redirects to
`anomalyco/opencode`). On-disk claims come from `find`, `jq keys` and read-only SQLite schema
queries (`sqlite3 'file:…?immutable=1'`) on this machine, never from message contents. Anything
inferred rather than read is marked *(inferred)*.

## The cheap route: Rex and OSC 7501

Rex keeps a status record for each terminal from the
[Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status.md) (OSC 7501).
A record has `state` (`idle`, `working`, `blocked`, `done`, `error`), `kind` when blocked
(`permission`, `question`, `auth`), `app`, an optional `msg`, and the owner process. All three tools
send these records in their current releases:

| Tool | `app` | How we know |
| --- | --- | --- |
| Claude Code | `claude-code` | `internal/rex/testdata/events.jsonl` |
| Antigravity CLI | `antigravity` | Live test, below. Owner name `agy`. |
| Codex | `codex` | Source, from 0.163.0. Not sent by the installed 0.160.0 (live test). |
| OpenCode | `opencode` | Source only, not tested. |

**Live test.** A throwaway Rex session in a scratch folder, with a `rex do` Lua probe on
`terminal.program_status_changed` that logged only `app`, `effective_app`, `state`, `kind` and the
owner name:

- `codex --no-daemon` (0.160.0): no record at all, whether on its hooks dialog, idle, working on
  one trivial prompt, or failing.
- `agy`: two root records, `blocked`/`auth` and then `blocked`/`permission` (its folder-trust
  dialog), both with a `msg`, and then `idle` on exit. Every record had `app` and `effective_app`
  set to `antigravity`. The Codex probe was still listening and caught these too, so the Codex
  negative is not a broken probe.
- A later run with Conn's own script: after `agy` quits, its last `idle` record stays on the
  terminal with the old owner pid, so a row must check that the owner still runs.

Conn's side before the first code for #45: the events script in `internal/rex/events.go` keeps only root records, and
`readStatus` in `internal/rex/status.go` drops `app`. `reportFits` in
`internal/sessions/rexstatus.go` uses a record only to add status to a session already in the
`~/.claude/sessions` registry, matched by owner pid and name, so a record never makes a row of its
own. Rex gives a terminal's folder through `com.superlogical.terminal.pwd` (`rex api list`), and
`effective_app` is "app if it is set, or else the app of the nearest parent record that has one"
(`rex api describe com.superlogical.terminal.program_status`).

## Codex

1. **Sessions on disk.** Each thread is a JSONL "rollout" at
   `~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<thread-id>.jsonl`, and Codex later compresses it
   to `.jsonl.zst` (`codex-rs/rollout/src/compression.rs`). Most files here are compressed. The
   first record is `session_meta`, which has `id`, `cwd`, `cli_version`, `originator`, `source`,
   `git` and `model_provider`, but no pid. `~/.codex/state_5.sqlite` indexes every thread in a
   `threads` table (`id`, `rollout_path`, `cwd`, `title`, `source`, `archived`, `tokens_used`,
   `updated_at_ms`, `model`, `agent_nickname`, `agent_role`, …). `source` is `cli` for the
   terminal, `vscode` for the desktop app and IDE (with `originator` naming which), and a JSON
   object (`{"subagent": …}`) for guardian and spawned subagents, so a finder must filter on it.
   Here most user threads are `vscode`, not `cli`. **Live:** there is no pid registry. A writer
   holds an OS file lock on `~/.codex/thread-writer-locks/<thread-id>.lock`, and stale files stay
   ([`writer_lock.rs`](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/rollout/src/writer_lock.rs#L43-L71)).
   Conn would probe it with a non-blocking `flock`, which takes the lock for a moment and could
   fail a Codex writer starting at that instant *(inferred)*. In 0.160.0 threads run on a shared
   local app-server daemon by default (`daemon_auto_start`, stable, on: `codex features list`;
   pid in `~/.codex/app-server-daemon/daemon.pid`), so the lock holder may be the daemon, not the
   TUI *(inferred)*.
2. **Status.** The rollouts do not record approval or question requests:
   `ExecApprovalRequest`, `RequestUserInput`, `ElicitationRequest` and
   `ApplyPatchApprovalRequest` are not persisted
   ([`policy.rs`](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/rollout/src/policy.rs#L94-L204)).
   They do record `task_started` and `task_complete`, so working vs idle can be read from them.
   Waiting can only be seen from three places: the app-server protocol, whose
   `thread/status/changed` notification carries `idle`, `notLoaded`, `systemError` or `active` with
   `waitingOnApproval` / `waitingOnUserInput` flags
   ([`thread.rs`](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/app-server-protocol/src/protocol/v2/thread.rs#L1649-L1666));
   OSC 7501 from 0.163.0; or the screen. Clients reach the daemon through
   `codex app-server proxy` (stdio to its control socket). The daemon is marked experimental
   ([daemon README](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/app-server-daemon/README.md)).
3. **OSC 7501.** Not in 0.160.0: no `7501` in the source at that tag, and nothing in the live test.
   It came in steps, each dated with GitHub's compare of the commit against the release tags:
   - 0.163.0 sends `idle`, `working` or `blocked` with `app=codex` and nothing else
     ([#52725](https://github.com/openai/codex/pull/52725)).
   - 0.164.0 adds `kind` and the `done` and `error` states
     ([#54114](https://github.com/openai/codex/pull/54114)).
   - 0.174.0 adds child records `startup/trust`, `startup/hooks` and `startup/update` for its
     startup dialogs ([#64384](https://github.com/openai/codex/pull/64384)).

   It never sends a `msg`
   ([`terminal_program_status.rs`](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/tui/src/terminal_program_status.rs#L284-L310)).
   It does not query the terminal: it sends whenever stdout is a terminal and the backend is not
   an old VTE
   ([`terminal_capabilities.rs`](https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/tui/src/terminal_capabilities.rs#L422-L450)),
   so it should send in Rex. Not tested, since that would mean upgrading Codex. 0.160.0 has only
   OSC 9 or BEL desktop notifications (`codex-rs/tui/src/notifications/mod.rs`).
4. **History and cost.** Rollouts hold `response_item` records (`message`, `reasoning`, tool
   calls and outputs), `turn_context` (`cwd`, `model`, `approval_policy`, `effort`), and
   `token_usage_record` (`model`, `usage` with `input_tokens`, `cached_input_tokens`,
   `output_tokens`, `reasoning_output_tokens`, …). There is no cost, so Conn needs a price table
   for OpenAI models. Compressed rollouts need a zstd decoder, a new dependency, but
   `thread_history_1.sqlite` (`thread_turns`, `thread_items` with `item_type` and `item_json`)
   holds the same history for the SQLite driver Conn already has.
5. **Start and resume** (`codex --help`): `codex -C <dir> [PROMPT]` starts a session;
   `codex resume <id|name>` (or `--last`) resumes one; `codex fork <id>` forks one. For one prompt
   non-interactively, `codex exec [--json] [--ephemeral] [-o <file>] <prompt>`; `--ephemeral`
   writes no session files, which suits summaries. `codex exec resume <id>` continues a session the
   same way, and `codex queue --thread <id> --message <text>` queues a message for one.
6. **Hooks.** `hooks.json` with Claude Code's events (`PreToolUse`, `PermissionRequest`,
   `SessionStart`, `Stop`, …) plus `Interrupt`
   ([`hook.rs`](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/app-server-protocol/src/protocol/v2/hook.rs#L19-L21)),
   and inputs with `session_id`, `cwd` and `transcript_path`
   (`codex-rs/hooks/schema/generated/`). New hooks must be trusted in a startup dialog. A legacy
   `notify = [program, …]` runs on `agent-turn-complete`
   ([`config/mod.rs`](https://github.com/openai/codex/blob/rust-v0.160.0/codex-rs/core/src/config/mod.rs#L755-L765)).

**Reachable:** Full. Level 1 comes through Rex from 0.164.0 (0.163.0 has no `kind`), or from
`threads` plus the writer locks. Level 2 needs the screen, or the app-server if another client can
answer a thread's approvals (open question). Level 3 needs a price table.

## Antigravity (agy)

Closed source. The sources are `agy --help`, `agy changelog`, the
[hooks docs](https://antigravity.google/docs/hooks/), the files on disk, and the live test.

1. **Sessions on disk.** Everything is under `~/.gemini/antigravity-cli/`; the desktop app uses
   `~/.gemini/antigravity/` (hooks docs, "transcriptPath"). `conversations/<conversation-id>.db`
   is SQLite with `trajectory_meta` and `steps`, whose `step_payload`, `metadata` and
   `permissions` are protobuf BLOBs. `conversation_summaries.db` has a `conversation_summaries`
   table with `conversation_id`, `title`, `workspace_uris`, `status` (`CASCADE_RUN_STATUS_IDLE`,
   `…_RUNNING`, `…_BUSY`, `…_CANCELING`), `not_fully_idle`, `killed`, `parent_conversation_id`
   and `last_modified_time`. `cache/last_conversations.json` maps a folder to its last
   conversation. There is no pid registry. `presence/<conversation-id>.lock` holds one empty file
   per conversation; all four here match a conversation and stayed after `agy` exited, so presence
   probably means a held lock, like Codex's *(inferred)*.
2. **Status.** The best source is OSC 7501. From files there is the `status` column, but these reads
   skipped the WAL, so whether it changes live is unverified. There is no permission hook.
3. **OSC 7501.** Yes. The changelog says so ("Added terminal status reporting over OSC 7501 …",
   with `AGY_CLI_OSC7501=off|on` and `AGY_CLI_OSC7501_MESSAGES=brief`), and the live test showed
   `app=antigravity` with a `msg`. The changelog says the `msg` holds "details such as the pending
   command or question" unless set to brief. It checks for support before sending.
4. **History and cost.** The CLI writes
   `brain/<conversation-id>/.system_generated/logs/transcript.jsonl` (hooks docs). Each record has
   `type` (`USER_INPUT`, `PLANNER_RESPONSE`, `GENERIC`, `SYSTEM_MESSAGE`, `ERROR_MESSAGE`),
   `source`, `status`, `step_index`, `created_at` and `content`. Model responses add `model`,
   `input_tokens`, `output_tokens`, `cache_read_tokens` and `thinking`. There is no cost.
5. **Start and resume** (`agy --help`): `agy` starts a session, `agy --conversation <id>`
   (aliases `--resume`, `-r`) resumes one, and `agy -c` continues the most recent.
   `agy -p <prompt> --output-format json|stream-json [--print-timeout <d>]` runs one prompt in
   print mode, and `agy conversations list` lists saved conversations.
6. **Hooks.** `hooks.json` with `SessionStart`, `PreToolUse`, `PostToolUse`, `PreInvocation`,
   `PostInvocation` and `Stop`. The input has `conversationId`, `cwd`, `workspacePaths` and
   `transcriptPath` (hooks docs, "Supported events", "Common input fields"). There is no hook for
   a permission prompt. There is also a custom `statusLine` command
   ([docs](https://antigravity.google/docs/cli/statusline/)), not explored here.

**Reachable:** Full, with caveats. Level 1 works through Rex today. Level 2: the `msg` shows what
it asks, but answering needs a new screen reader for its prompts. Level 3 needs a price table for
Gemini models, and the formats are undocumented and closed, so they can change without notice.

## OpenCode

From source at [`v2.5.1`](https://github.com/anomalyco/opencode/tree/v2.5.1); not installed here,
nothing tested.

1. **Sessions on disk.** SQLite at `~/.local/share/opencode/opencode.db`, or `$XDG_DATA_HOME` or
   `$OPENCODE_DB` when set
   ([`database-path.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/cli/src/database-path.ts),
   [`global-roots.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/util/src/global-roots.ts#L5-L16)).
   The table `session_v2` has `id`, `directory`, `title`, `parent_id`, `cost`, `tokens_input`,
   `tokens_output`, `tokens_reasoning`, `tokens_cache_read`, `tokens_cache_write`, `model`,
   `time_busy`, `time_idle`, `idle_outcome` and `time_archived`. Messages and parts are in
   `session_message` and `session_part`
   ([`session/sql.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/core/src/session/sql.ts#L28-L126)).
   **Live:** the TUI talks to a shared background service unless run with `--standalone`
   ([`commands.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/cli/src/commands/commands.ts#L15-L28)).
   The service registers itself in `~/.local/state/opencode/service.json` with `url`, `pid`,
   `version` and a `password`, mode 0600
   ([`service.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/client/src/effect/service.ts#L14-L20),
   [`service-probe.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/client/src/service-probe.ts#L44)).
2. **Status.** The service's HTTP API answers it directly. `GET /api/session/active` lists "the
   sessions whose agent is running right now … Sessions missing from the result are idle"
   ([`session.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/protocol/src/groups/session.ts#L266-L274)).
   `GET /api/event` streams events. The API also has
   `POST /api/session/:id/permission/:requestID/reply`
   ([`permission.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/protocol/src/groups/permission.ts#L146))
   and `POST /api/session/:id/form/:formID/reply` for questions (`session.ts` line 899).
3. **OSC 7501.** Yes, from source
   ([`program-status.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/tui/src/context/program-status.ts),
   PR [#55172](https://github.com/anomalyco/opencode/pull/55172)). It sends one root record with
   `app: "opencode"` that sums up every session open in that TUI ("2 sessions need input"), plus
   one child record per busy or blocked session, whose `id` is the session id. Blocked records
   carry `kind` `permission` or `question`, but only a generic `msg` ("Permission needs input")
   ([`session-tabs.tsx`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/tui/src/context/session-tabs.tsx#L174-L206)).
   OpenTUI sends without waiting for the support check
   ([OpenTUI docs](https://github.com/anomalyco/opentui/blob/main/packages/web/src/content/docs/application-apis/program-status.mdx)).
4. **History and cost.** OpenCode records cost itself (`session_v2.cost`) along with the token
   counts. `opencode session export [id] [--sanitize]` prints a session as JSON.
5. **Start and resume**
   ([`commands.ts`](https://github.com/anomalyco/opencode/blob/v2.5.1/packages/cli/src/commands/commands.ts#L74-L94)):
   `opencode [dir]` starts a session, `opencode --session <id>` (or `-s`) resumes one, and
   `opencode -c` continues the last. `opencode run [--session <id>] [--format json] [--archived]
   <message>` runs one message non-interactively; `--archived` keeps scripted runs out of the
   session lists. `opencode session list --format json` lists sessions.
6. **Hooks.** Plugins (`opencode plugin`) and the event stream, whose types include `form.created`,
   `form.replied`, `permission.replied` and `session.execution.succeeded|failed|interrupted`
   (`packages/core/src/push/watcher.ts`, `packages/tui/src`). Conn would follow the stream rather
   than install a plugin.

**Reachable:** Full, and the cleanest of the three: status and answers through a documented API,
with cost already computed. All of it is unverified until OpenCode is installed.

## Comparison

| | Codex | Antigravity | OpenCode |
| --- | --- | --- | --- |
| Storage | JSONL rollouts (mostly `.zst`), SQLite index | SQLite with protobuf BLOBs, JSONL transcript | SQLite (`session_v2`) |
| Live registry | none; writer lock files, daemon | none; presence lock files *(inferred)* | `service.json` and `/api/session/active` |
| Status source | app-server, OSC 7501 (0.163+), screen | OSC 7501, summary DB | HTTP API, OSC 7501 |
| OSC 7501 `app` | `codex`, from 0.163.0 (source) | `antigravity` (tested) | `opencode` (source) |
| Says what it asks | no `msg`; screen or app-server | yes, in `msg` | through the API |
| Transcript | rollouts, `thread_history_1.sqlite` | `transcript.jsonl` | `session_message`, export |
| Tokens / cost | tokens only | tokens only | tokens and cost |
| Resume | `codex resume <id>` | `agy -r <id>` | `opencode -s <id>` |
| Non-interactive | `codex exec --json --ephemeral` | `agy -p --output-format json` | `opencode run --format json` |
| Level reachable | 3; level 2 needs the screen or app-server | 3; level 2 needs a screen reader, formats closed | 3 through its API; untested |

## Recommendation

**First, Antigravity at level 1 through Rex. It is the only tool proven to work, and the change
is generic, so Codex and OpenCode follow it for free. Then give Codex a file-based finder.**

The Rex route lists all three tools inside Rex with one change. The live test proves it for agy.
For Codex it should work from 0.164.0 (0.177.4 is out), but that is untested, and for OpenCode it
is read from source only. For Conn this means:

- Keep `app` in `readStatus`, falling back to `effective_app`, and carry it in `termapp.Status`.
- Make a row from a Rex record whose `app` is not `claude-code`, with no registry entry behind it.
  Its tool comes from a table (`codex`, `antigravity`, `opencode`), its folder from Rex's `pwd`,
  and its status from `state` and `kind`, with `msg` as the reason it waits.
- Keep OpenCode's child records in the events script, or accept a single summary row per
  OpenCode terminal.
- Add a tool field and a filter to the session API and the page. They are a contract, so both
  change together. The first change carries the tool and its name; a filter by tool is still to
  come in #45.

The first file-based finder should be **Codex's**. Most Codex threads here come from the desktop
app and IDE (`source` `vscode`), which Rex never sees, so only a finder lists them. Its source is
open, so the formats are read rather than guessed. `threads` in `state_5.sqlite` gives the folder
and source in one query, Conn already has `modernc.org/sqlite`, and `golang.org/x/sys` covers the
lock probe. This is a per-tool session finder in `internal/sessions`, which a second
implementation now justifies.

The tradeoff: agy says more through Rex (its `msg` names the question), but beyond that it is
closed. OpenCode would be the easiest to bring to level 2 or 3, through its API, once it can be
tested.

## Open questions

- Can a second app-server client see a Codex thread that the TUI owns, and answer its approvals,
  through `codex app-server proxy`? This decides whether Codex reaches level 2 without reading the
  screen.
- Does the Codex daemon or the TUI hold the writer lock while the TUI is open in a terminal? This
  decides how a file-found Codex session is joined to its Rex terminal.
- Are agy's `presence/*.lock` files held with a lock while it runs, and does
  `conversation_summaries.status` change live?
- Should Conn list Codex threads from the desktop app and IDE (`source` `vscode`), or only
  terminal ones?
- What was agy's brief `blocked`/`auth` record at startup? Its `msg` was not logged.
- Codex 0.164.0 or later in Rex, and OpenCode at all, need a live test: the `app` value, the child
  records, and, for OpenCode, the service API with its password.
