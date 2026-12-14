# History

The History tab is an archive of every Claude Code session once it has ended. Search it, filter by
date, kind, outcome, model, project, repository and branch, and open a session to see what it did.

- **What is archived.** Sessions are checkpointed while they run and archived in full when they
  end; a running session shows in History only once it ends. At startup Conn also imports the
  transcripts Claude Code still has under `~/.claude/projects` (about 30 days by default), so
  History starts with your recent past. The import runs in the background.
- **Where it is kept.** The archive is a SQLite file, `history.db`, in `$CONN_DATA`, readable only
  by you. It holds prompts, recent replies, tool results and summaries, so treat it
  as you would `~/.claude` itself. Deleting it loses only History: sessions whose transcripts still
  exist are imported again, without their summaries, PR links or names.
- **When it cannot be read** (damaged, or written by a newer version), History turns itself off,
  says so, and leaves the file untouched. Sessions and Open work keep working.

## Conversations

Open an entry to read the [recent messages](sessions.md) recorded when Conn archived it.
Older entries show an excerpt with the saved first prompt and final reply. Use **Resume** to
continue the conversation.

## Summaries

Each finished session gets an At a Glance summary of 3 to 5 lines, written by a short `claude` run
with no tools and no MCP servers, one at a time. It runs on Haiku by default and costs a fraction
of a cent to a few cents per session. `CONN_SUMMARY_MODEL` changes the default, and Regenerate on
an entry writes it again with Haiku or Sonnet. A session resumed and ended again is summarised
again. Imported sessions are summarised when you first open them.

## Resume

Resume on an entry continues the same conversation in the session's folder, where Settings say
sessions open: inside Conn (the default), in a new cmux workspace or Rex window, or as a command to
paste. Inside Conn it runs `claude --resume <id>`.

- A session in a review's or a self-review's worktree is resumed with that kind's deny list (see
  [Reviews](reviews.md) and [My PRs](my-prs.md)).
- It is refused while the session runs or was resumed a moment ago.
- It is refused when the folder is no longer safe to start in: it or a folder above it is a link,
  or anyone but you (or your private group) may write it. The message names the part to fix. The
  rule is in [SECURITY.md](../SECURITY.md#sessions-inside-conn). Claude records a session's folder
  by its real path, so a session you started through a link is still resumed.
- A session resumed inside Conn is resumed again at the next launch if it still ran when Conn quit
  (see [Settings](settings.md#where-sessions-open)).

## Environment

- `CONN_DATA` (default `~/.config/conn`).
- `CONN_TRANSCRIPTS`: where Claude Code's transcripts are (default `~/.claude/projects`).
- `CONN_SUMMARY_MODEL`: the summary model (default Haiku).

The PR or ticket filter, and the ticket key on an entry, exist only while Open work is on: a
session named exactly for a key of a listed project counts as a ticket session. With Open work off
the filter is PR and takes a PR number only. `CONN_TICKET_PATTERN` is no longer read: the pattern
comes from the project keys in Settings.
