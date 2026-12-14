import { isActive, matches, repoGroups, type Group, type Selection } from './filters.ts'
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

export const sessionGroups = (sessions: SessionSummary[], sel: Selection): Group<SessionSummary>[] => {
  const labels = new Set(sessions.map((s) => modelLabel(s.model)))
  for (const id of sel.model ?? []) labels.add(id)
  return [
    statusGroup(),
    {
      id: 'kind',
      label: 'Kind',
      chips: [
        { id: 'build', label: kindLabel('build'), test: (s) => s.kind === 'build' },
        { id: 'adhoc', label: kindLabel('adhoc'), test: (s) => s.kind === 'adhoc' },
        { id: 'review', label: kindLabel('review'), test: (s) => s.kind === 'review' },
        { id: 'selfreview', label: kindLabel('selfreview'), test: (s) => s.kind === 'selfreview' },
      ],
    },
    {
      id: 'pr',
      label: 'Has PR',
      chips: [
        { id: 'has', label: 'Has PR', test: (s) => !!s.pr },
        { id: 'none', label: 'No PR', test: (s) => !s.pr },
      ],
    },
    {
      id: 'model',
      label: 'Model',
      chips: [...labels].sort().map((id) => ({ id, label: id.charAt(0) + id.slice(1).toLowerCase(), test: (s: SessionSummary) => modelLabel(s.model) === id })),
    },
    ...repoGroups(sessions, sel),
  ]
}

export const emptyState = (total: number, shown: number, sel: Selection): 'no-sessions' | 'filtered-out' | null => {
  if (shown > 0) return null
  if (total === 0) return 'no-sessions'
  return isActive(sel) ? 'filtered-out' : null
}

// A tool card has only a status and a repository, so a filter on anything else leaves none.
export const shownTools = (tools: ToolSession[], sel: Selection): ToolSession[] => {
  const groups: Group<ToolSession>[] = [statusGroup(), ...repoGroups(tools, sel)]
  const own = new Set(groups.map((g) => g.id))
  if (Object.entries(sel).some(([id, chips]) => !own.has(id) && chips.length > 0)) return []
  return tools.filter((t) => matches(t, groups, sel))
}
