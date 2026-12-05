import { withAdvisor, type AdvisorChoice, type AdvisorPick } from './advisor.ts'
import { api } from './api.ts'

export const NEW_SESSION_PATH = '/api/sessions/new'
export const NAME_BYTES_MAX = 256

export const nameTooLong = (name: string): boolean => new TextEncoder().encode(name.trim()).length > NAME_BYTES_MAX

export interface NewSessionChoices {
  repos: string[]
  where: string
  dry: boolean
}

export interface NewSessionResult {
  ok: boolean
  id?: string
  dry?: boolean
  command?: string
  error?: string
  manualCommand?: string
  note?: string
}

const str = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
const record = (body: unknown) => (body && typeof body === 'object' ? body : {}) as Record<string, unknown>

export function parseChoices(status: number, body: unknown): NewSessionChoices | { error: string } {
  const j = record(body)
  if (status < 200 || status >= 300) return { error: str(j.error) ?? `HTTP ${status}` }
  const repos = Array.isArray(j.repos) ? j.repos.filter((r): r is string => typeof r === 'string') : []
  return { repos, where: str(j.where) ?? '', dry: j.dry === true }
}

export function parseStarted(status: number, body: unknown): NewSessionResult {
  const j = record(body)
  if (status < 200 || status >= 300) return { ok: false, error: str(j.error) ?? `HTTP ${status}` }
  if (j.ok !== true) {
    const manualCommand = str(j.manualCommand)
    return { ok: false, error: str(j.error) ?? 'the session did not start', ...(manualCommand && { manualCommand }) }
  }
  const out: NewSessionResult = { ok: true }
  const id = str(j.id)
  if (id) out.id = id
  const note = str(j.note)
  if (note) out.note = note
  if (j.dry === true) {
    out.dry = true
    const command = str(j.command)
    if (command) out.command = command
  }
  return out
}

export function startBody(repo: string, name: string, advisor: AdvisorPick = ''): { repo: string; name?: string; advisor?: AdvisorChoice } {
  const trimmed = name.trim()
  return withAdvisor(trimmed ? { repo, name: trimmed } : { repo }, advisor)
}

export const emptyHint = (where: string | null): 'new-session' | 'terminal' => (where === 'inside' ? 'new-session' : 'terminal')

export async function fetchChoices(): Promise<NewSessionChoices | { error: string }> {
  try {
    const r = await api(NEW_SESSION_PATH)
    return parseChoices(r.status, await r.json().catch(() => null))
  } catch (e) {
    return { error: e instanceof Error ? e.message : 'request failed' }
  }
}

export async function startSession(repo: string, name: string, advisor: AdvisorPick = ''): Promise<NewSessionResult> {
  try {
    const r = await api(NEW_SESSION_PATH, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify(startBody(repo, name, advisor)),
    })
    return parseStarted(r.status, await r.json().catch(() => null))
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}
