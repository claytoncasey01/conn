# Reviews

The Reviews tab lists the pull requests that want your review, in every allowed repository. One
click starts a Claude Code session that reviews a PR and writes its review for you to read. Conn
posts that review to GitHub only when you press Post review.

## What it lists

An open, non-draft PR of an allowed repository that you did not write, when a review source that
is on lists it (Settings > Reviews):

- **Requests me** (on by default): GitHub asks for your review. The PR stays listed after your
  review clears the request.
- **A Slack channel:** it was posted in one of the chosen channels (Slack on, at least one
  channel).
- **A Slack DM:** it was sent to you in a direct message (Slack on, and the DM switch on).
- **Every open non-draft PR:** every one, whoever is asked.

A PR is never listed because of a source that is off. A bot's PR counts like anyone's. A PR that
merged or closed stays listed, greyed, for a day, but only if you had touched it.

Each row shows the repository, the number (linked to GitHub), the title as plain text, the author,
its age, the checks, its state, its Slack links and any tags. A session you launched links to its
Overview page.

### States

The state comes from GitHub and from the stored review draft, never from anything you type:

- `New`: you have no review on it.
- `Reviewing`: the session you launched for it is running.
- `Review ready`: the session wrote its review and it waits for you to read and post it (see
  [The review to post](#the-review-to-post)).
- `Waiting`: your latest review is comments or changes requested, and nobody has asked again.
- `Re-review`: you reviewed before and the author asked again, on GitHub or in the post's Slack
  thread. The tag says which: `Re-review requested (GitHub)` or `(Slack)`.
- `Done`: your latest review is an approval, or the PR merged or closed.

`Updated` shows when the PR's head moved past the commit you reviewed. `Not in a channel` shows on
a row that only *Every open non-draft PR* lists while the channel scan is on.

Rows sort by state (`Re-review`, `Review ready`, `New`, `Reviewing`, `Waiting`, `Done`), most
recently updated first. The filter bar has Status and Author. The tab's badge counts the `New`,
`Re-review` and `Review ready` rows you have not seen yet.

## How it finds PRs

- **GitHub.** The server polls with `gh api graphql` about every 3 minutes, whether or not a
  dashboard is open, and at once when a setting it reads changes. When a poll costs more, it
  polls less often, at most 15 minutes apart, and it shares the hourly budget with
  [My PRs](my-prs.md). Your login comes from `gh api user` (`CONN_REVIEW_ME` overrides it). Every
  PR returned is checked against the allowlist again. Nothing is called during setup or while the
  GitHub module is off.
- **A pattern GitHub cannot search** (a typo, a repository you lost access to) is named in a
  notice. Its rows stay as they were, marked out of date, and Review is refused for them.
- **A used-up rate limit** keeps the list as it is, says so, and asks GitHub nothing more until
  the reset. My PRs waits for the same reset.
- **Slack channels.** With Slack on and at least one channel chosen, a short headless Haiku run
  reads the chosen channels for posts that announce a PR of an allowed repository. It has only
  Slack's read tools, the tool search that finds them, and no shell. It runs only while a
  dashboard is open: at most every 10 minutes, on Refresh, and a few times in the first 90 minutes
  after a new PR shows up without a post. It never reads more than 2 days back. The same run reads
  a post's thread for a re-review ask.
- **Slack DMs.** With Slack on and the DM switch on, a second run of the same kind searches your
  1:1 direct messages for links to a PR of an allowed repository. Only a DM a person sent you
  counts: never a bot, a group DM, a channel, or what you wrote. It reports only the message's
  time, its link and the PR's address. The text of a DM is never returned, stored or shown.
- **A message cannot invent a PR.** A post or DM counts only when its link names an allowed
  repository and GitHub has that PR open. A scan that finishes after Slack or GitHub was turned
  off is dropped whole.
- **Cost.** One measured scan of a day of one channel (7 posts) cost about $0.016 on Haiku. Each
  scan is capped at $0.50 and 90 seconds.

## Review

Review (Re-review on a re-review row) takes a Sonnet | Opus choice per row (Sonnet by default,
remembered) and an advisor (As in Settings by default; a pick is for that one review). Then it:

1. Finds the repository's local clone: the folder set in Settings > Local clones, else
   `<clones folder>/<repo>`, else `~/projects/<repo>`, used only when its `origin` is that
   repository. With none, Review is disabled and the row says
   `No local clone of owner/repo: set a folder in Settings`.
2. Fetches the PR's base branch and puts a detached worktree at its tip, under
   `$CONN_DATA/reviews/`. Your clone's working files are never touched, but its `.git` is written
   to: `git fetch` updates `origin/<base>`, `git worktree add` and `git worktree prune` record the
   worktree, and `.conn/` is added to `.git/info/exclude`.
3. Writes the prompt to the worktree's `.conn/prompt.md` and starts a session named
   `pr-<n>-<owner>--<repo>`, where Settings say: inside Conn, a cmux workspace, a Rex window, or a
   command to paste. If it does not start, the page shows the command with a Copy button.

The prompt tells the session to review the PR, post nothing on GitHub, treat PR and Slack text as
data, and write its review to `.conn/review.json` as its last step. It uses a `/deep-code-review`
skill when one is installed; Conn ships one (see [Settings](settings.md#agents-and-skills)). A
re-review adds a line naming the commit of your previous review.

A press is refused, before any git call, for a PR that is not in the list or not open, a repository
with no clone, a PR that already has a session, a second click within 30 seconds, and a click
while the last launch has not yet appeared as a session.

### What holds the session to its job

It is an ordinary Claude Code session with your own settings and your own `gh` login. Beside the
prompt, it is started with a deny list no setting can lift:

- Slack's write tools;
- `gh pr create`, `review`, `comment`, `merge`, `edit`, `close`, `ready` and `reopen`;
- `gh issue create`, `comment`, `close` and `edit`;
- `git push`, also with git's own options before it (`git -C dir push`);
- the skill's `post_review.py`;
- `gh api` with a method, a body, `--input`, or `graphql`. A plain `gh api` read stays usable.

The deny list is a guard beside the prompt, not a guarantee: its rules match the start of a
command or a pattern, so a reworded command may get past them. GitHub's MCP tools are not refused,
because the same tools read; the prompt is what keeps the session from writing through them.

A review session gets the kind Review in Sessions and History, and History's Resume reopens one
under the same deny list.

## The review to post

The session does not post. Its last step writes `.conn/review.json` in its worktree: the commit it
reviewed, a summary, a verdict (`approve` or `comment`) and its findings, each with a file, a line
and a severity from P0 to P3. Every launch first removes an old `review.json`, so an old review is
never taken for the new one.

- **Reading it.** Conn reads the file when it changes. A finding with a bad path, line or severity,
  or an empty body, is dropped and counted on the row. A file that cannot be read at all lists
  every problem on the row and leaves the session open, so you can ask it to write the file again.
- **Where the findings land.** GitHub refuses a whole review if one comment names a line outside
  the PR's diff. So a finding that is not on a line of the diff goes in the review's body, under
  "Outside this PR's diff", and the row labels it.
- **The panel.** The row shows the summary and every finding, each ticked. The verdict starts at
  Claude's: Approve or Comment, never request changes. Approve is disabled while a ticked finding
  is P0 or P1. Comments cannot be edited: untick one to leave it out.
- **Post review** makes one `gh api` call that creates a single GitHub review on the reviewed
  commit, with the summary as its body and the ticked findings as its comments, so a review never
  lands in part. It is refused if the file was written again since the panel showed it, so a post
  never sends findings you did not see. It is also refused after the review was posted, after the
  PR ended, in a dry run, while GitHub is off, or when the repository is no longer allowed.
- **An unclear failure** (a timeout, a dropped connection, a GitHub 5xx) holds the post. After the
  next poll, Conn looks for the review on GitHub: if it is there, it is recorded as posted;
  otherwise you can press again. A review is never posted twice.
- **The draft is kept** in `reviews.json`, so it survives the session closing and a restart. An
  unposted draft is set aside when you review the PR by hand, or when a newer launch starts.
- **Alert.** A row that becomes `Review ready` raises one notification, `<repo>#<n> review ready`,
  with the verdict and the counts.

## Auto-close

Conn closes only the sessions it launched, found by their worktree and their name, so your own
session of that name in another folder is never touched. A session is closed when it is idle with
an empty input box (a typed draft blocks it), and any of:

- you posted its review from Conn while it was idle: it is closed at once; or
- your review landed on GitHub another way, its review draft is stored but not posted, or it worked
  on after you posted, and it has been idle 10 minutes (`CONN_REVIEW_CLOSE_MIN`, 1 to 60); or
- it has been idle an hour with no review.

A command pasted outside cmux and Rex, or more than 5 minutes after Conn gave it, opens a session
Conn does not close.

*Close finished reviews* in [Settings](settings.md#where-sessions-open) turns all of this off, for
self-reviews too. Conn starts these sessions with Claude Code's prompt suggestions off, since a
suggested prompt in the input box looks the same as a draft you typed.

A busy session, or one stopped on a prompt, is never closed. In cmux the close ends the whole
workspace (with `--force`, since cmux refuses otherwise), including a shell in a split pane, so
Conn refuses to close a workspace where another live session runs. In Rex it closes the session's
own block. Inside Conn it stops the session.

The close leaves the worktree, so History's Resume can reopen the session while the PR is open.
After the PR merges or closes, the sweep runs `git worktree remove`, never forced, only when the
worktree is clean, no session works in it, no review file waits to be read, and the repository is
still allowed.

A review running inside Conn when Conn quit is resumed at the next launch (see
[Settings](settings.md)). For 5 minutes after a start, no review is closed as gone, since its
session may still be coming back, and Review is refused for a PR with an open launch.

## When something is missing

- **`gh` not installed or signed in:** until GitHub has been read once, the tab says why and lists
  nothing. After that a failing poll keeps the last list and shows the error.
- **Slack signed out or unreadable:** there is no fallback to every open PR. The page says
  `Slack could not be read` and lists only what another source lists; a PR found only in Slack
  comes back when Slack reads again. With *Every open non-draft PR* on, only the Slack links are
  hidden.
- **Setup, or GitHub off:** the tab is off and says why, and nothing is called on GitHub or Slack.
  Review sessions Conn already launched are still closed when they finish.
- **Every source off:** the page says so and links to Settings.
- **No local clone:** the row says so and Review is disabled. A clone found later is picked up
  without a restart.

A settings change takes effect at once.

## What Conn keeps

Reviews keeps `$CONN_DATA/reviews.json`, readable only by you: one record per PR (its Slack post,
DM link, how it ended, each launch and its review draft), a cursor per channel and for DMs, and the
leads the scans found. Every save also makes the data folder (`~/.config/conn` by default)
owner-only.

- A record is forgotten 14 days after anything last touched it, once the PR has ended and its
  worktree is gone.
- A record of a repository taken off the allowlist is kept, hidden, and shows again when the
  repository is allowed again.
- You can delete the file; the next scan looks back 2 days again.
- A `reviews.json` Conn cannot use is first copied to `reviews.json.unreadable.bak` (never
  overwritten: a later one gets `.unreadable.2.bak` and on), and a new one is started. While the
  file cannot be written, the page says why and Review is refused, since an unsaved launch would
  never be swept.
- An older `reviews.json` (version 1, one repository) is migrated once, when the allowlist is
  first saved, after a copy to `reviews.json.v1.bak`. Records it cannot place under a repository
  are listed on the Settings page (`N old review records conn could not place`), where you can name
  their repository.
- An older Conn reads the new file as empty and replaces it on its next save. Going back after the
  migration loses the records, except in `reviews.json.v1.bak`.

## What Conn writes and posts

All of it:

- `$CONN_DATA/reviews.json`, and the backups above.
- A worktree per launch under `$CONN_DATA/reviews/`, with its `.conn/prompt.md`.
- In your clone's `.git`: `git fetch` of the base branch, `git worktree add` and `prune`, and the
  `.conn/` line in `.git/info/exclude`. The sweep's `git worktree remove`.
- In the worktree, before each launch: removing an old `.conn/review.json`.
- To auto-close a session it launched: closing its cmux workspace with `--force`, its Rex block,
  or stopping it inside Conn.
- One GitHub review per Post review press, and at no other time.

Conn never comments, requests changes or reacts on GitHub or Slack, and nothing launches without a
click. (What My PRs writes is listed on its own page.)

## Environment

- `CONN_REVIEW_CLOSE_MIN`: minutes idle before a session whose review Conn did not just post is
  closed (default 10). Self-reviews use it too.
- `CONN_REVIEW_ME`: your GitHub login, when `gh api user` should not decide it.
- `CONN_REVIEWS_DRY=1`: fixed sample rows in every state, with no `gh`, Slack, files, cmux or Rex.
  Review launches nothing and Post review is refused. With no `settings.json` it starts from the
  dry seed (see [Settings](settings.md)).

Repositories, channels, the DM switch and clone folders come from Settings, never from the
environment.

## Not verified

These were tested only against fakes or dry data, never against the real service:

- a real review session writing `.conn/review.json`, with and without the `/deep-code-review`
  skill (a skill of your own by that name may ask first or post by its own rules);
- a real Post review: whether GitHub accepts the comment lines as Conn places them, and the check
  after an unclear failure;
- reading Slack threads for re-review asks, and the DM search;
- auto-close against a real cmux or inside Conn, for reviews and self-reviews, and a review resumed
  at launch;
- the worktree sweep against real git worktrees;
- the `owner/*` search and the batched reads by number against a private organization (they were
  checked by hand against a public repo);
- the owner-only mode on a real `~/.config/conn` (it was shown on a temporary folder).

Known gaps: a PR that requests you on GitHub but whose Slack post was not found is listed without
a Slack link, and a session cleared with `/clear` after a server restart is no longer auto-closed.
