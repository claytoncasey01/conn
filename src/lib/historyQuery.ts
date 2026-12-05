import { repoBarGroups, type BarGroup, type Selection } from './filters.ts'
import { modelName } from './format.ts'
import { kindLabel } from './kindLabel.ts'

export interface HistoryInputs {
  text: string
  ref: string
  branch?: string
  minCost: string
  from?: string
  to?: string
}

const enc = encodeURIComponent

const day = (s: string | undefined): string | null => {
  const t = s?.trim()
  const m = t && /^(\d{4})-(\d{2})-(\d{2})$/.exec(t)
  if (!m) return null
  const [y, mo, d] = [Number(m[1]), Number(m[2]) - 1, Number(m[3])]
  const at = new Date(y, mo, d)
  return at.getFullYear() === y && at.getMonth() === mo && at.getDate() === d ? t : null
}

const RANGES = ['today', '7d', '30d', 'custom']
const LISTS = ['kind', 'outcome', 'model', 'project', 'repo'] as const
const PARAM: Record<(typeof LISTS)[number], string> = { kind: 'kind', outcome: 'outcome', model: 'model', project: 'project', repo: 'repos' }

export const historyQueryString = (sel: Selection, o: HistoryInputs): string => {
  const parts: string[] = []
  const range = (Object.hasOwn(sel, 'range') ? sel.range : []).find(id => RANGES.includes(id))
  if (range) {
    parts.push(`range=${range}`)
    if (range === 'custom') {
      const from = day(o.from), to = day(o.to)
      if (from) parts.push(`from=${from}`)
      if (to) parts.push(`to=${to}`)
    }
  }
  for (const g of LISTS) {
    const ids = (Object.hasOwn(sel, g) ? sel[g] : []).filter(id => id !== '')
    if (ids.length) parts.push(`${PARAM[g]}=${ids.map(enc).join(',')}`)
  }
  const text = o.text.trim()
  if (text) parts.push(`q=${enc(text)}`)
  const ref = o.ref.trim()
  if (ref) parts.push(`ref=${enc(ref)}`)
  const branch = o.branch?.trim()
  if (branch) parts.push(`branch=${enc(branch)}`)
  const cost = o.minCost.trim()
  if (/^(\d+\.?\d*|\.\d+)$/.test(cost) && Number.isFinite(Number(cost))) parts.push(`minCost=${cost}`)
  return parts.join('&')
}

const KINDS = ['build', 'adhoc', 'review', 'selfreview'] as const
const OUTCOMES = ['merged', 'PR opened', 'ended']

const rangeGroup: BarGroup = {
  id: 'range',
  label: 'When',
  exclusive: true,
  chips: [
    { id: 'today', label: 'Today' },
    { id: '7d', label: '7 days' },
    { id: '30d', label: '30 days' },
    { id: 'custom', label: 'Custom' },
  ],
}

export const PROJECT_CAP = 8

export const historyBar = (counts: Record<string, Record<string, number>>, models: string[], sel: Selection, projects: string[] = [], repos: string[] = []): BarGroup[] => {
  const n = (g: string, id: string) => (Object.hasOwn(counts, g) && Object.hasOwn(counts[g], id) ? counts[g][id] : 0)
  const picked = (g: string) => (Object.hasOwn(sel, g) ? sel[g] : [])
  const values = (g: string, base: string[]) => [...new Set([...base, ...Object.keys(counts[g] ?? {}), ...picked(g)])].filter(id => id !== '')
  return [
    rangeGroup,
    { id: 'kind', label: 'Kind', chips: KINDS.map((id) => ({ id, label: kindLabel(id), count: n('kind', id) })) },
    { id: 'outcome', label: 'Outcome', chips: values('outcome', OUTCOMES).map(id => ({ id, label: id, count: n('outcome', id) })) },
    { id: 'model', label: 'Model', chips: values('model', models).sort().map(id => ({ id, label: modelName(id), count: n('model', id) })) },
    { id: 'project', label: 'Project', cap: PROJECT_CAP, chips: values('project', projects).sort().map(id => ({ id, label: id, count: n('project', id) })) },
    ...repoBarGroups(repos, Object.hasOwn(counts, 'repo') ? counts.repo : {}, picked('repo'), PROJECT_CAP),
  ]
}

export const MAX_PAGE = 500

export const appendRows = <T extends { id: string }>(shown: T[], more: T[]): T[] => {
  const seen = new Set(shown.map(r => r.id))
  const out = [...shown]
  for (const r of more) if (!seen.has(r.id)) (seen.add(r.id), out.push(r))
  return out
}

export const refreshLimit = (loaded: number, page: number): number => Math.min(Math.max(loaded, page), MAX_PAGE)
