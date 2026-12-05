import type { SessionSummary } from './types.ts'

type Run = { key: string | null; worktree: string; sessionId: string | null }

export function runTerminalSession(sessions: readonly SessionSummary[], run: Run): SessionSummary | null {
  if (run.sessionId !== null) {
    const own = sessions.find(each => each.id === run.sessionId)
    if (own) return own.hosted ? own : null
  }
  const matching = sessions.filter(each => each.hosted).filter(each => (run.key !== null && each.name === run.key) || each.cwd === run.worktree)
  return matching.length === 1 ? matching[0] : null
}
