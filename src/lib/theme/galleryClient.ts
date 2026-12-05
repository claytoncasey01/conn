import { api } from '../api.ts'
import type { IndexEntry } from './galleryTypes.ts'
import type { GalleryAnswer } from './galleryTypes.ts'
import { parseEntryAction } from '../entryAction.ts'

const message = (e: unknown) => (e instanceof Error ? e.message : 'request failed')
const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

const failed = (error: string): GalleryAnswer => ({ enabled: true, repo: null, themes: [], error })

export async function loadGallery(): Promise<GalleryAnswer> {
  try {
    const r = await api('/api/gallery')
    const body: unknown = await r.json().catch(() => null)
    if (!r.ok) return failed(isObject(body) && typeof body.error === 'string' && body.error ? body.error : `HTTP ${r.status}`)
    if (!isObject(body) || typeof body.enabled !== 'boolean' || !Array.isArray(body.themes)) return failed('the gallery answered with something unexpected')
    const themes = (body.themes as unknown[]).filter((t): t is IndexEntry => isObject(t) && typeof t.id === 'string' && typeof t.commit === 'string' && typeof t.version === 'string' && isObject(t.manifest) && t.manifest.id === t.id)
    const dropped = body.themes.length - themes.length
    return { ...(body as unknown as GalleryAnswer), themes, ...(dropped > 0 && { dropped: (typeof body.dropped === 'number' ? body.dropped : 0) + dropped }) }
  } catch (e) {
    return failed(message(e))
  }
}

async function send(path: string, id: string): Promise<{ ok: boolean; error?: string }> {
  try {
    const r = await api(path, {
      method: 'POST',
      headers: { 'x-conn': '1', 'content-type': 'application/json' },
      body: JSON.stringify({ id }),
    })
    const { ok, error } = parseEntryAction(r.status, await r.json().catch(() => null))
    return { ok, ...(error && { error }) }
  } catch (e) {
    return { ok: false, error: message(e) }
  }
}

export const installTheme = (id: string) => send('/api/gallery/install', id)

export const uninstallTheme = (id: string) => send('/api/gallery/uninstall', id)
