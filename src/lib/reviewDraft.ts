import type { ReviewDraft, ReviewFinding } from './types.ts'

export type Verdict = 'approve' | 'comment'

export const APPROVE_BLOCKED = 'A ticked P0 or P1 is a blocker: post it as a comment'

const BLOCKERS = ['P0', 'P1']

export const isBlocker = (f: ReviewFinding): boolean => BLOCKERS.includes(f.severity)

export const allTicked = (d: ReviewDraft): number[] => d.findings.map((_, index) => index)

export const approveBlocked = (d: ReviewDraft, ticked: number[]): boolean =>
  ticked.some((index) => {
    const f = d.findings[index]
    return f !== undefined && isBlocker(f)
  })

export const verdictAfter = (d: ReviewDraft, ticked: number[], chosen: Verdict): Verdict => (chosen === 'approve' && approveBlocked(d, ticked) ? 'comment' : chosen)

export const startingVerdict = (d: ReviewDraft): Verdict => (d.verdict === 'approve' ? 'approve' : 'comment')

export function placeNote(f: ReviewFinding): string {
  if (f.inline === true) return ''
  return f.inline === false ? 'outside the diff: goes in the summary' : 'line not checked: goes in the summary'
}

export const firstLine = (body: string): string => body.split('\n').find((line) => line.trim() !== '')?.trim() ?? ''

export function tickedAfter(ticked: number[], index: number, on: boolean): number[] {
  const rest = ticked.filter((t) => t !== index)
  return (on ? [...rest, index] : rest).sort((a, b) => a - b)
}

export const draftId = (d: ReviewDraft): string =>
  JSON.stringify([d.launchAt, d.commit, d.summary, d.verdict, d.findings.map((f) => [f.path, f.line, f.side, f.severity, f.body]), d.dropped])

export function draftKind(d: ReviewDraft): 'posted' | 'unreadable' | 'draft' {
  if (d.postedAt !== null) return 'posted'
  return d.commit === '' && d.findings.length === 0 && d.problems.length > 0 ? 'unreadable' : 'draft'
}
