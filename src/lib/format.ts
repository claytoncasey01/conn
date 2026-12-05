import type { Agent } from './types.ts'

export function dur(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const r = s % 60
  if (h) return `${h}h ${String(m).padStart(2, '0')}m`
  if (m) return `${m}m ${String(r).padStart(2, '0')}s`
  return `${r}s`
}

export const ago = (at: number, now: number) => (at ? `${dur(now - at)} ago` : '—')

export function modelName(id: string): string {
  const m = id.match(/claude-([a-z]+)-(\d+)(?:-(\d+))?/)
  if (!m) return id ? id.toUpperCase() : '—'
  return `${m[1].toUpperCase()} ${m[2]}${m[3] ? '.' + m[3] : ''}`
}

export function usd(n: number): string {
  if (n < 0.005) return '<$0.01'
  return n < 100 ? `$${n.toFixed(2)}` : `$${Math.round(n)}`
}

export const COST_NOTE = 'Estimated from the token counts in the transcripts at list prices, advisor calls included. Plans with included usage, discounts and batch pricing are not modelled.'

export function tokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
  if (n >= 1000) return `${Math.round(n / 1000)}k`
  return String(n)
}

export function modeLabel(mode: string): string {
  switch (mode) {
    case 'auto': return 'AUTO MODE'
    case 'acceptEdits': return 'ACCEPT EDITS'
    case 'plan': return 'PLAN MODE'
    case 'bypassPermissions': return 'BYPASS PERMISSIONS'
    default: return 'DEFAULT'
  }
}

export const agentLabels = (agents: Agent[]): Map<string, string> =>
  new Map(agents.map((a, i) => [a.id, `N-${String(i + 1).padStart(2, '0')}`]))

export const STALLED_MAX_MS = 10 * 60_000
export const STALLED_IN_CALL_MAX_MS = 30 * 60_000
export const LINGER_MS = 20_000
export const RETURN_MS = 5_000

export function visibleAgents(agents: Agent[], now: number, archived = false, waiting?: ReadonlySet<string>): Agent[] {
  const w = (a: Agent) => (waiting?.has(a.id) ? 0 : 1)
  const top = agents.filter(a => a.depth === 1 && (archived || !w(a) || a.status === 'running' || (a.status === 'stalled' ? now - a.lastAt < (a.inCall ? STALLED_IN_CALL_MAX_MS : STALLED_MAX_MS) : now - (a.endedAt ?? a.lastAt) < LINGER_MS)))
  return [...top].sort((a, b) => w(a) - w(b) || (a.status === 'done' ? 1 : 0) - (b.status === 'done' ? 1 : 0) || b.startedAt - a.startedAt)
}

export function switcherOrder(roster: Agent[], waiting?: ReadonlySet<string>): Agent[] {
  const rank = (a: Agent) => (a.id === 'lead' ? 0 : waiting?.has(a.id) ? 1 : a.status === 'running' ? 2 : a.status === 'done' ? 4 : 3)
  return [...roster].sort((a, b) => rank(a) - rank(b))
}

export const agentWaits = (a: Agent, archived = false): boolean =>
  a.status !== 'running' && (a.id === 'lead' || (!archived && a.status === 'done' && a.type === 'teammate'))

export const agentDot = (a: Agent, archived = false): string =>
  a.status === 'running' ? 'var(--info)' : agentWaits(a, archived) ? 'var(--idle)' : a.status === 'done' ? 'var(--ok)' : 'var(--stall)'

export function splitSwitcher(roster: Agent[], selectedId: string | null, now: number, archived = false, waiting?: ReadonlySet<string>): { shown: Agent[]; finished: Agent[] } {
  const folded = (a: Agent) =>
    a.id !== 'lead' &&
    !waiting?.has(a.id) &&
    !(a.type === 'teammate' && !archived) &&
    (a.status === 'done' || (a.status === 'stalled' && now - a.lastAt >= (a.inCall ? STALLED_IN_CALL_MAX_MS : STALLED_MAX_MS)))
  const finishedAt = (a: Agent) => a.endedAt ?? a.lastAt
  return {
    shown: switcherOrder(roster, waiting).filter(a => !folded(a) || a.id === selectedId),
    finished: roster.filter(folded).sort((a, b) => finishedAt(b) - finishedAt(a)),
  }
}

export const agentName = (a: Agent): string =>
  a.id === 'lead' ? 'LEAD' : (a.type === 'general-purpose' || a.type === 'agent' || a.type === 'teammate') && a.description ? a.description : a.type

export function researchModel(m: string): string {
  if (m.startsWith('claude-')) return modelName(m)
  return m === 'sonnet' ? 'SONNET 5.5' : m.toUpperCase()
}

export const branchName = (key: string, title: string): string =>
  key.toLowerCase() + '-' + title.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').split('-').slice(0, 6).join('-')

const MONTHS = ['JAN', 'FEB', 'MAR', 'APR', 'MAY', 'JUN', 'JUL', 'AUG', 'SEP', 'OCT', 'NOV', 'DEC']

export function whenLabel(at: number, now: number): string {
  if (!at) return '—'
  const d = new Date(at)
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  return `${d.getDate()} ${MONTHS[d.getMonth()]}${d.getFullYear() === new Date(now).getFullYear() ? '' : ' ' + d.getFullYear()} ${hm}`
}
