import type { ReviewRow } from './types.ts'

export type Seen = Record<string, string>

export const waits = (r: ReviewRow): boolean => r.state === 'new' || r.state === 'rereview' || r.state === 'ready'

export const fingerprint = (r: ReviewRow): string => `${r.state}:${r.reAsked ?? ''}`

export const unseenWaiting = (rows: readonly ReviewRow[], seen: Seen): ReviewRow[] => rows.filter((r) => waits(r) && seen[r.key] !== fingerprint(r))

export function markSeen(seen: Seen, shown: readonly ReviewRow[]): Seen {
  let next: Seen | null = null
  for (const r of shown) {
    if (!waits(r) || seen[r.key] === fingerprint(r)) continue
    next ??= { ...seen }
    next[r.key] = fingerprint(r)
  }
  return next ?? seen
}

export function pruneSeen(seen: Seen, rows: readonly ReviewRow[]): Seen {
  const waiting = new Set(rows.filter(waits).map((r) => r.key))
  const keep = Object.keys(seen).filter((n) => waiting.has(n))
  return keep.length === Object.keys(seen).length ? seen : Object.fromEntries(keep.map((n) => [n, seen[n]]))
}

export function parseSeen(raw: string | null): Seen {
  try {
    const v = raw === null ? null : JSON.parse(raw)
    if (typeof v !== 'object' || v === null || Array.isArray(v)) return {}
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, string] => typeof e[1] === 'string'))
  } catch {
    return {}
  }
}
