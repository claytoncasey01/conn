import type { RowThread } from './types.ts'

export const REPLY_LIMIT = 2000

export type ThreadButton = 'POST AND RESOLVE' | 'RESOLVE' | 'RESOLVE ONLY (reply posted)'

export interface PanelState {
  text: string
  button: ThreadButton | null
  readOnly: boolean
  failed: string | null
}

export interface Draft {
  base: string
  text: string
}

export function liveDraft(_t: RowThread, draft: Draft | undefined): string | undefined {
  return draft?.text
}

export function newerProposal(t: RowThread, draft: Draft | undefined): string | null {
  const p = t.proposal
  if (!draft || !p || p.state === 'replied' || p.state === 'posted') return null
  return p.text !== draft.base && p.text !== draft.text ? p.text : null
}

export function overLimit(text: string): boolean {
  return text.length > REPLY_LIMIT
}

export function panelState(t: RowThread, draftText: string | undefined): PanelState {
  const p = t.proposal
  const failed = p?.error ?? null
  if (p?.state === 'replied') return { text: p.text, button: 'RESOLVE ONLY (reply posted)', readOnly: true, failed }
  if (p?.state === 'posted') return { text: p.text, button: null, readOnly: true, failed }
  const text = draftText ?? p?.text ?? ''
  return { text, button: text.trim() === '' ? 'RESOLVE' : 'POST AND RESOLVE', readOnly: false, failed }
}

export function canPress(s: PanelState, busy: boolean): boolean {
  return s.button !== null && !busy && (s.readOnly || !overLimit(s.text))
}

export function threadLabel(t: RowThread): string {
  const where = t.path ? (t.line === null ? t.path : `${t.path}:${t.line}`) : 'on the PR'
  return `${t.by || 'unknown author'} · ${where}`
}

export function ignoredNote(n: number | undefined): string | null {
  if (!n || n <= 0) return null
  return `${n} proposed ${n === 1 ? 'reply was' : 'replies were'} ignored: the session's replies file named a thread that is not an unresolved thread of this PR, or the entry was a repeat, not text, over 2,000 characters, or past the 50 conn takes from one file.`
}

export function nextFocus(ids: readonly string[], from: string, usable: (id: string) => boolean): string | null {
  const i = ids.indexOf(from)
  const order = i === -1 ? ids : [...ids.slice(i + 1), ...ids.slice(0, i)]
  return order.find(id => id !== from && usable(id)) ?? null
}
