# Security

## Reporting a problem

Report a security problem privately, not in a public issue or pull request:

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability** (GitHub's private vulnerability reporting).

Say what you found, the version (`conn version`), and the steps that show it. A report is read by
the maintainer, who will reply on the report, say whether it is a vulnerability, and keep you
informed until it is fixed. The fix is published with a release, and you are named in the notes
unless you would rather not be.

## Supported versions

Only the latest release is supported. A fix is made on `main` and released as a new version.

## What Conn is, for deciding what counts

Conn is a local program. It listens on `127.0.0.1` only, has no account or service of its own, and
runs as you. The [README](README.md#what-conn-touches) lists what it reads, writes and calls.

The macOS app, `Conn.app`, is the same server in a window. It opens no listener of its own, changes
no check, and keeps its data in the same folder, so everything below holds for it as for
`conn serve`. At start it runs your login shell once and reads the shell's environment into its own
process, so that `claude`, `gh` and `git` are found. Every program the server starts (`claude`,
`gh`, `git`) inherits that whole environment, tokens included, as it would in a terminal. Conn
itself never writes that environment to a file or a log, and when the shell fails it shows only a
short reason, never what the shell printed. The app's update check is one unauthenticated `HEAD`
request to `github.com` that only reads a redirect, and trusts only an answer that is a release tag
on the same host. Only when that release is newer does it make a second `HEAD` request, for the
release's `checksums-app.txt`, which reads only the status and follows nothing, to learn whether
the app is attached yet. It installs nothing, sends no version of Conn and nothing of yours, and
`CONN_UPDATE_CHECK=off` turns it off.

The app gives its window's page two message handlers, for notifications (`connNotify`) and the
Dock icon (`connIcon`). Each answers only the main frame of a page of the server the window shows
(the same origin rule as links), so the splash or another site cannot use it. `connNotify` can
only read the permission, ask macOS for it, open System Settings at Conn's notifications, and show
a notification. The app checks a notification before showing it: each field within its limit, on
one line with no control characters, and the page it opens a route of Conn (`#/...`), so a click
can only open a page of Conn in the window. A refused notification is reported on stderr without
its text. `connIcon` can only set the app's Dock icon or go back to the classic one. The icon must
be a PNG of 1024 pixels square and at most 4 MiB, its length checked before it is decoded or copied
into Go (WebKit itself has already handed the app the page's whole message by then); the app
decodes it and writes only the pixels back, to one fixed file in its own folder in Application
Support, so nothing else the page put in the file reaches the Dock, and the page chooses no path.
The Dock tile plug-in in the bundle only reads that file.

These are in scope, because Conn promises them:

- **The local server.** A page on another site or port, a rebound host name, or another user of
  the machine, making Conn read or change something. Every `/api` route, reads and the event
  stream included, is behind one gate: the `Host` must be a loopback name, the `Origin` must be
  absent or exactly the server's own (`http://` and the `Host`), and the request must carry this
  launch's secret in `Authorization: Bearer`. The secret is 256 bits from `crypto/rand`, made at
  each start, compared in constant time, and kept in memory and in the data folder's `conn.lock`
  (mode 0600), so another user who can reach the port cannot read it. It is never in a query
  string, a cookie, a log line, an error, a command line or a child's environment. The app hands
  it to its window in the address's fragment, which is never sent to a server; `conn serve`
  prints it only to a terminal. The page keeps it in `sessionStorage` and removes it from the
  address bar. A browser records the address with `#k=` in its history before the page removes
  it, keeps it in your browser profile's history (and may offer it again as you type an
  address), and may sync that history with a browser account; this is accepted because the secret
  lasts one launch of Conn and the port answers on `127.0.0.1` only. Every write also needs the
  `x-conn: 1` header. The page and its files need no secret: they hold nothing of yours. The
  page's Content-Security-Policy allows scripts only from Conn (no inline script), requests only
  to Conn, and no framing. A request that gets past the gate without the secret, or a way to read
  the secret without being your user, is in scope.
- **Session control.** Typing a reply or answering a permission prompt in a session you did not
  choose, or an answer sent after the prompt changed; typing into, focusing or closing a cmux or
  Rex terminal other than the session's own (see
  [Sessions in cmux or Rex](#sessions-in-cmux-or-rex)).
- **Sessions inside Conn.** Anything in [Sessions inside Conn](#sessions-inside-conn) that does
  not hold: a request that starts a session or names a command, an argument, a variable or a
  folder to run; a page or another user that attaches to a terminal or types into it; terminal
  output that writes the clipboard, types into the program, opens a link past the link policy
  or moves the window; an edited `hosted.json` that starts something Conn would not start
  itself; a keystroke or a screen's text written to disk or a log; the secret in a child's
  environment or arguments; a stop that leaves a process in the session's process group.
- **Paths and links.** Reading or writing outside the data folder, a clone, a worktree or a
  theme folder by way of `..`, a symlink or a crafted name.
- **The theme gallery.** Installing a file that does not match the hash and commit in the index,
  following a redirect, sending a token or cookie, or serving a stylesheet from a gallery theme.
- **The installer.** `install.sh` installing something that is not the release's checksummed
  archive or, for the app, its checksummed zip, or changing anything besides the binary and
  `Conn.app`.
- **Leaks.** Secrets or the text of your sessions written where other users can read them. Conn
  creates the data folder private to you (mode 0700), and that is what keeps the files in it from
  other users.

These are not, because they are how Conn works or need access an attacker would not have:

- What a Claude Code session started by Conn does with your own permissions. Review and
  self-review sessions are ordinary sessions running as you, and their prompts and deny lists
  narrow what they do without making anything impossible. The README says so.
- Someone who already runs code as your user, or can already read your home folder. Such a
  process can read the secret from `conn.lock` and change `hosted.json`, and could run `claude`
  itself anyway.
- The risks listed as accepted under [Sessions inside Conn](#sessions-inside-conn).
- Exposing the port beyond `127.0.0.1` yourself, with a proxy or a tunnel.
- A theme of yours that you wrote, or a `theme.css` that you approved when asked.
- Weaknesses in `gh`, `git`, `claude`, cmux, Rex or GitHub, Slack and Atlassian themselves.

If you are not sure which side a problem falls on, report it privately anyway.

## Sessions in cmux or Rex

Conn can reply to, answer, open and close a Claude Code session running in a cmux or Rex
terminal, and can open new sessions there (Settings, *Where sessions open*).

**Which terminal is the session's.** A session's terminal is taken from two facts that must both
hold, looked up once per session and kept:
- its process's environment names the terminal: `CMUX_WORKSPACE_ID` and `CMUX_SURFACE_ID` for
  cmux, each a 36-character UUID; `REX_BLOCK` for Rex, `block:` and a UUID; and
- the app itself is an ancestor of the process: the executable ending in
  `/cmux.app/Contents/MacOS/cmux`, or in `/Rex Server.app/Contents/MacOS/rex`. With both apps up
  the chain, the nearer one counts.

A session Conn hosts is never looked up this way. A session hosted inside Conn drops every
`CMUX_*` and `REX_*` variable from its environment (see below), so it cannot name a terminal Conn
would type into. Conn never takes a terminal from its own `REX_BLOCK`.

**What Conn types there.** Only what the page asked for, and only into that terminal:
- a reply, pasted into Claude's input box once a fresh read of the screen shows it empty, then
  Enter. In Rex the paste is a `block.event` paste event, which Rex hands the block as a
  bracketed paste;
- an answer, after a fresh read shows the same prompt the page showed: one digit key from 1 to 9,
  or, for a prompt that asks for text, the text, sent as a reply is.

Every `rex` call that acts on a session's terminal names its block, so none falls back to the
block Conn runs in or the one in focus: `send`, `send-key` and `block call` set both `-s` and `-b`
to the block; `block close` and `block inspect` set `-s` to the block and give it again as their
own block argument (`-s B B`); and `api call` names the block, and its Rex session, in the call's
JSON. The others name a Rex session (`rex run -s`) or none (`client.list`, `session.list`,
`rex new`). A call that needs the block's Rex session (`block.event`, `session.focus_block`)
reads it with `rex block inspect` right before, since a block can move between sessions. Every
call passes `--autostart=false`: Conn never starts a Rex server, and a Rex that is not running is
a failure that says so. Each call is bounded: 15 seconds (above rex's own 10-second limit, so
rex's own error comes back), and 1 MiB of output. A screen read asks for at most the last 16 KiB
of the block's text, in a bounded number of calls. Settings' list of Rex sessions
(`GET /api/settings/rex-sessions`) runs `session.list`, one run at a time that every request
arriving meanwhile shares. It reads and changes nothing, so like every read it needs the gate's
secret but no `x-conn: 1`.

**Open and close.** OPEN TERMINAL in Rex focuses the session's block in its Rex session and brings
the Rex app to the front (`open -b com.superlogical.rex`); it switches no Rex window to another
session. It does so only while `client.list` shows a Rex app on this machine (connected through
Rex's own socket, on macOS), so it never starts the app. Its reply names the Rex session by its
label, which the page shows as plain text, with invisible and bidi characters made visible. A
close in Rex closes only the session's block (`rex block close`), never a Rex session. When Conn
makes the `conn` Rex session, it closes the one empty tab `rex new` named in its reply once
`rex run` is done, whether or not the run worked, and no other block. A new session in Rex is
started with `rex run`, the program and its arguments given as `rex run`'s own arguments, with no
shell line built by Conn, and its window labelled with the session's name made safe. Opens in Rex
run one at a time, so two never make two `conn` sessions; one waits at most a minute (the four
calls of the open ahead of it) and no longer than its request, then starts nothing and gives the
line to paste.

The binaries are `CONN_CMUX` and `CONN_REX`; no setting names a program. Conn talks to the
default Rex server. Rex sessions are run by your user; anyone who can run code as you can drive
Rex directly, which is outside this policy.

## Sessions inside Conn

By default Conn runs the Claude Code sessions it starts (an Open work build, a review, a
self-review, a History resume, a new session from the Sessions page) on a terminal of its own,
and the page shows that terminal. The terminal is code execution as you: whatever is typed into
it, the program runs. So these are the rules, and a way around any of them is in scope.

**What a client can do.** Attach to a session by the id the server issued, type, resize, and
detach. Nothing else. No route, message or setting names a command, an argument, a variable or a
folder: sessions are started by Conn's own code, from records it has already checked (New
session, below, names only an allowed repository, and Conn resolves its folder). One more
input needs no attached terminal: **Interrupt** (`POST /api/term/<id>/interrupt`, no body) types
the one byte Ctrl-C types (ETX). It is input, never a signal. A second press within 3 seconds is
refused, because two Ctrl-C close together make `claude` quit.

**New session.** `POST /api/sessions/new` starts a plain `claude` session. Its body is a JSON
object with a repository name (`owner/name`) and, optionally, a session name and an advisor
choice (`null` for none, as if it were absent); any other field, any other value that is not
text, or a body over 64 KiB is refused. The page never sends a folder, a
program, an argument or a variable, and the server reads none: the repository is only a key.
- The repository must be on the allowlist now and have a local clone, found as Open work finds
  one. The clone's path is resolved first (a clone set in Settings may be a link), and the
  session runs in that real path, which must be a safe folder (below). Its `.git` must be a
  safe folder too: not a link, and not a file pointing at a git folder elsewhere (a worktree or a
  `--separate-git-dir` clone), since either would let the folder borrow another repository's
  origin, and so its place on the allowlist. The clone's `.claude` and `.git/hooks`, which the
  session trusts, must be safe folders too when they exist (a link is refused). What they hold,
  and what `.mcp.json` or `CLAUDE.md` say, is the repository's own and is not checked. Once the
  folder has passed, its origin is read again (from `.git/config`, as Conn reads it everywhere,
  kept until that file's modification time changes) and must be the repository asked for, so a
  link that pointed somewhere else by the time it was resolved starts nothing.
- **A safe folder.** The folder must be yours, a real folder (not a link) that no one else may
  write, and every folder above it up to `/` a real folder of yours or root's that no one else may
  write. "No one else" is read from the mode bits, with two exceptions:
  - a folder its group may write passes when that group is your private group (as Debian,
    Ubuntu and Fedora make one, with a umask of 002): its id is your own group id; every line of
    `/etc/group` with that id names the group after you and lists no member but you; and no other
    account in `/etc/passwd` has it as its primary group (an account is never listed as a member
    of its own primary group). Any doubt counts as shared: either file unreadable or over 1 MiB or
    10,000 lines, a group `/etc/group` does not list, or a line about the group that is not
    written cleanly (a carriage return, a space, a leading zero, a field too many or too few).
    Members added only through NSS (sssd, LDAP) are not seen, so "no other member" means none in
    `/etc/group` or `/etc/passwd`. macOS's `staff` is shared, so a folder `staff` may write is
    refused;
  - a folder above the one the session starts in that anyone may write passes when it is sticky,
    such as `/tmp`, where no one may rename or remove what is not theirs.

  Then no other user can change which folder the path names, so starting the program in it by
  its path (a chdir) reaches the folder that was checked. The check runs when the repository is
  chosen and again right before the start. A folder that fails says which part and what to do:
  use the folder a link points to, `chmod o-w` a folder anyone may write, or `chmod g-w` one a
  shared group may write (or give it a group only you are in). This holds the path, not what is
  in the folder, and only as far as owners and mode bits tell: it does not see macOS ACLs, a
  volume mounted to ignore ownership, or a network file system (NFS, SMB).
- The name passes the same checks as every session's name (no control, bidi or invisible
  character, valid UTF-8, at most 256 bytes) and is then reduced to ASCII letters, digits, `.`,
  `_` and `-` and cut to 64 characters, so it cannot start with `-` and read as a flag. A name
  with nothing left is refused.
- Conn chooses the conversation id itself (a random UUID from `crypto/rand`), so the command is
  always exactly the program `CONN_CLAUDE` names (`claude` by default), `--session-id <uuid>`,
  plus `--name <name>` when a name was given, plus the advisor's settings, run as a list of
  arguments with no shell. It opens where Settings say, like every other session.
- **The advisor.** Every session Conn starts (a new session, an Open work build, a review, a
  self-review) may carry `--settings` and one JSON value that sets the advisor's model. That flag
  can set any Claude Code setting, so its value is never built from input: a request or
  `settings.json` names one of `claude-code`, `fable`, `opus` or `sonnet`, anything else is
  refused (a request) or read as none (a file), and the two arguments come from a fixed table in
  `internal/advisor`, three constant strings (`claude-code` adds none). A History resume carries
  none; an Open work reopen carries the run's, since `--continue` in a folder with no
  conversation yet starts one (Claude Code keeps a resumed conversation's own advisor).
- The route needs the gate below, `x-conn: 1` and the page's own `Origin`: a request with no
  `Origin` is refused, as for the Settings and agents-and-skills writes, the terminal's
  background and Interrupt. The session actions (stop, reply, answer, terminal), History's
  summary and RESUME, Reviews, My PRs, Open work and the theme gallery's writes take `x-conn: 1`
  without requiring an `Origin` (a browser always sends one on a POST, and the gate refuses one
  that is not this server's). A second start in
  the same repository within 10 seconds is refused, and so is a session inside Conn while 12 run
  or are starting. A dry run starts nothing.
- Inside Conn the session is recorded as a History session on the id Conn chose. At the next
  launch it comes back only through History's check below, so a session that never wrote a
  transcript is not resumed.

Why the page cannot choose a folder: a folder from the request would let any caller that gets
past the gate run `claude` (and whatever a repository's own Claude settings run) anywhere on the
disk. Tying the folder to the allowlist and to a clone Conn resolves itself keeps a start to the
same places Open work, Reviews and History already run sessions.

**The gate.** Every terminal route is under `/api`, so it needs the same Host, Origin and secret
as the rest (see the local server, above), and a write needs `x-conn: 1`. A browser cannot put a
header on a WebSocket, so the terminal's WebSocket carries the secret as one of its subprotocols
(`conn.key.<secret>`, never echoed back), and its handshake must also carry exactly the server's
own `Origin`: a handshake with no Origin is refused.

**Limits.** Each one is a named constant in the code.

| What | Limit |
|---|---|
| Sessions running at once | 12 |
| Output kept for a late viewer (memory only) | 4 MiB per session |
| Viewers of one session | 4 |
| One input frame | 64 KiB of input; a larger paste is refused whole |
| Input rate per session | 1 MiB a second, 250 frames a second, 10 resizes a second |
| Terminal connections over all sessions | 64 |
| Handshake | 5 seconds |
| Pings | every 15 seconds; no answer in 20 and the viewer is dropped |
| A stop | SIGTERM to the process group, SIGKILL 5 seconds later |

A viewer that falls behind is dropped; the program's output is never held up for it. Input the
program does not take is dropped, and the terminal stays open.

**The program.** It runs in a new session and process group, with only its terminal as
descriptors: each spawn first marks every other descriptor of Conn's process close-on-exec, those
the app's WebKit opens included. It is the program `CONN_CLAUDE` names, with your environment less
Conn's own variables (`CONN_*`, the secret among them), cmux's (`CMUX_*`, so a hosted session
never looks like a cmux pane), Rex's (`REX_*`, for the same reason), your terminal's and
multiplexer's, and those of a Claude Code session Conn may have been started from. A stop signals
the whole group.

**Output is untrusted.** The page's terminal is xterm.js, bundled with Conn, with no CDN.
- It answers no query. The server answers device attributes and the background colour from a
  fixed table, never with text from the program's output. It does not answer a query for the
  cursor position: two numbers the program chooses could spell a key.
- It never writes the clipboard (OSC 52), sends no window reports, and never shows the title.
- A focus report is never typed, and a mouse report only while the terminal has the focus.
- A link opens only on Cmd-click or Ctrl-click, only for `http` or `https`, and only after you
  confirm a dialog that names its host. It opens in your default browser, never in the app's
  window.
- A paste is cleaned of control characters and paste markers. A paste with line breaks that the
  program would read as Enters waits for you to confirm it.

**Replies and answers.** A reply from the page is typed only into an input box the screen shows
empty. It is refused when it starts with `!` or `/`, or holds a control character other than a
line break. An answer is
one digit key. Before it is typed, the server reads the screen again from its own model of the
terminal and checks that the prompt is still the one the page showed. When the key's turn to be
written comes, it checks again. The check and the typing see the same process.

**Nothing at rest.** No keystroke and no screen text is logged, or written to disk by Conn, error
paths included. History's `history.db` still holds the session's transcript, as for any session.

**The record, `hosted.json`.** Conn keeps the list of the sessions it runs in
`$CONN_DATA/hosted.json`, so that it can resume them at the next launch. For each session it holds
the host's id, the owner (`openwork`, `reviews`, `myprs` or `history`), the session's name, its
folder and Claude's session id. It holds no command line, argument or variable. It is written to a
temporary file and renamed, mode 0600. It is read only when:
- it is a regular file, not a link, owned by you, of mode exactly 0600;
- it is at most about 373 KiB and holds at most 12 sessions;
- it has no field Conn does not write, and its bytes are exactly what Conn would write.

Otherwise none of it is used, the file is moved to `hosted.json.refused` (a newer refusal replaces
an older one), and nothing is started. Each session in a file that passes is then checked again by
its owner, which rebuilds the command from its own state, as its own button would:
- **Open work.** Not a dry run, and Open work on. The run exists and is building or has its PR
  open. The folder is one of the run's session worktrees, launched and not cleaned up. The
  worktree exists, its repository is still allowed and cloned, and no session runs there. Claude's
  id is a UUID.
- **Reviews and My PRs.** GitHub on, not a dry run. Claude's id is a UUID. The name has the
  kind's shape. The worktree is exactly a folder under `$CONN_DATA/reviews` or `$CONN_DATA/myprs`,
  each folder on the way yours and not a link, with a `.git`, in an allowed repository.
  `reviews.json` or `myprs.json` holds an open launch with that worktree and name, and the session
  resumes on that launch's model. No session of that name, and none in that worktree, already runs.
- **History** (a session resumed from History, or started with New session). Not a dry run.
  Claude's id is a UUID. The archive has the session, it is not running, its transcript and
  folder exist, and it was not just resumed. The folder is the one the archive holds, it is a
  safe folder (see New session, above), and its repository is allowed. History's RESUME button
  makes the same folder check, so a session in a folder reached through a link, or under a folder
  others may write, is no longer resumed, by the button or at launch; the refusal says which
  part to fix.

**Quit, close and launch.**
- Closing the app's window hides it. Every session keeps running, and opening the window again
  shows each one as it was.
- Quitting (Cmd-Q, the Quit menu, SIGINT or SIGTERM to `conn serve`) writes the record, then
  stops every session. A session you were stopping at that moment is not recorded. A second
  SIGINT or SIGTERM to `conn serve` during the quit ends it at once, once the record is written;
  the sessions still running end as their terminals hang up.
- A crash or `kill -9` ends the sessions too: the system hangs up each terminal. The record is
  kept up to date every second, so the next launch resumes them the same way.
- At launch Conn waits for the first read of the session list (at most 15 seconds), then
  resumes what the record names, inside Conn, each as its owner's check rebuilds it. The page
  says how many it resumed and which, and offers **Stop all**. A quit during the resume waits for
  it (at most 10 seconds) and keeps the records it did not reach.
- After every start of Conn, even one that resumes nothing, Reviews closes no review and My PRs
  counts no round as over until the resume is done and for 5 minutes after, since a session may
  still be coming back. So a review that really ended may close up to 5 minutes late, and REVIEW
  is refused meanwhile for a PR that has an open review launch.
- With *Resume on launch* off (Settings), the record is dropped at launch and nothing is
  resumed. With sessions set to open in your terminal or as a command, nothing is resumed and the
  record is kept for when they open inside Conn again, except reviews: Reviews closes a review
  whose session has not come back, and a closed review is never resumed. `conn serve` says on
  stderr what it resumed, kept or dropped.
- An app that attached to a Conn already running does not own its sessions. Quitting that app
  stops nothing.

**Accepted risks.** These are known and are not treated as vulnerabilities.
- **Forged prompts.** Claude's output can draw something that looks like a permission prompt,
  and the page's ask panel is read from the screen. The panel never answers by itself: an answer
  is always your click, and it reads the bottom of the live screen, not the scrollback.
- **Resuming with no one present.** A launch restarts sessions with no one at the keyboard, in
  repositories whose files may have changed since. The owners' checks above limit what comes
  back, the page lists it with Stop all, and *Resume on launch* turns it off.
- **Processes running as you.** They can read the secret and edit `hosted.json`. An edit can at
  most resume a session the owners' checks accept, which Conn would start itself.
- **Files read by path.** Conn checks `.conn` is a folder of yours before it writes the brief or
  the prompt, but the session reads `.conn/brief.md` or `.conn/prompt.md` by path afterwards. A
  change made between Conn's write and Claude's read is read as it is.
- **Processes that leave the group.** A program that calls `setsid` or `setpgid` leaves the
  session's process group, and a stop does not reach it. Claude Code runs a background command in
  a group of its own and ends it when it is stopped politely; if it is killed instead, such a
  command may outlive it.
- **Zombies nobody reaps.** A session ends only once nothing is left in its process group. A
  child that outlives the program is reparented to PID 1, which normally reaps it at once. Under
  a PID 1 that never reaps (a container started without `--init`), it stays in the group as a
  zombie for good. That session then never ends and keeps one of the 12 places until Conn
  restarts. Nothing is signalled wrongly. On Linux, run Conn under an init that reaps orphans:
  `docker run --init`, a systemd service, or a normal login session.
- **Two identical prompts.** Two prompts that look exactly alike, queued with no change of status
  between them, get the same id, so a click meant for the first can answer the second. What is
  approved is exactly what was shown, once.
