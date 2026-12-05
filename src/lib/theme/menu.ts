import { needsConsent } from './consent.ts'
import { pick } from './resolve.ts'
import type { Pin } from './storage.ts'
import type { ModeSetting, ThemeEntry, ThemeSource } from './types.ts'

export type MenuTheme = {
  key: string
  id: string
  source: ThemeSource
  label: string
  disabled: boolean
  hint: string | null
  customCss: boolean
  cssSha256: string | null
  active: boolean
}

export type MenuModel = {
  themes: MenuTheme[]
  modeEnabled: boolean
  accent: 'free' | 'variants' | 'none'
  variants: string[]
}

export function menuModel(list: ThemeEntry[], activeId: string): MenuModel {
  const on = pick(list, activeId)
  const seen = new Map<string, number>()
  const unique = (k: string) => {
    const n = seen.get(k) ?? 0
    seen.set(k, n + 1)
    return n ? `${k}#${n}` : k
  }
  const themes = list.map((e): MenuTheme => ({
    key: unique(`${e.source}:${e.id}`),
    id: e.id,
    source: e.source,
    label: e.manifest?.name ?? e.id,
    disabled: e.invalid !== undefined,
    hint: e.invalid ?? null,
    customCss: e.source === 'user' && e.hasCss,
    cssSha256: e.cssSha256,
    active: e === on,
  }))
  const a = on?.manifest.accent
  const variants = typeof a === 'object' ? [...new Set(a.variants.map((v) => v.name))] : []
  return {
    themes,
    modeEnabled: !on || on.manifest.modes.length > 1,
    accent: a === 'free' ? 'free' : variants.length ? 'variants' : 'none',
    variants,
  }
}

export const shownVariant = (variants: string[], stored: string | null): string | null =>
  stored !== null && variants.includes(stored) ? stored : (variants[0] ?? null)

export function needsReview(model: MenuModel, list: ThemeEntry[], accepted: Record<string, string>): MenuTheme | null {
  const row = model.themes.find((t) => t.active)
  if (!row?.customCss) return null
  const e = pick(list, row.id)
  return e && needsConsent(e, accepted) ? row : null
}

export type Pending = { id: string; label: string; sha: string | null }
export type Accept = 'ok' | 'changed' | 'gone'

export function canAccept(p: Pending, list: ThemeEntry[]): Accept {
  const e = pick(list, p.id)
  if (!e) return 'gone'
  return e.source === 'user' && e.hasCss && e.cssSha256 !== null && e.cssSha256 === p.sha ? 'ok' : 'changed'
}

export function pinNote(pin: Pin | null, shown: { theme: string; mode: ModeSetting }, saved: { id: string; theme: string; mode: ModeSetting }): string | null {
  const id = pin?.id !== undefined && pin.id !== saved.id
  const mode = pin?.mode !== undefined && pin.mode !== saved.mode
  const tail = 'Changing a setting here goes back to your saved'
  if (id && mode) return `The link you opened shows ${shown.theme} in ${shown.mode} mode. ${tail} choice, ${saved.theme} in ${saved.mode} mode.`
  if (id) return `The link you opened shows ${shown.theme}. ${tail} theme, ${saved.theme}.`
  if (mode) return `The link you opened shows ${shown.mode} mode. ${tail} mode, ${saved.mode}.`
  return null
}
