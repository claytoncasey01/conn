// Everything read from the store is untrusted text: every field is checked,
// and a bad one falls back.
import type { Mode, ModeSetting } from './types.ts'

export const DEFAULT_ID = 'default'
export const FALLBACK_ID = 'default'
export const KEYS = { choice: 'conn.theme', css: (id: string) => `conn.theme.css.${id}`, cssOk: 'conn.theme.cssOk' }

export type Reader = Pick<Storage, 'getItem'>
export type Store = Pick<Storage, 'getItem' | 'setItem'>

export type CacheEntry = {
  css: string
  attrs: { motion: string; led: string; glass: string }
  only: Mode | null
  cssUrl: string | null
  sheet: string | null
  fontsUrl: string | null
}

export const SHEET_CHARS_MAX = 262144
export type Choice = {
  id: string
  mode: ModeSetting
  accent: { name: string; hue: number; chroma: number } | null
  variant: string | null
  effects: 'auto' | 'on' | 'off'
}

export const ID = /^[a-z0-9][a-z0-9-]{0,39}$/
// The only hrefs the boot script puts in a <link>; the cache is localStorage,
// so both are checked at every read.
export const CSS_HREF = /^\/api\/themes\/[a-z0-9-]+\/theme\.css\?v=[0-9a-f]{64}$/
export const FONTS_HREF = /^https:\/\/fonts\.googleapis\.com\/css2\?family=(?:Chakra\+Petch|JetBrains\+Mono|IBM\+Plex\+Sans|IBM\+Plex\+Mono|Share\+Tech\+Mono):wght@[0-9;]{1,40}(&family=(?:Chakra\+Petch|JetBrains\+Mono|IBM\+Plex\+Sans|IBM\+Plex\+Mono|Share\+Tech\+Mono):wght@[0-9;]{1,40}){0,7}&display=swap$/
export const MODES = ['light', 'dark', 'system']
const EFFECTS = ['auto', 'on', 'off']
const ATTRS = { motion: ['calm', 'power'], led: ['circle', 'diamond', 'square'], glass: ['on', 'off'] }

const defaults = (): Choice => ({ id: DEFAULT_ID, mode: 'system', accent: null, variant: null, effects: 'auto' })
const obj = (v: unknown): Record<string, unknown> | null => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null)
const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v)

function read(s: Reader | null, key: string): unknown {
  try {
    const t = s?.getItem(key)
    return typeof t === 'string' ? JSON.parse(t) : null
  } catch {
    return null
  }
}

export function accentOf(v: unknown): Choice['accent'] {
  const a = obj(v)
  if (!a || typeof a.name !== 'string' || a.name.length > 32 || !num(a.hue) || !num(a.chroma)) return null
  return { name: a.name, hue: ((a.hue % 360) + 360) % 360, chroma: Math.min(0.4, Math.max(0, a.chroma)) }
}

export function readChoice(s: Reader | null): Choice {
  const c = obj(read(s, KEYS.choice))
  const d = defaults()
  if (!c) return d
  return {
    id: typeof c.id === 'string' && ID.test(c.id) ? c.id : d.id,
    mode: typeof c.mode === 'string' && MODES.includes(c.mode) ? (c.mode as ModeSetting) : d.mode,
    accent: accentOf(c.accent),
    variant: typeof c.variant === 'string' && c.variant.length <= 40 ? c.variant : null,
    effects: typeof c.effects === 'string' && EFFECTS.includes(c.effects) ? (c.effects as Choice['effects']) : d.effects,
  }
}

export function writeChoice(s: Store | null, c: Choice): void {
  try {
    s?.setItem(KEYS.choice, JSON.stringify(c))
  } catch {
  }
}

export function readCache(s: Reader | null, id: string): CacheEntry | null {
  const e = obj(read(s, KEYS.css(id)))
  const a = obj(e?.attrs)
  if (!e || !a || typeof e.css !== 'string' || /url\(|@import|expression/i.test(e.css)) return null
  const okAttr = (k: keyof typeof ATTRS) => typeof a[k] === 'string' && ATTRS[k].includes(a[k] as string)
  if (!okAttr('motion') || !okAttr('led') || !okAttr('glass')) return null
  if (e.only !== null && e.only !== 'light' && e.only !== 'dark') return null
  const urlOk = typeof e.cssUrl === 'string' && e.cssUrl.startsWith(`/api/themes/${id}/`) && CSS_HREF.test(e.cssUrl)
  const sheetOk = urlOk && typeof e.sheet === 'string' && e.sheet.length <= SHEET_CHARS_MAX
  const cssUrl = sheetOk ? (e.cssUrl as string) : null
  const sheet = sheetOk ? (e.sheet as string) : null
  const fontsUrl = typeof e.fontsUrl === 'string' && FONTS_HREF.test(e.fontsUrl) ? e.fontsUrl : null
  return { css: e.css, attrs: { motion: a.motion as string, led: a.led as string, glass: a.glass as string }, only: e.only, cssUrl, sheet, fontsUrl }
}

export function writeCache(s: Store | null, id: string, e: CacheEntry): void {
  try {
    s?.setItem(KEYS.css(id), JSON.stringify(e))
  } catch {
  }
}

export function removeCache(s: Pick<Storage, 'removeItem'> | null, id: string): void {
  try {
    s?.removeItem(KEYS.css(id))
  } catch {
  }
}

export type Pin = { id?: string; mode?: ModeSetting }
export function readPin(search: string): Pin | null {
  const q: Record<string, string> = {}
  try {
    for (const p of search.slice(1).split('&')) {
      const [k, v] = p.split('=')
      if (k === 'theme' || k === 'mode') q[k] = v
    }
  } catch {
    return null
  }
  const pin: Pin = {}
  if (typeof q.theme === 'string' && ID.test(q.theme)) pin.id = q.theme
  if (typeof q.mode === 'string' && MODES.includes(q.mode)) pin.mode = q.mode as ModeSetting
  return pin.id || pin.mode ? pin : null
}

export const withPin = (c: Choice, p: Pin | null): Choice => (p ? { ...c, ...p } : c)
