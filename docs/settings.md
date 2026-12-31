# Settings

`#/settings` holds what Conn may read and how it runs the sessions it starts. It is saved in
`$CONN_DATA/settings.json` (`~/.config/conn` by default).

## The repository allowlist

The first thing to choose is which repositories Conn may read: patterns like `acme/widgets` or
`acme/*`. A pattern names a whole owner or one repository, never part of a name (`*`, `*/*` and
`acme/re*` are refused). Matching ignores case, and the list holds at most 25. It limits what Conn
reads, not what a session's own `claude` can reach.

- **Setup.** With no allowlist, Conn is in setup: every page but the themes sends you to Settings,
  which says "Choose what conn may read. Nothing is fetched until you do." Settings makes no `gh`
  call until you press Browse GitHub.
- **Removing a repository hides it; nothing is deleted.** Its History entries, transcripts, My PRs
  and Reviews records and worktrees stay where they are, and adding it back shows them again at
  once. While hidden, its History entries cannot be opened, summarised or resumed.
- **Hand edits.** The file is read once, when Conn starts, so a hand edit (or deleting the file to
  get back to setup) takes effect after a restart. A hand-edited file never stops the server and
  never widens access: an unreadable file is read as setup and left as it is, a bad pattern is
  dropped, and the page lists what was dropped. The file's top-level keys are `version`, `repos`
  (`allow`, `clones`, `cloneRoot`), `github`, `slack`, `atlassian`, `reviews` and `sessions`.

The readers follow the allowlist: [My PRs](my-prs.md) and [Reviews](reviews.md) as their pages
say, and Sessions and History as below.

### Which repository a folder is in

A folder's repository is the `github.com` `origin` in its git config, read from disk. Only https,
`git@github.com:` and `ssh://git@github.com/` addresses count. An ssh host alias
(`git@github-work:org/repo`), a GitHub Enterprise host, an ssh port or an `insteadOf` rewrite is
not read, so that folder is in no repository.

A clone of a repository is found at the folder set for it in Settings, else
`<clone folder>/<repo>`, else `~/projects/<repo>`, and only when that folder is a repository root
whose `origin` is that repository. Conn never clones for you.

### Sessions and History

- **Sessions.** A live session in a repository that is not allowed is left out of Sessions and the
  counts, and no `gh` call is made for it. A session in no repository, in a folder that no longer
  exists, or one Conn itself started always stays.
- **PR links.** Only a folder in an allowed repository is looked up on GitHub, and `gh` is always
  told which repository, so a fork is asked about the fork. A session whose origin is not a
  `github.com` address shows no PR link.
- **History** captures nothing while Conn is in setup, and no session of a repository that is not
  allowed. Entries in no repository stay visible. Importing old transcripts skips a folder in a
  repository off the list, and no summary is written for one.
- **Downgrading.** This version adds a `repo` column to `history.db`. An older Conn refuses the
  file, so History is off there until you upgrade again.
- **The Repo filter.** Sessions, My PRs, Reviews and History get a Repo filter once their data
  spans more than one repository.

## Services

GitHub, Slack and Atlassian are modules. Each has a switch, a status line with Check, and its own
settings. A module that is off makes no call, and its screens are gone; its card still shows its
settings, greyed, with "Off: conn makes no calls".

- **GitHub** (`gh`, signed in). Off stops My PRs, Reviews and the PR links on sessions; History and
  Sessions stay. Check runs `gh auth status`.
- **Slack** (your claude.ai Slack connector, through short metered `claude -p` runs with only
  Slack's read tools and the tool search that finds them). Off stops the Reviews channel and DM
  scans and the My PRs Slack draft, so Reviews lists from GitHub alone. Its settings are the
  channels, the DM scan switch, and the channel drafts go to. Check runs one capped `claude -p`
  run that reads your Slack profile.
- **Atlassian** (your claude.ai Atlassian connector, the same kind of run). Off stops
  [Open work](open-work.md), ticket sessions, the PR or ticket filter and ticket links. Check runs
  one such run that reads your Atlassian user.

Atlassian's settings, all used by Open work:

- the Jira project keys;
- an optional default repository, ticked first in the start panel;
- a base branch for every repository, and an optional one per repository (else the clone's
  default branch);
- when the ticket moves to review: after the first PR, after every repository's PR (the
  default), or never;
- the session layout a run starts on: one session across its repositories (the default), or one
  per repository.

**Which PRs Reviews lists** has the two switches *Requests me* (on by default) and
*Every open non-draft PR* (off by default), the channel and DM scans that follow from the Slack
card, and one sentence that says what the combination lists before you save it.

**Status is never fetched on its own.** A card shows "Not checked yet" until a poll or scan
records how it went, or you press Check. Check runs one probe, only when pressed; a module that is
off is refused. A probe shows only a login, a name, a fixed sentence or one short cleaned error,
never raw output.

## Where sessions open

This applies to every session Conn starts: a new session, an Open work build, a review, a
self-review and a History resume.

- **Inside Conn** (the default) runs `CONN_CLAUDE` on a terminal Conn holds, shown on Sessions and
  the run page (see [Sessions inside Conn](sessions.md#sessions-inside-conn)). The program must be
  `claude` itself, or a wrapper that `exec`s it.
- **My terminal** opens each session in cmux (`CONN_CMUX`, the default) or Rex (`CONN_REX`).
  - With Rex, each session gets a new window in the Rex session labelled `conn` (Conn makes it when
    there is none), or in *A session of my own* that you pick from the list. A Rex session that has
    gone opens in `conn`, and the start says so. Conn never starts Rex: with Rex not running, the
    start fails and gives the line to paste. The program and its arguments go to `rex run` as
    separate arguments, with no shell between.
  - With cmux, cmux types the command into a shell, so a command holding anything other than
    printable ASCII opens nothing there, and the page says to open sessions inside Conn instead.
- **Show me the command** starts nothing and shows the line to paste,
  `cd <folder> && <claude and its arguments>`, quoted for sh, bash, zsh and fish (not csh or tcsh).
  A line is offered only when it is all printable ASCII.

In every mode, a folder, name or argument holding a control character, a bidirectional control,
invalid UTF-8, or a character that draws nothing (a zero-width space and the like) starts nothing,
so two names that look the same are never two sessions. The joiners and the emoji selector that
spell emoji and some scripts are allowed.

A review or self-review starts with the message "Read .conn/prompt.md and follow it exactly.", so
the prompt is never on the command line. `.conn` must be a folder of your own: a `.conn` link a
repository commits is refused, and nothing is written through it.

- **Resume sessions when conn starts** (on by default). Quitting Conn stops every session running
  inside it, after writing which ones ran to `$CONN_DATA/hosted.json`. With this on, the next
  launch resumes them, each on its own conversation, and the page says which, with Stop all. With
  it off, the launch drops the list. With sessions set to open in your terminal or as a command,
  nothing is resumed and the list is kept for later, except the reviews, which Reviews closes. A
  dry run resumes nothing. The checks are in [SECURITY.md](../SECURITY.md#sessions-inside-conn).
- **Close finished reviews** (on by default). Conn closes a review's session once you post its review,
  and a self-review's once its round is done (see [Reviews](reviews.md#auto-close) and
  [My PRs](my-prs.md#when-the-session-closes)). With it off, Conn closes neither.
- **Advisor model** (`claude-code`, the default, or `fable`, `opus` or `sonnet`). `claude-code`
  sets no advisor, so your own Claude Code `advisorModel` applies; the others start the session
  with that family's newest model as its advisor. Each start can pick another for that one
  session. A History resume passes none: Claude Code keeps the advisor a session started with.

## App icon

In Conn.app only. The icon Conn shows in the Dock, while it runs and while it is closed and kept
there. *Match theme* (the default) draws the Conn mark the way your theme's header draws it,
*Classic* is the icon in the app's bundle, and each other choice pins one theme's look. The choice
is kept in the window's storage, like the theme, not in `settings.json`.

The app writes the drawn icon to
`~/Library/Application Support/<the app's bundle identifier>/DockIcon.png`; choosing Classic
removes it. A Dock tile plug-in in the bundle shows it while the app is closed. Finder, Launchpad
and Spotlight keep the bundle's icon, since changing theirs would mean writing into the signed
bundle.

## Dry runs

`CONN_MYPRS_DRY=1`, `CONN_REVIEWS_DRY=1` and `CONN_WORK_DRY=1` each fake their own module with
fixed data; with a `settings.json` of your own, the other modules still run for real. Alone or
together, on a data folder with no `settings.json`, they start from a seed: `acme/*` allowed, and
only the modules of the switches that are on. In a seeded run every module runs dry, whatever you
turn on later.

The seed is written to a temporary folder that is removed when the server exits, and a save from
the Settings page goes there too, so nothing is written into `$CONN_DATA`. Check and Browse GitHub
stay real calls, made only when you press them. There is no seed when a `settings.json` exists,
with `CONN_DRY_SEED=0`, or when `CONN_DATA` is unset or is `~/.config/conn`.

## What Conn writes and calls for settings

All of it:

- **Writes:** `$CONN_DATA/settings.json`, owner-only, replaced whole so a failed save leaves the
  old file, and the data folder made owner-only. Once, before the first save over a file Conn
  could not read, a copy at `settings.json.bak`, never overwritten. A save happens only when you
  press a card's save button, one section at a time, and a bad value is refused with every
  problem named.
- **Calls:** `gh api user`, `gh api user/orgs` and `gh repo list <owner>`, only when you press
  Browse GitHub. One probe per module, only when you press Check. With Rex and
  *A session of my own* chosen, `rex api call session.list` to list your Rex sessions (Rex is
  never started for it). Everything else on the page is read from memory and from git config
  files on disk.

## Agents and skills

Conn carries a few agents (`agents/`) and skills (`skills/`) for Claude Code in its binary. At
every start it copies them into `$CONN_DATA/agents/` and `$CONN_DATA/skills/`, replacing a copy
that differs, so edits to a copy are lost.

- **Agents** are linked at start: `~/.claude/agents/<name>.md` becomes a symlink to the copy. This
  happens only with the default data folder and not in a dry run, so a `make dev` server never
  points your Claude folder at its scratch copies. A missing link comes back at the next start.
- **Skills** are linked only when you press Install on the Settings page (Agents and skills):
  `~/.claude/skills/<name>` becomes a symlink to the copy. Remove takes that link away and nothing
  else. Nothing is installed by default.
- **`deep-code-review`** is the skill Conn ships: the in-depth review that the Reviews and My PRs
  Self-review prompts use when it is installed. It ranks findings P0 to P3. When a prompt asks it
  to post, it comments inline and approves when no P0 or P1 survives. When the Reviews prompt asks
  it to write the review for Conn, it writes `.conn/review.json` and posts nothing, and Conn posts
  it when you press Post review.
- **Nothing of yours is replaced.** If a file, a folder or a link to somewhere else is already in
  the way, Conn leaves it and says so. Only a link to Conn's own copy is Conn's, and only such a
  link is ever removed.
- **Files written:** the copies under `$CONN_DATA`, the symlinks, and the `~/.claude/agents` or
  `~/.claude/skills` folder when it does not exist yet.
