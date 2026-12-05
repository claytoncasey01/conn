import { runTerminalSession } from './runTerminal.ts'
import type { PrStatus, Run, RunRepo, SessionSummary } from './types.ts'

export const legsWithCommits = (run: Run): RunRepo[] => run.repos.filter(leg => leg.ahead > 0)

export const legsWithoutPr = (run: Run): RunRepo[] => run.repos.filter(leg => leg.pr === null)

export const prOpenable = (run: Run): boolean => {
  if (run.state === 'building') return true
  if (run.state === 'pr_open') return legsWithoutPr(run).length > 0
  return false
}

export const legNeedsPr = (run: Run, leg: RunRepo): boolean => {
  if (!prOpenable(run)) return false
  if (leg.pr !== null) return false
  return leg.ahead > 0
}

export const legsToOpen = (run: Run): RunRepo[] => run.repos.filter(leg => legNeedsPr(run, leg))

export const canOpenAll = (run: Run): boolean => legsToOpen(run).length > 1

const settled = (s: PrStatus | undefined): boolean => s?.state === 'merged' || s?.state === 'closed'

export const runMerged = (run: Run): boolean => {
  if (run.state !== 'pr_open') return false
  const prs = run.repos.flatMap(leg => (leg.pr ? [leg.pr] : []))
  if (!prs.every(pr => settled(pr.status))) return false
  return prs.some(pr => pr.status?.state === 'merged')
}

export const legChecksFailing = (run: Run, leg: RunRepo): boolean => {
  if (run.state !== 'pr_open') return false
  const s = leg.pr?.status
  if (!s) return false
  if (settled(s)) return false
  return s.checks.state === 'failing'
}

export const legKeptForOthers = (run: Run, leg: RunRepo): boolean => {
  if (run.layout === 'split') return false
  if (leg !== run.repos[0]) return false
  return run.repos.slice(1).some(other => !other.cleaned && other.pr !== null && !settled(other.pr.status))
}

export const legCanClean = (run: Run, leg: RunRepo): boolean => {
  if (run.state !== 'pr_open') return false
  if (!settled(leg.pr?.status)) return false
  if (leg.cleaned) return false
  return !legKeptForOthers(run, leg)
}

export const legHasSessionSlot = (run: Run, leg: RunRepo): boolean => run.layout === 'split' || leg === run.repos[0]

export const legWorker = (run: Run, leg: RunRepo): RunRepo => (run.layout === 'split' ? leg : run.repos[0])

export const legSessionLive = (run: Run, leg: RunRepo, sessions: readonly { name: string; cwd: string }[]): boolean => {
  if (run.repos.length > 1) return sessions.some(x => x.cwd === leg.worktree)
  return sessions.some(x => x.name === run.key || run.repos.some(l => x.cwd === l.worktree))
}

export const legHosted = (run: Run, leg: RunRepo, sessions: readonly SessionSummary[]): SessionSummary | null =>
  runTerminalSession(sessions, { key: run.repos.length > 1 ? null : run.key, worktree: leg.worktree, sessionId: leg.session?.sessionId ?? null })

export const legResumable = (run: Run, leg: RunRepo, live: boolean): boolean => {
  if (!legHasSessionSlot(run, leg)) return false
  if (leg.cleaned) return false
  if (live) return false
  if (run.state === 'pr_open') return true
  return run.state === 'building' && !!leg.claudeSessionId
}

export const legAfterMerge = (run: Run, leg: RunRepo): boolean => {
  if (leg.pr !== null) return false
  if (leg.ahead === 0) return false
  return runMerged(run)
}

export const legPrWarning = (run: Run, leg: RunRepo): string => {
  const s = legWorker(run, leg).session
  if (!s) return ''
  const w: string[] = []
  if (s.status !== 'idle') w.push(s.status === 'waiting' ? 'The session is waiting on a prompt.' : 'The session is still working.')
  if (leg.dirty > 0) w.push(`${leg.dirty} changed file${leg.dirty === 1 ? ' is' : 's are'} not committed and will not be in the PR.`)
  return w.length ? ` ${w.join(' ')}` : ''
}

export const prProgress = (run: Run): { opened: number; wanted: number; merged: number } => ({
  opened: run.repos.filter(leg => leg.pr !== null).length,
  wanted: run.repos.filter(leg => leg.pr !== null || leg.ahead > 0).length,
  merged: run.repos.filter(leg => leg.pr?.status?.state === 'merged').length,
})

const need = (s: PrStatus): number => {
  if (s.checks.state === 'failing') return 0
  if (s.checks.state === 'pending') return 1
  if (s.checks.state === 'none') return 2
  return s.review === 'APPROVED' ? 4 : 3
}

export const runPrStatus = (run: Run): PrStatus | null => {
  if (run.repos.length === 1) return run.repos[0].pr?.status ?? null
  const prs = run.repos.flatMap(leg => (leg.pr ? [leg.pr] : []))
  if (runMerged(run)) return prs.find(pr => pr.status?.state === 'merged')?.status ?? null
  const open = prs.flatMap(pr => (pr.status && !settled(pr.status) ? [pr.status] : []))
  if (open.length === 0) return null
  return open.reduce((worst, s) => (need(s) < need(worst) ? s : worst))
}

export const workSummary = (run: Run): string => {
  const ahead = run.repos.reduce((n, leg) => n + leg.ahead, 0)
  const dirty = run.repos.reduce((n, leg) => n + leg.dirty, 0)
  const text = `${ahead} commits · ${dirty} changed files`
  return run.repos.length > 1 ? `${text} in ${run.repos.length} repositories` : text
}

export const repoBody = (repo?: string): { repo?: string } => (repo ? { repo } : {})
