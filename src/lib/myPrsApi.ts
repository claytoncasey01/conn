import { withAdvisor, type AdvisorPick } from './advisor.ts'
import { api } from './api.ts'
import { parseEntryAction } from './entryAction.ts'
import type { ReviewStartResult } from './reviewsApi.ts'

export async function startSelf(repo: string, number: number, model: 'sonnet' | 'opus', advisor: AdvisorPick = ''): Promise<ReviewStartResult> {
  try {
    const r = await api('/api/myprs/start', {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify(withAdvisor({ repo, number, model }, advisor)),
    })
    const { ok, error, manualCommand, note } = parseEntryAction(r.status, await r.json().catch(() => null))
    return { ok, ...(error && { error }), ...(manualCommand && { manualCommand }), ...(note && { note }) }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export async function refreshMyPrs(): Promise<{ ok: boolean; error?: string; seq?: number }> {
  try {
    const r = await api('/api/myprs/refresh', { method: 'POST', headers: { 'x-conn': '1' } })
    const body = await r.json().catch(() => null)
    const { ok, error } = parseEntryAction(r.status, body)
    const seq = (body as { seq?: unknown } | null)?.seq
    return { ok, ...(error && { error }), ...(ok && typeof seq === 'number' && Number.isFinite(seq) && { seq }) }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}

export async function postThread(repo: string, number: number, threadId: string, text: string): Promise<{ ok: boolean; error?: string }> {
  try {
    const r = await api('/api/myprs/thread', {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify({ repo, number, threadId, text }),
    })
    const { ok, error } = parseEntryAction(r.status, await r.json().catch(() => null))
    return { ok, ...(error && { error }) }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'request failed' }
  }
}
