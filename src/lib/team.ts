import type { Agent, SessionSummary, SessionTeam } from './types.ts'

export const TEAMMATE_LABEL = 'TEAMMATE'

export const TEAMMATE_COLORS = { fg: 'var(--teammate)', border: 'color-mix(in oklch, var(--teammate) 50%, transparent)', bg: 'color-mix(in oklch, var(--teammate) 12%, transparent)' }

export const isTeammateAgent = (a: Pick<Agent, 'type'>): boolean => a.type === 'teammate'

export const ownRows = <T extends { team?: SessionTeam | null }>(rows: T[]): T[] => rows.filter(r => !r.team?.leadId)

export function fleetTotals(sessions: (Pick<SessionSummary, 'agentsRunning' | 'advisorCalls' | 'costUsd' | 'pr'> & { team?: SessionTeam | null })[]) {
  const own = ownRows(sessions)
  return {
    sessions: sessions.length,
    agents: own.reduce((n, s) => n + s.agentsRunning, 0),
    advisor: own.reduce((n, s) => n + s.advisorCalls, 0),
    prs: new Set(sessions.flatMap(s => (s.pr ? [s.pr.number] : []))).size,
    cost: own.reduce((n, s) => n + s.costUsd, 0),
  }
}
