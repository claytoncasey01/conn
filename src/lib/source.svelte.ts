import { fetchEntry, fetchEntryAgent, type EntryResult } from './entry.ts'
import { fetchAgent, live, sessionById } from './live.svelte.ts'
import { href } from './routes.ts'
import type { AgentDetail, HistoryEntry, SessionDetail } from './types.ts'

export type SourceState = 'loading' | 'ready' | 'missing' | 'error'

export interface SessionSource {
  readonly archived: boolean
  readonly id: string
  session(): SessionDetail | undefined
  now(): number
  connected(): boolean
  state(): SourceState
  error(): string
  agent(aid: string): Promise<AgentDetail | null>
  entry(): HistoryEntry | null
  refresh(): Promise<void>
  href: { overview(): string; agent(aid?: string | null): string; advisor(): string; back(): string }
}

let lastLive: SessionSource | null = null

export function liveSource(sid: string): SessionSource {
  if (lastLive?.id === sid) return lastLive
  lastLive = {
    archived: false,
    id: sid,
    session: () => sessionById(sid),
    now: () => live.now,
    connected: () => live.connected,
    state: () => (!live.snap ? 'loading' : sessionById(sid) ? 'ready' : 'missing'),
    error: () => '',
    agent: aid => fetchAgent(sid, aid),
    entry: () => null,
    refresh: async () => {},
    href: {
      overview: () => href.overview(sid),
      agent: aid => href.agent(sid, aid),
      advisor: () => href.advisor(sid),
      back: () => href.sessions(),
    },
  }
  return lastLive
}

let lastArchived: { src: SessionSource; failed: () => boolean } | null = null

export function archivedSource(uuid: string): SessionSource {
  if (lastArchived?.src.id === uuid && !lastArchived.failed()) return lastArchived.src

  let result = $state.raw<EntryResult | null>(null)
  let failed = false
  const entry = (): HistoryEntry | null => (result?.kind === 'ready' ? result.entry : null)
  let reads = 0
  async function refresh() {
    const mine = ++reads
    const r = await fetchEntry(uuid)
    if (mine !== reads) return
    if (r.kind === 'ready' || !entry()) {
      failed = r.kind === 'error'
      result = r
    }
  }
  void refresh()
  const agents = new Map<string, Promise<AgentDetail | null>>()

  const src: SessionSource = {
    archived: true,
    id: uuid,
    session: () => entry()?.detail,
    now: () => {
      const e = entry()
      return e ? (e.detail.archived?.endedAt ?? e.row.endedAt) : 0
    },
    connected: () => true,
    state: () => result?.kind ?? 'loading',
    error: () => (result?.kind === 'error' ? result.error : ''),
    entry,
    refresh,
    agent: aid => {
      const hit = agents.get(aid)
      if (hit) return hit
      const p = fetchEntryAgent(uuid, aid)
      agents.set(aid, p)
      p.then(page => { if (!page) agents.delete(aid) }, () => agents.delete(aid))
      return p
    },
    href: {
      overview: () => href.entry(uuid),
      agent: aid => href.entryAgent(uuid, aid),
      advisor: () => href.entryAdvisor(uuid),
      back: () => href.history(),
    },
  }
  lastArchived = { src, failed: () => failed }
  return src
}
