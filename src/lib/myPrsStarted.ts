import type { MyPrStatus } from './types.ts'

export interface StartedAt {
  status: MyPrStatus
  round: number
  after?: MyPrStatus
}

export const settleStarted = (at: StartedAt, row: { status: MyPrStatus; round: number }): StartedAt =>
  at.after === undefined && row.round === at.round + 1 ? { ...at, after: row.status } : at

export function startedShows(at: StartedAt | null, row: { status: MyPrStatus; round: number }): boolean {
  if (at === null || row.status === 'running') return false
  if (row.round <= at.round) return row.status === at.status
  return row.round === at.round + 1 && (at.after === undefined || row.status === at.after)
}
