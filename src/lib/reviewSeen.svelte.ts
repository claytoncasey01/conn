import { markSeen, parseSeen, pruneSeen, type Seen } from './reviewSeen.ts'
import type { ReviewRow } from './types.ts'

const KEY = 'conn.reviews.seen'
const stored = (): Seen => {
  try {
    return parseSeen(localStorage.getItem(KEY))
  } catch {
    return {}
  }
}

export const seen = $state({ map: stored() })

function set(next: Seen) {
  if (next === seen.map) return
  seen.map = next
  try {
    localStorage.setItem(KEY, JSON.stringify(next))
  } catch {}
}

export const markShown = (shown: readonly ReviewRow[]) => set(markSeen(seen.map, shown))

export const pruneShown = (rows: readonly ReviewRow[]) => set(pruneSeen(seen.map, rows))
