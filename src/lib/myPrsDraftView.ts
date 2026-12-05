import type { MyPrRow, MyPrStatus } from './types.ts'

const LABEL: Record<MyPrStatus, string> = {
  'no-clone': 'No local clone',
  fork: 'Fork PR',
  'draft-pr': 'Draft PR',
  running: 'Session running',
  waiting: 'Waiting for Greptile',
  findings: 'Findings to fix',
  ready: 'Clean, draft ready',
  'draft-failed': 'Draft failed',
  idle: 'Idle',
}

export function statusText(row: MyPrRow): string {
  const open = row.openBot + row.openHuman
  if (row.status === 'findings') return `${open} ${open === 1 ? 'finding' : 'findings'} to fix`
  if (row.status === 'no-clone') return `No local clone of ${row.repo}`
  if (row.status === 'ready' && row.slackDraft?.state !== 'saved') return row.draftOff ? 'Clean' : 'Clean, drafting…'
  return LABEL[row.status] ?? LABEL.idle
}

export type DraftView =
  | { kind: 'none' }
  | { kind: 'saved'; stale: boolean }
  | { kind: 'failed'; retryAt: number | null; byHand: boolean; stale: boolean }

export function draftView(row: MyPrRow): DraftView {
  const d = row.slackDraft
  if (!d) return { kind: 'none' }
  const stale = row.status === 'findings'
  if (d.state === 'saved') return { kind: 'saved', stale }
  const live = row.status === 'draft-failed'
  const retryAt = live ? (row.draftRetryAt ?? null) : null
  return { kind: 'failed', retryAt, byHand: live && retryAt === null, stale }
}

export const clock = (at: number): string => {
  const d = new Date(at)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
