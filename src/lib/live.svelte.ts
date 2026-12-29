import { api } from './api.ts'
import { startStream } from './stream.ts'
import { onSnapshot } from './notify.svelte.ts'
import { answerBody, parseAnswer, parseOpened, type AnswerResult } from './ask.ts'
import { parseEntryAction, type EntryActionResult } from './entryAction.ts'
import { fetchEntry as readEntry } from './entry.ts'
import { repoBody } from './runLegs.ts'
import type { AdvisorChoice } from './advisor.ts'
import type { AgentDetail, HistoryEntry, HistoryList, ResearchModel, RunLayout, SessionDetail, Snapshot, ToolSession, WorkList } from './types.ts'

export const live = $state({ snap: null as Snapshot | null, connected: false, locked: false, now: Date.now() })

let started = false
export function startLive() {
  if (started) return
  started = true
  startStream('/api/events', {
    onState: connected => {
      live.connected = connected
      if (connected) live.locked = false
    },
    onRefused: () => (live.locked = true),
    onData: data => {
      live.snap = JSON.parse(data)
      onSnapshot(live.snap!)
      live.connected = true
    },
  })
  setInterval(() => (live.now = Date.now()), 1000)
}

export const sessionById = (id: string): SessionDetail | undefined => live.snap?.sessions.find(s => s.id === id)

export async function fetchAgent(sessionId: string, agentId: string): Promise<AgentDetail | null> {
  const r = await api(`/api/sessions/${sessionId}/agents/${agentId}`)
  return r.ok ? r.json() : null
}

export async function stopSession(sessionId: string, force: boolean): Promise<{ ok: boolean; busy?: boolean; error?: string }> {
  const r = await api(`/api/sessions/${sessionId}/stop`, {
    method: 'POST',
    headers: { 'x-conn': '1', 'content-type': 'application/json' },
    body: JSON.stringify({ force }),
  })
  const j = await r.json().catch(() => ({}))
  return r.ok ? { ok: true } : { ok: false, busy: !!j.busy, error: j.error ?? `HTTP ${r.status}` }
}

export const maxReplyUnits = 4000

export async function replySession(sessionId: string, text: string): Promise<{ ok: boolean; error?: string }> {
  try {
    const r = await api(`/api/sessions/${sessionId}/reply`, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify({ text }),
    })
    const j = await r.json().catch(() => ({}))
    return r.ok ? { ok: true } : { ok: false, error: j.error ?? `HTTP ${r.status}` }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export async function answerSession(sessionId: string, askId: string, choice: string): Promise<AnswerResult> {
  try {
    const r = await api(`/api/sessions/${sessionId}/answer`, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify(answerBody(askId, choice)),
    })
    return parseAnswer(r.status, await r.json().catch(() => null))
  } catch (e) {
    return { ok: false, unsure: true, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export type Opened = ReturnType<typeof parseOpened>

async function requestOpen(path: string, body?: object): Promise<Opened> {
  try {
    const r = await api(path, {
      method: 'POST',
      headers: { 'x-conn': '1', ...(body && { 'content-type': 'application/json' }) },
      ...(body && { body: JSON.stringify(body) }),
    })
    return parseOpened(r.status, await r.json().catch(() => null))
  } catch {
    return { ok: false, error: 'Couldn’t reach Conn. Check the connection and try again.' }
  }
}

export const openTerminal = (sessionId: string): Promise<Opened> => requestOpen(`/api/sessions/${sessionId}/terminal`)

export const openTool = (row: ToolSession): Promise<Opened> =>
  requestOpen('/api/tools/terminal', { id: row.id, tool: row.tool })

export const work = $state({ list: null as WorkList | null, loading: false })

export interface ActionResult {
  ok: boolean
  error?: string
  needsConfirm?: 'assignee' | 'status'
}

export async function fetchWork(): Promise<void> {
  if (work.loading) return
  work.loading = true
  try {
    const r = await api('/api/work')
    if (r.ok) work.list = await r.json()
    else {
      const j = await r.json().catch(() => ({}))
      failWork(j.error ?? `HTTP ${r.status}`)
    }
  } catch (e) {
    failWork(e instanceof Error ? e.message : 'request failed')
  } finally {
    work.loading = false
  }
}

function failWork(error: string) {
  work.list = work.list
    ? { ...work.list, error }
    : { tickets: [], fetchedAt: null, fetching: false, fetchStartedAt: null, step: null, needsAuth: [], error, truncated: false, projects: [], build: { repos: [], default: null, layout: 'shared' } }
}

async function post(path: string, body: object): Promise<ActionResult> {
  try {
    const r = await api(path, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify(body),
    })
    const j = await r.json().catch(() => ({}))
    return r.ok ? { ok: true } : { ok: false, error: j.error ?? `HTTP ${r.status}`, needsConfirm: j.needsConfirm }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export async function refreshWork(): Promise<ActionResult> {
  const r = await post('/api/work/refresh', {})
  await fetchWork()
  return r
}

export const startRun = (key: string, o: { model: ResearchModel; force?: boolean; repos: string[]; layout?: RunLayout; advisor?: AdvisorChoice }) =>
  post(`/api/work/${key}/start`, o)
export const answerRun = (key: string, answers: Record<string, string>) => post(`/api/runs/${key}/answers`, { answers })
export const openPr = (key: string, repo?: string) => post(`/api/runs/${key}/pr`, repoBody(repo))
export const cancelRun = (key: string) => post(`/api/runs/${key}/cancel`, {})
export const retryRun = (key: string) => post(`/api/runs/${key}/retry`, {})
export const fixChecks = (key: string, repo?: string) => post(`/api/runs/${key}/fix-checks`, repoBody(repo))
export const moveJira = (key: string, status: string) => post(`/api/runs/${key}/jira`, { status })
export const cleanupRun = (key: string, repo?: string) => post(`/api/runs/${key}/cleanup`, repoBody(repo))
export const resumeRun = (key: string, repo?: string) => post(`/api/runs/${key}/resume`, repoBody(repo))

export async function fetchHistory(qs: string): Promise<HistoryList | null> {
  try {
    const r = await api(`/api/history${qs ? `?${qs}` : ''}`)
    return r.ok ? ((await r.json()) as HistoryList) : null
  } catch {
    return null
  }
}

export async function fetchEntry(uuid: string): Promise<HistoryEntry | null> {
  const r = await readEntry(uuid)
  return r.kind === 'ready' ? r.entry : null
}

async function postEntry(path: string, body: object): Promise<EntryActionResult> {
  try {
    const r = await api(path, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify(body),
    })
    return parseEntryAction(r.status, await r.json().catch(() => null))
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export const summarizeEntry = (uuid: string, model?: 'haiku' | 'sonnet') =>
  postEntry(`/api/history/${encodeURIComponent(uuid)}/summary`, model ? { model } : {})

export const resumeEntry = (uuid: string) => postEntry(`/api/history/${encodeURIComponent(uuid)}/resume`, {})
