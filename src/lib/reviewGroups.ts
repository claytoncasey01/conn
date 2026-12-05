import { repoGroups, type Group, type Selection } from './filters.ts'
import { unseenWaiting, type Seen } from './reviewSeen.ts'
import type { ReviewRow, ReviewState, ReviewsView } from './types.ts'

const STATUS: [ReviewState, string][] = [
  ['new', 'New'],
  ['reviewing', 'Reviewing'],
  ['waiting', 'Waiting'],
  ['rereview', 'Re-review'],
  ['ready', 'Review ready'],
  ['done', 'Done'],
]

export const reviewGroups = (rows: ReviewRow[], sel: Selection): Group<ReviewRow>[] => {
  const authors = new Set(rows.map((r) => r.author))
  for (const id of sel.author ?? []) authors.add(id)
  return [
    {
      id: 'status',
      label: 'Status',
      chips: STATUS.map(([id, label]) => ({ id, label, test: (r: ReviewRow) => r.state === id })),
    },
    {
      id: 'author',
      label: 'Author',
      chips: [...authors].sort((a, b) => a.localeCompare(b)).map((a) => ({ id: a, label: a, test: (r: ReviewRow) => r.author === a })),
    },
    ...repoGroups(rows, sel),
  ]
}

export const badgeCount = (view: ReviewsView | undefined, seen: Seen = {}): number => unseenWaiting(view?.rows ?? [], seen).length

export const safeUrl = (u: string | null): string | null => (u !== null && u.startsWith('https://') ? u : null)
