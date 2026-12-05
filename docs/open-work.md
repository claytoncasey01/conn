# Open work

`#/work` lists your open Jira tickets and takes one from research to a pull request: it makes a
worktree in each repository you choose, researches the ticket, asks you what only you can settle,
starts a build session, and opens the PRs when you say so.

It lists the tickets of the Jira projects in Settings that are in the current sprint, not done,
and yours or unassigned. The page shows whatever status Jira returns.

Open work is there only while the Atlassian module is on with at least one project key (Settings,
Services). Otherwise the nav item, the pages ("Atlassian is off. Enable it in Settings."), ticket
sessions and the ticket half of the History filter are gone, and Conn makes no Atlassian call. A
change in Settings takes effect at once.

## Starting a run

Pick a ticket, the repositories to build in, a research model (Haiku or Sonnet 5.5) and, if you
like, the build advisor (As in Settings by default), then START.

- **The repositories** are chosen per ticket, never in Settings. The panel lists every allowed
  repository Conn knows of: those Settings names, clones found in the clone folder or
  `~/projects`, and the repositories of live sessions and My PRs rows. A pattern such as `acme/*`
  names none by itself.
- **A repository needs a local clone** (set in Settings, else `<clone folder>/<repo>`, else
  `~/projects/<repo>`) and a branch to start from; one without says what to set and cannot be
  ticked. Nothing is cloned for you.
- **Tick up to 6.** The first ticked is the lead. With two or more, choose one session across them
  or one session per repository; the Atlassian card sets which one the panel starts on.
- **The choice is remembered** in this browser. Without one, the panel starts on the default
  repository from Settings, else on none, and START stays off, saying "Choose a repository".
- **The base branch** of each repository is its own from the Atlassian card, else the base branch
  for every repository, else the clone's default branch as git config says (read from disk, no
  network). A clone that cannot say (made with `git init`) needs one set.
- **Conn never pushes to** the base, the default branch, `main`, `master`, `develop`,
  `development`, `staging` or `hotfix`. OPEN PR pushes only a branch named for the ticket's key.
- **Starting again.** A run that is working or has a PR open cannot be started again; one that is
  cancelled, failed or interrupted can, and the new run replaces it. A worktree the new run does
  not use stays on disk, and the new run's first log line names it. A run's repositories are fixed
  once it starts: to change them, cancel the run and start the ticket again.

## What a run does

1. **Worktrees.** For each repository in order, it runs `git fetch origin <base>` in the clone and
   creates a worktree beside it, `<clone folder>-<ticket key>`, on the branch
   `<ticket key>-<slug>`, the key in lowercase and the branch the same in every repository. A
   failure names the repository, and Retry goes on from there. Once every worktree is ready, it
   moves a to-do ticket to Jira's in progress status, if the workflow offers exactly one.
2. **Research.** Four read-only research agents (Jira, Confluence, Slack and code) report, and a
   Sonnet pass writes a brief, what the sources already answered, and up to five questions only
   you can settle. The Slack reader runs only while the Slack module is on.
3. **Your answers and the build.** You answer on the page. The brief goes to the worktree's
   `.conn/brief.md`, and a build session opens where Settings say, named after the ticket. Shared
   layout: one session in the lead's worktree, with the other worktrees added to it. Split layout:
   one session per repository, each told to ask you before changing anything outside its own. If
   a session does not start, the page shows the command to paste.
4. **OPEN PR** (after a confirm) pushes each repository's branch and opens its PR, then moves the
   ticket to review as the Atlassian card says.

The build session runs on Sonnet with a delegation rule: repository maps, call-site greps and API
lookups go to the read-only Haiku agents `search`, `grep` and `docs`. Conn links those agents into
`~/.claude/agents/` itself when it starts (see [Agents and skills](settings.md#agents-and-skills)).
If you copied them by hand earlier, those files are yours and Conn leaves them: delete them and
Conn links its own at the next start.

**Sessions inside Conn.** With sessions opening inside Conn (the default), each build session's
terminal is on the run page and on Sessions. RESUME SESSION reopens a session on the same
conversation. A build session that still ran when Conn quit is resumed at the next launch, while
its run is building or has a PR open, its worktree exists, and its repository is still allowed and
cloned.

## Pull requests

The run page shows one row per repository, each with its branch and base, commits and changed
files, its PR with checks and review, and the buttons that apply: OPEN PR, FIX FAILING CHECKS,
RESUME SESSION and REMOVE WORKTREE. OPEN ALL PRS appears while more than one repository has
commits and no PR.

- **OPEN PR** pushes with `git push -u origin <branch>` and opens with
  `gh pr create --repo <that repository>`, so a fork's `gh` default cannot send it elsewhere. Each
  repository is checked again right before its push: the branch must be named for the ticket and
  not protected, the repository still allowed and cloned, the worktree's `origin` that repository,
  and the GitHub module on. A repository with no commits is skipped. A failure in one leaves the
  others' PRs in place; press again and only those without a PR are tried.
- **Moving the ticket to review** follows the Atlassian card: when the first PR opens, once every
  repository with commits has a PR (the default), or never. It moves only when the workflow has
  exactly one review status, and once per run; a failed move is tried again with the next PR.
- **Checks.** While a PR is open, the run page polls GitHub (every 30 to 60 seconds) for its
  checks, review and merge state. A red PR offers FIX FAILING CHECKS, which types a short
  instruction naming the failed checks, and the `gh pr checks` command to read them, into the
  build session that works in that repository. CI log text is never pasted in.
- **Alerts** (the Alerts button in the header) follow each PR: checks failed or passed, merged,
  closed. There is no alert for a review that asks for changes.
- **After a merge** you can MOVE JIRA TO a status you type. The run counts as merged when every
  PR it has is merged or closed and at least one merged.
- **REMOVE WORKTREE** works on one repository at a time, or on every one whose PR has ended. It
  refuses while a session works there or files are uncommitted, never forces, and removes only the
  worktree the run recorded when git itself lists it, never the clone. In the shared layout the
  lead's worktree is kept while another repository's PR is open, since the one session works
  from it.

## What Open work writes and calls

All of it:

- **In `$CONN_DATA`:** `runs/<KEY>.json` (one per run), `work-cache.json` (the last sprint list)
  and `jira-site.json` (the Atlassian site and your account id).
- **In each chosen repository's clone:** `git fetch origin <base>`, a worktree and branch beside
  it, and the worktree's `.conn/` folder (the brief, the delegation rule, the PR body), excluded
  from git.
- **On GitHub, only when you press OPEN PR:** one `git push -u origin <branch>` and one
  `gh pr create --repo <that repository>` per repository.
- **In Jira, only status moves:** to in progress at the start, to review when a PR opens, and to
  the status you type after a merge.
- **Reads:** Jira, Confluence and (with Slack on) Slack through your claude.ai connectors, in
  headless `claude -p` runs named `conn:*` and hidden from Sessions; `gh pr view` for each open PR
  while the GitHub module is on and its repository is allowed; and `git`.

Text from Jira is data: it is shown as text, never as HTML, and a ticket key is checked against
your project keys before it reaches a path, a branch name or a prompt. The PR body is read from
`.conn/pr-body.md` only as a regular file in a `.conn` folder of yours, and is handed to `gh` on
its standard input, never as an argument.

A run file written by this version is not readable by an earlier one: do not go back to an earlier
Conn while a run is in flight.

## Environment

- `CONN_DATA` (default `~/.config/conn`), `CONN_CLAUDE` (the claude binary), `CONN_CMUX` and
  `CONN_REX` (for sessions set to open in your terminal) and `CONN_PORT`.
- `CONN_WORK_DRY=1` fakes the tickets and the whole pipeline, with no git, Jira or Claude. The
  build session is a scripted stand-in that echoes what you type, and each PR walks through
  pending, red or green, approved and merged; that walk needs the GitHub module on. With no
  `settings.json` it starts from the dry seed (see [Settings](settings.md)).

The project keys and the default repository are settings: `CONN_JIRA_PROJECT` and `CONN_REPO` are
no longer read.
