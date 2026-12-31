# Watching and answering sessions

Sessions opens in **Chat**. Choose a provider across the top or select **All** to see every
session Conn can show under your [repository allowlist](settings.md#sessions-and-history).
Search by session name, folder, repository, branch or recent activity. **Fleet** shows the
monitoring cards and Claude Code totals for the current filters.

Select a Claude Code session to read the lead conversation. Scroll up to keep your place as
messages arrive, then choose **Latest** to follow along again. Use **Overview** to inspect
agents, costs and tool calls. **Chat** in the session footer takes you back to that conversation.

Conn keeps up to 200 recent text messages, up to 16 KiB each and 256 KiB in total. It skips
side conversations, tool output and thinking blocks. Older messages stay in the original
transcript. [History](history.md) shows a read-only conversation for finished sessions.

**Open terminal**, on a session in cmux or Rex, brings its terminal to the front. If the terminal
has gone, Conn says why.

## What a row tells you

- **Local servers.** While a dashboard is open, a session in Rex links to the servers running in its
  terminal, such as a dev server Claude started: up to three, and a count of the rest. Conn builds
  each link from the port number alone.
- **Needs input.** A session stopped on a permission prompt, a question or a dialog shows as
  `Needs input`, with what it is waiting for. It sorts first and has its own filter.
- **Cost.** Each session and agent shows an estimated cost, from the transcripts' token counts at
  list prices. It is an estimate, not a bill.
- **Advisor.** The advisor model shown is the one the session runs, as its transcript says, else
  the model of its latest advisor call, else `—`.
- **Teammates.** A Claude Code teammate (an agent started with a name, running as its own
  `claude`) is listed as an agent of its lead, tagged `Teammate`, in the tree, the agent pages and
  History. Its cost and calls count in the lead's totals. A teammate that also runs as a live
  session keeps its own row, with a link to its lead, and is counted once. Conn finds a teammate
  only in its lead's own project folder; one started elsewhere is an ordinary session. History
  entries written by an older build may list a teammate twice.

## Alerts

The Alerts button in the header turns on notifications for:

- a session that needs input or finishes;
- an Open work run with questions, and a run's PR whose checks finish or which merges;
- a My PRs row with a Slack draft to post, and a Reviews row whose review is ready.

In a browser they are the browser's notifications; in `Conn.app` they are macOS notifications
(see [the app](../README.md#the-app)). They fire only while the tab is in the background (in the
app, while its window is hidden or not in front), and only on a change, never for what was already
true when the tab opened. The tab title counts what waits on you either way.

The first time you turn alerts on, the browser or macOS asks for permission, and neither asks
again after a no. Settings has an Alerts row that says what is allowed and, after a no, where to
change it.

## Replying

Press Enter to send or Shift+Enter for a new line. Drafts stay separate while you switch
sessions and providers on the Sessions page. Leaving the page clears them.

The chat box and the footer's Reply action type into the session's terminal. This works for a
session running inside Conn, and for one in a cmux or Rex terminal that Conn can identify. It
types only into Claude's input box while that box is visibly empty, so it never types over a
draft or into your shell.

It refuses text starting with `!` or `/`, control characters other than a line break, and anything
while the session waits on a permission prompt or dialog. Answer those in the Needs input panel
in Chat or on the agent page.

## Answering from the agent page

A waiting agent's page opens with a `Needs input` panel: which agent, why it waits, for how long,
and what it asks, read from the session's terminal screen and shown as plain text. The
notification names the agent and the question and opens this page. What the panel offers depends
on what the screen shows:

- **A pick-list question:** one button per option.
- **A permission prompt:** exactly two buttons, Allow once and Deny, with the whole command beside
  them. "Always allow" and "switch to auto mode" are never offered; they stay in the terminal. A
  long command scrolls, and Allow once stays disabled until you have scrolled to its end.
- **An empty input box:** the reply box.
- **Anything else** (a plan approval, a dialog Conn does not recognise, several questions at once,
  an Edit or Write permission, a terminal shared by two sessions): the screen's text and an Open
  terminal button. In cmux it brings that session's workspace to the front; in Rex it selects the
  session's tab and names the Rex session to look in. For a session inside Conn, the terminal is
  on the page.
- **A subagent's page** says it is waiting through its lead and links there. A session with no
  terminal Conn can read shows its state and says it cannot be answered here.

The screen is untrusted text, and it can change between what you saw and your click. So:

- The server reads the screen again right before sending, and refuses unless it shows the same
  prompt. It also refuses a prompt it just answered.
- The answer is one digit key, with no Enter, never text taken from the screen. Weird characters
  on the screen (bidi, zero-width, control) are made visible.
- No button is pre-selected, Enter sends nothing, and the buttons stay disabled for a moment after
  the prompt changes, so a click aimed at the old prompt cannot hit the new one.
- After an error the panel says what happened and never resends. If it is unknown whether the key
  landed, the panel locks that prompt and offers Open terminal.
- Two identical prompts in a row (two subagents asking to run the same command) cannot be told
  apart, so a click meant for the first can answer the second. What is approved is still exactly
  what was shown, once.

This needs the session to run inside Conn, in cmux or in Rex. A permission prompt appears only in
the default permission mode; in auto mode there is nothing to answer.

For a session in Rex, while a dashboard is open, Conn takes busy, waiting or idle, and what it
waits on, from what Claude Code reports to Rex about itself, so a prompt shows sooner than the
session's file alone would show it. Buttons are offered only when the prompt on screen is the kind
Claude Code reported, and a password prompt is only ever shown as text. When the session's file
also says it waits, on something to answer in the terminal, that reason stays. While Claude Code
says it is working, the row shows what it says it is doing. With no dashboard open, no report
from Rex, or no answer from Rex for 6 seconds, the status comes from `~/.claude/sessions` as for
any other session.

Conn hears these reports as Claude Code makes them, through one `rex do` process that runs only
while a dashboard is open, and never starts Rex. When that process is not
running, or has not been heard from for 15 seconds, Conn asks Rex every 2 seconds instead, and
starts the process again. The wait before a start doubles, up to a minute, until a process stays
long enough for Rex to answer it. If Conn falls behind the reports, it ends the process rather than
make Rex wait, and asks Rex until the next one starts.

The same process says when Claude Code starts or quits in a Rex terminal, and Conn then reads the
session files and the process table at once, so the row comes and goes within about a second.
Without it, that takes up to 3 seconds, as for a session anywhere else.

The panel relies on how the Claude Code terminal draws its dialogs. A screen it cannot read is
shown as text with Open terminal, never answered. Some of that drawing was assumed rather than
seen on a real session: the question picker's bottom rule, wrapped rows inside a permission
dialog, that a `\r` or an escape sequence in a command cannot draw a rule that looks like the
dialog's frame, and that a digit picks a numbered option wherever the picker's cursor is.

## Other AI coding tools

While a dashboard is open, the Sessions page lists each Rex terminal running Codex, Antigravity or
OpenCode. Each row shows the tool, the folder it works in, and whether it is working, idle
or waiting, with what it says it is doing or waiting on. A tool whose last turn failed shows
Error. A row disappears when the tool quits. **Open in Rex** selects the terminal after Conn
checks that the same program still owns it. Read and reply there. Rex shares status without
identifying individual conversations. **New session** starts Claude Code only. A tool in
a repository the allowlist leaves out is not shown, and neither is one whose folder Conn cannot
tell. The Status and Repo filters apply to these rows too; a filter on anything else hides them,
as they have no kind, pull request or model.

Conn learns of them from the status each tool reports to Rex. Antigravity has been tried with
Conn. Codex reports its state from version 0.163.0 and what it waits on from 0.164.0, and
OpenCode in its current releases, but neither has been tried with Conn yet. Tools running outside Rex, such as the Codex desktop app, are not listed.

## Sessions inside Conn

A session Conn starts runs inside Conn unless Settings say otherwise
([Where sessions open](settings.md#where-sessions-open)). It is a row like any other, with a
Terminal panel on the Sessions page and on the Open work run page: the live screen, the keyboard
and a resize. Several panels can show one session at once. The terminal takes its colours from the
theme, and is not read by a screen reader; the ask panel, the reply box and the rows are.

- **`CONN_CLAUDE` must be `claude`,** or a wrapper that `exec`s it: Conn links the row to Claude
  Code's registry by the process id it started. Until it links, the row says
  "Not linked to a Claude session yet" and cannot be replied to.
- **Interrupt** types Ctrl-C into the program, for one that prints faster than the page can draw.
  A second press within 3 seconds is not sent, since two Ctrl-C in a row make claude quit.
- **Stop** stops the program and everything in its process group.
- **Quit and launch.** Closing the app's window keeps every session running. Quitting Conn stops
  them all, after writing the list of those that ran to `$CONN_DATA/hosted.json`. The next launch
  resumes each on its own conversation, after checking it again, and a banner names them and
  offers Stop all. *Resume sessions when conn starts* in Settings turns this off. The rules and
  checks are in [SECURITY.md](../SECURITY.md#sessions-inside-conn).

### New session

New session, beside the Sessions page's filters, starts a plain `claude` session. Choose a
repository and, if you like, a name and an advisor, then press Start. The list holds the allowed
repositories that have a local clone (set in Settings, else a folder named for the repository
under the clone folder or `~/projects`).

- Conn runs `claude --session-id <a new id>` in that clone, with `--name` when you gave one. The
  name is reduced to ASCII letters, digits, `.`, `_` and `-` (`fix the widget` becomes
  `fix-the-widget`); a name with control or invisible characters, or no letter or digit, is
  refused.
- It opens where Settings say: inside Conn, in a cmux workspace or Rex window, or as a command to
  paste.
- A second start in the same repository within a few seconds is refused, so a double press starts
  one session. Conn runs at most 12 sessions inside it at once.
- In a dry run (any `CONN_*_DRY` switch) nothing starts: the form shows the command it would run.
- **The clone must be safe to start in.** A link is resolved to the real folder. That folder, its
  `.git`, `.claude` and `.git/hooks`, and every folder above it must be yours (or root's) and
  writable by no one else; your own private group counts as yours, a shared group such as macOS's
  `staff` does not, and a sticky folder such as `/tmp` is fine. Otherwise the start is refused
  with every part to fix. What is inside `.claude`, `.mcp.json` or `CLAUDE.md` is not checked. See
  [SECURITY.md](../SECURITY.md#sessions-inside-conn).
- A new session you quit Conn on is resumed at the next launch like one resumed from History,
  once Claude has written its transcript. One you quit before typing anything is not.
