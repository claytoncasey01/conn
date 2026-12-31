# Security

## Reporting a problem

Report a security problem privately, not in a public issue or pull request:

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability** (GitHub's private vulnerability reporting).

Say what you found, the version (`conn version`), and the steps that show it. The maintainer
reads the report, replies on it, says whether it is a vulnerability, and keeps you informed until
it is fixed. The fix is published with a release, and you are named in the notes unless you would
rather not be.

## Supported versions

Only the latest release is supported. A fix is made on `main` and released as a new version.

## What Conn is, for deciding what counts

Conn is a local program. It listens on `127.0.0.1` only, has no account or service of its own, and
runs as you. The [README](README.md#what-conn-touches) lists what it reads, writes and calls.

The macOS app, `Conn.app`, is the same server in a window. It opens no listener of its own,
changes no check, and keeps its data in the same folder, so everything below holds for it as for
`conn serve`. Beyond that:

- **Your shell's environment.** At start the app runs your login shell once and takes its
  environment, so that `claude`, `gh` and `git` are found. Every program the server starts
  inherits that whole environment, tokens included, as it would in a terminal. Conn never writes
  it to a file or a log. When the shell fails, the app shows only a short reason, never what the
  shell printed.
- **The update check.** It asks `github.com` for the latest release with an unauthenticated
  `HEAD` request that only reads the redirect, and trusts only a release tag on the same host.
  Only when that release is newer does it make a second `HEAD` request, which reads only the
  status and follows no redirect, to learn whether the app is attached. It installs nothing and
  sends no version of Conn and nothing of yours. `CONN_UPDATE_CHECK=off` turns it off.
- **Notifications.** The page can only ask the app to read the notification permission, ask
  macOS for it, open System Settings at Conn's notifications, and show a notification. Only the
  main frame of a page of the server the window shows can ask, so the splash or another site
  cannot. The app checks each notification first: every field within its limit, on one line, with
  no control characters, and the page it opens a route of Conn, so a click can only open Conn in
  the window. A refused notification is reported on stderr without its text.
- **The Dock icon.** The page can only set the app's Dock icon or go back to the classic one,
  under the same frame rule. The icon must be a PNG of a fixed size, its length checked before it is
  decoded (WebKit has already handed the app the whole message by then). The app writes only the
  decoded pixels, to one fixed file in its own folder in Application Support, so nothing else the
  page sent reaches the Dock, and the page chooses no path. The Dock tile plug-in in the bundle
  only reads that file.

### In scope

These are in scope, because Conn promises them:

- **The local server.** A page on another site or port, a rebound host name, or another user of
  the machine, making Conn read or change something. [The local server](#the-local-server) says
  what keeps them out. A request that gets past the gate without the secret, or a way to read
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

### Not in scope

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

## The local server

Every `/api` route, reads and the event stream included, is behind one gate:

- the `Host` must be a loopback name;
- the `Origin` must be absent or exactly the server's own (`http://` and the `Host`);
- the request must carry this launch's secret in `Authorization: Bearer`.

Every write also needs the `x-conn: 1` header. The page and its files need no secret: they hold
nothing of yours.

**The secret.** It is 256 random bits, made at each start and compared in constant time. It is
kept in memory and in the data folder's `conn.lock` (mode 0600), so another user who can reach
the port cannot read it. It is never in a query string, a cookie, a log line, an error, a command
line or a child's environment. The app hands it to its window in the address's fragment, which is
never sent to a server; `conn serve` prints it only to a terminal. The page keeps it in
`sessionStorage` and removes it from the address bar.

A browser records the address with `#k=` in its history before the page removes it. It keeps it
in your profile's history, may offer it again as you type an address, and may sync that history
with a browser account. This is accepted: the secret lasts one launch of Conn, and the port
answers on `127.0.0.1` only.

**The page.** Its Content-Security-Policy allows scripts only from Conn (no inline script),
requests only to Conn, and no framing.

## Sessions in cmux or Rex

Conn can reply to, answer, open and close a Claude Code session running in a cmux or Rex
terminal, and can open new sessions there (Settings,
[Where sessions open](docs/settings.md#where-sessions-open)).

**Which terminal is the session's.** Two facts must both hold, looked up once per session:

- the session's process environment names the terminal (`CMUX_WORKSPACE_ID` and
  `CMUX_SURFACE_ID` for cmux, `REX_BLOCK` for Rex), each in its exact format; and
- the cmux or Rex app itself is an ancestor of the process. With both apps up the chain, the
  nearer one counts.

A session Conn hosts is never looked up this way. It drops every `CMUX_*` and `REX_*` variable
from its environment, so it cannot name a terminal Conn would type into. Conn never takes a
terminal from its own `REX_BLOCK`.

**What Conn types there.** Only what the page asked for, and only into that terminal:

- a reply, pasted into Claude's input box once a fresh read of the screen shows it empty, then
  Enter;
- an answer, after a fresh read shows the same prompt the page showed: one digit key, or, for a
  prompt that asks for text, the text, sent as a reply is.

Every call to Rex that acts on a session's terminal names its block, so none falls back to the
block Conn runs in or the one in focus. Conn never starts a Rex server: a Rex that is not running
is a failure that says so. Every call is bounded in time and output. Settings' list of Rex
sessions only reads.

**Open and close.**

- Opening a terminal in Rex focuses the session's block and brings the Rex app to the front. It
  switches no Rex window to another session, and it acts only while a Rex app is connected on
  this machine, so it never starts the app. The Rex session's label it reports is shown as plain
  text, with invisible and bidi characters made visible.
- A close in Rex closes only the session's block, never a Rex session. When Conn makes its own
  `conn` Rex session, it closes only the one empty tab that making it left behind.
- A new session in Rex gets the program and its arguments as a list, with no shell line built by
  Conn, and its window is labelled with the session's name made safe. Opens in Rex run one at a
  time, so two never make two `conn` sessions. One that waits more than a minute, or longer than
  its request, starts nothing and gives the line to paste.

The binaries are `CONN_CMUX` and `CONN_REX`; no setting names a program. Only Rex's own
terminals have `rex` on PATH, so when `CONN_REX` is a name not on PATH, Conn runs Rex's own copy:
the server's under `~/Library/Application Support/com.superlogical.rex`, else the one inside
`/Applications/Rex.app`. Conn talks to the default Rex server. Rex sessions are run by your user; anyone who can run code as you can drive
Rex directly, which is outside this policy.

## Sessions inside Conn

By default Conn runs the Claude Code sessions it starts (an Open work build, a review, a
self-review, a History resume, a new session from the Sessions page) on a terminal of its own,
and the page shows that terminal. The terminal is code execution as you: whatever is typed into
it, the program runs. So these are the rules, and a way around any of them is in scope.

**What a client can do.** Attach to a session by the id the server issued, type, resize, and
detach. Nothing else. No route, message or setting names a command, an argument, a variable or a
folder: sessions are started by Conn's own code, from records it has already checked. One more
input needs no attached terminal: **Interrupt** types the one byte Ctrl-C types. It is input,
never a signal. A second press within 3 seconds is refused, because two Ctrl-C close together
make `claude` quit.

### New session

**New session** on the Sessions page starts a plain `claude` session. The request names a
repository and, optionally, a session name and an advisor; any other field, a value that is not
text, or a body over its size limit is refused. The page
never sends a folder, a program, an argument or a variable, and the server reads none: the
repository is only a key.

- **The repository.** It must be on the allowlist now and have a local clone, found as Open work
  finds one. The clone's path is resolved first (a clone set in Settings may be a link), and the
  session runs in that real path, which must be a [safe folder](#safe-folders).
- **The clone's own folders.** Its `.git` must be a safe folder too: not a link, and not a file
  pointing at a git folder elsewhere (a worktree or a `--separate-git-dir` clone), since either
  would let the folder borrow another repository's origin, and so its place on the allowlist.
  Its `.claude` and `.git/hooks`, which the session trusts, must be safe folders when they
  exist. What they hold, and what `.mcp.json` or `CLAUDE.md` say, is the repository's own and is
  not checked.
- **The origin, again.** Once the folder has passed, its origin is read again and must be the
  repository asked for, so a link that pointed somewhere else by the time it was resolved starts
  nothing.
- **The name.** It passes the same checks as every session's name (no control, bidi or invisible
  character, valid UTF-8, a length limit), and is then reduced to ASCII letters, digits, `.`,
  `_` and `-`, so it cannot start with `-` and read as a flag. A name with nothing left is
  refused.
- **The command.** Conn chooses the conversation id itself, at random, so the command is always
  exactly the program `CONN_CLAUDE` names (`claude` by default), `--session-id <uuid>`, plus
  `--name <name>` when a name was given, plus the advisor's settings. It runs as a list of
  arguments with no shell, where Settings say sessions open.
- **The advisor.** Every session Conn starts (a new session, an Open work build, a review, a
  self-review) may carry `--settings` and one JSON value that sets the advisor's model. That flag
  can set any Claude Code setting, so its value is never built from input: a request or
  `settings.json` names one of `claude-code`, `fable`, `opus` or `sonnet`, anything else is
  refused (a request) or read as none (a file), and the arguments come from a fixed table of
  constant strings. A review and a self-review also carry `promptSuggestionEnabled`, always false,
  when they start and when Conn resumes them. A History resume carries none; an Open work reopen carries the run's.
- **The request.** It needs the gate, `x-conn: 1` and the page's own `Origin`: a request with no
  `Origin` is refused, as for the Settings and agents-and-skills writes, the terminal's
  background and Interrupt. The other writes take `x-conn: 1` without requiring an `Origin` (a
  browser always sends one on a POST, and the gate refuses one that is not this server's). A
  second start in the same repository within 10 seconds is refused, and so is a session inside
  Conn while 12 run or are starting. A dry run starts nothing.
- **After a quit.** Inside Conn the session is recorded as a History session on the id Conn
  chose. At the next launch it comes back only through History's check (below), so a session
  that never wrote a transcript is not resumed.

Why the page cannot choose a folder: a folder from the request would let any caller that gets
past the gate run `claude`, and whatever a repository's own Claude settings run, anywhere on the
disk. Tying the folder to the allowlist and to a clone Conn resolves itself keeps a start to the
same places Open work, Reviews and History already run sessions.

### Safe folders

A safe folder is yours, a real folder (not a link) that no one else may write, and every folder
above it up to `/` is a real folder of yours or root's that no one else may write. "No one else"
is read from the mode bits, with two exceptions:

- A folder its group may write passes when that group is your private group (as Debian, Ubuntu
  and Fedora make one, with a umask of 002): `/etc/group` and `/etc/passwd` must show the group
  is named after you and has no other member or account. Any doubt counts as shared: a file Conn
  cannot read or that is too large, a group it does not list, or a line about the group that is
  not written cleanly. Members added only through NSS (sssd, LDAP) are not seen. macOS's `staff`
  is shared, so a folder `staff` may write is refused.
- A folder above the one the session starts in that anyone may write passes when it is sticky,
  such as `/tmp`, where no one may rename or remove what is not theirs.

Then no other user can change which folder the path names, so starting the program in it by its
path reaches the folder that was checked. The check runs when the repository is chosen and again
right before the start. A folder that fails says which part and what to do: use the folder a link
points to, `chmod o-w` a folder anyone may write, or `chmod g-w` one a shared group may write (or
give it a group only you are in).

This holds the path, not what is in the folder, and only as far as owners and mode bits tell. It
does not see macOS ACLs, a volume mounted to ignore ownership, or a network file system (NFS,
SMB).

### The terminal

**The gate.** Every terminal route is under `/api`, so it needs the same Host, Origin and secret
as the rest (see [The local server](#the-local-server)), and a write needs `x-conn: 1`. A browser
cannot put a header on a WebSocket, so the terminal's WebSocket carries the secret as one of its
subprotocols, never echoed back, and its handshake must carry exactly the server's own `Origin`:
a handshake with no Origin is refused.

**Limits.** Everything a session uses is bounded, each by a named constant in the code. The ones
you may meet:

| What | Limit |
|---|---|
| Sessions running at once | 12 |
| Viewers of one session | 4 |
| One input frame | 64 KiB; a larger paste is refused whole |
| Terminal connections over all sessions | 64 |
| A stop | SIGTERM to the process group, SIGKILL 5 seconds later |

Input rate, the handshake and idle viewers are bounded too. The output kept for a viewer who
attaches late is held in memory only. A viewer that falls behind is dropped; the program's output
is never held up for it. Input the program does not take is dropped, and the terminal stays open.

**The program.** It runs in a new session and process group, with only its terminal as
descriptors: no other descriptor of Conn's process, the app's WebKit's included, reaches it. It
is the program `CONN_CLAUDE` names, with your environment less Conn's own variables (`CONN_*`,
the secret among them), cmux's (`CMUX_*`) and Rex's (`REX_*`), so a hosted session never looks
like a pane of either, your terminal's and multiplexer's, and those of a Claude Code session Conn
may have been started from. A stop signals the whole group.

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
line break. An answer is one digit key. Before it is typed, the server reads the screen again from
its own model of the terminal and checks that the prompt is still the one the page showed, and
checks again when the key's turn to be written comes. The check and the typing see the same
process.

**Nothing at rest.** No keystroke and no screen text is logged, or written to disk by Conn, error
paths included. History's `history.db` still holds the session's transcript, as for any session.

### The record, `hosted.json`

Conn keeps the list of the sessions it runs in `$CONN_DATA/hosted.json`, so that it can resume
them at the next launch. For each session it holds the host's id, the owner (Open work, Reviews,
My PRs or History), the session's name, its folder and Claude's session id. It holds no command
line, argument or variable. It is written to a temporary file and renamed, mode 0600.

It is read only when it is a regular file, not a link, owned by you, of mode exactly 0600, within
its size and session limits, with no field Conn does not write, and its bytes exactly what Conn
would write. Otherwise none of it is used, the file is moved to `hosted.json.refused` (a newer
refusal replaces an older one), and nothing is started.

Each session in a file that passes is then checked again by its owner, which rebuilds the command
from its own state, as its own button would. In every case Conn must not be in a dry run,
Claude's id must be a UUID, and the repository must still be allowed.

- **Open work.** Open work is on. The run exists and is building or has its PR open. The folder is
  one of the run's session worktrees, launched and not cleaned up, and it still exists with a
  clone and no session running there.
- **Reviews and My PRs.** GitHub is on. The name has the kind's shape. The worktree is exactly a
  folder under `$CONN_DATA/reviews` or `$CONN_DATA/myprs`, each folder on the way yours and not a
  link, with a `.git`. `reviews.json` or `myprs.json` holds an open launch with that worktree and
  name, and the session resumes on that launch's model. No session of that name, and none in that
  worktree, already runs.
- **History** (a session resumed from History, or started with New session). The archive has the
  session, it is not running, its transcript and folder exist, and it was not just resumed. The
  folder is the one the archive holds, and it is a [safe folder](#safe-folders). History's RESUME
  button makes the same folder check, so a session in a folder reached through a link, or under a
  folder others may write, is no longer resumed, by the button or at launch; the refusal says
  which part to fix.

### Quit, close and launch

- Closing the app's window hides it; every session keeps running.
- Quitting (Cmd-Q, the Quit menu, SIGINT or SIGTERM to `conn serve`) writes the record, then
  stops every session. A session you were stopping at that moment is not recorded. A second
  SIGINT or SIGTERM during the quit ends `conn serve` at once, once the record is written. A crash
  or `kill -9` ends the sessions too, as the system hangs up each terminal; the record is kept up
  to date every second.
- At launch Conn waits, for a bounded time, for its first read of the session list, then resumes
  what the record names, inside Conn, each only as its owner's check rebuilds it. The page says
  which it resumed and offers **Stop all**, and `conn serve` says on stderr what it resumed, kept
  or dropped. A quit during the resume waits for it, for a bounded time, and keeps the records it
  did not reach.
- Until the resume is done and for 5 minutes after, Reviews closes no review and My PRs counts no
  round as over, since a session may still be coming back. A review that really ended may close
  up to 5 minutes late, and REVIEW is refused meanwhile for a PR with an open review launch.
- With *Resume sessions when conn starts* off (Settings), the record is dropped and nothing is
  resumed. With sessions set to open in your terminal or as a command, nothing is resumed and the
  record is kept, except reviews: Reviews closes a review whose session has not come back, and a
  closed review is never resumed.
- An app that attached to a Conn already running does not own its sessions, and quitting it stops
  nothing.

### Accepted risks

These are known and are not treated as vulnerabilities.

- **Forged prompts.** Claude's output can draw something that looks like a permission prompt,
  and the page's ask panel is read from the screen. The panel never answers by itself: an answer
  is always your click, and it reads the bottom of the live screen, not the scrollback.
- **Resuming with no one present.** A launch restarts sessions with no one at the keyboard, in
  repositories whose files may have changed since. The owners' checks above limit what comes
  back, the page lists it with Stop all, and *Resume sessions when conn starts* turns it off.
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
  zombie for good, so that session never ends and keeps one of the 12 places until Conn restarts.
  Nothing is signalled wrongly. On Linux, run Conn under an init that reaps orphans:
  `docker run --init`, a systemd service, or a normal login session.
- **Two identical prompts.** Two prompts that look exactly alike, queued with no change of status
  between them, get the same id, so a click meant for the first can answer the second. What is
  approved is exactly what was shown, once.
