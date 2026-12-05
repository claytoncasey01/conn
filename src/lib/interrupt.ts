import { api } from './api.ts'
import { SESSION_ID, type Phase } from './terminal.ts'

/** A second Ctrl-C soon after the first makes claude quit. */
export const INTERRUPT_REPEAT_MS = 3000

export const INTERRUPT_HELP = `Sends Ctrl-C to the program. A second press within ${INTERRUPT_REPEAT_MS / 1000} seconds is not sent: two could make it quit`

export const interruptOffered = (view: { phase: Phase }): boolean => view.phase === 'closed'

export const INTERRUPT_SENT = `Ctrl-C sent. Another press within ${INTERRUPT_REPEAT_MS / 1000} seconds is not sent`

export const interruptOnRow = (row: { hosted?: boolean; exitCode?: number }): boolean => row.hosted === true && row.exitCode === undefined

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

export async function interruptSession(id: string): Promise<{ ok: true } | { ok: false; error: string }> {
  if (!SESSION_ID.test(id)) return { ok: false, error: 'not a hosted session' }
  try {
    const r = await api(`/api/term/${id}/interrupt`, { method: 'POST', headers: { 'x-conn': '1' } })
    if (r.ok) return { ok: true }
    const body: unknown = await r.json().catch(() => null)
    return { ok: false, error: isObj(body) && typeof body.error === 'string' && body.error ? body.error : `HTTP ${r.status}` }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}
