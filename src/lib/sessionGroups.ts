import { isActive, repoGroups, type Group, type Selection } from './filters.ts'
import { modelName } from './format.ts'
import { kindLabel } from './kindLabel.ts'
import type { SessionStatus, SessionSummary, ToolSession } from './types.ts'

const modelLabel = (model: string): string => (model ? modelName(model) : 'UNKNOWN')

const statusGroup = <T extends { status: SessionStatus }>(): Group<T> => ({
  id: 'status',
  label: 'Status',
  chips: [
    { id: 'needs', label: 'Needs input', test: (s) => s.status === 'waiting' },
    { id: 'live', label: 'Live', test: (s) => s.status === 'busy' },
    { id: 'idle', label: 'Idle', test: (s) => s.status === 'idle' },
  ],
})

type Session = SessionSummary | ToolSession

export const sessionGroups = (rows: Session[], sel: Selection): Group<Session>[] => {
  const sessions = rows.filter(row => 'model' in row)
  const labels = new Set(sessions.map((s) => modelLabel(s.model)))
  for (const id of sel.model ?? []) labels.add(id)
  const specific: Group<Session>[] = [
    {
      id: 'kind',
      label: 'Kind',
      chips: [
        { id: 'build', label: kindLabel('build'), test: (s) => 'kind' in s && s.kind === 'build' },
        { id: 'adhoc', label: kindLabel('adhoc'), test: (s) => 'kind' in s && s.kind === 'adhoc' },
        { id: 'review', label: kindLabel('review'), test: (s) => 'kind' in s && s.kind === 'review' },
        { id: 'selfreview', label: kindLabel('selfreview'), test: (s) => 'kind' in s && s.kind === 'selfreview' },
      ],
    },
    {
      id: 'pr',
      label: 'Has PR',
      chips: [
        { id: 'has', label: 'Has PR', test: (s) => 'pr' in s && !!s.pr },
        { id: 'none', label: 'No PR', test: (s) => 'pr' in s && !s.pr },
      ],
    },
    {
      id: 'model',
      label: 'Model',
      chips: [...labels].sort().map((id) => ({ id, label: id.charAt(0) + id.slice(1).toLowerCase(), test: (s: Session) => 'model' in s && modelLabel(s.model) === id })),
    },
  ]
  return [
    statusGroup(),
    ...specific.filter(group => sessions.length || !rows.length || sel[group.id]),
    ...repoGroups(rows, sel),
  ]
}

export const emptyState = (total: number, shown: number, sel: Selection): 'no-sessions' | 'filtered-out' | null => {
  if (shown > 0) return null
  if (total === 0) return 'no-sessions'
  return isActive(sel) ? 'filtered-out' : null
}
