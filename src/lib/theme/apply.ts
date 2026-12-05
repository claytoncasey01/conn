import { needsConsent } from './consent.ts'
import { fontsHref } from './fonts.ts'
import { pick } from './resolve.ts'
import type { Resolved } from './resolve.ts'
import { accentOf, FALLBACK_ID } from './storage.ts'
import type { CacheEntry, Choice } from './storage.ts'
import type { ThemeEntry } from './types.ts'

export type Dom = {
  setAttr(name: string, v: string): void
  style(css: string | null): void
  link(id: string, href: string | null): void
  sheet(css: string | null): void
}

export const IDS = { style: 'conn-theme', fallback: 'conn-theme-fallback', fonts: 'conn-theme-fonts', css: 'conn-theme-css' }

// A link cannot send the secret, so the page reads the stylesheet text with a
// request and applies it.
export function applyResolved(dom: Dom, r: Resolved, sheet: string | null): void {
  dom.setAttr('data-theme', r.entry.id)
  dom.setAttr('data-mode', r.mode)
  dom.setAttr('data-motion', r.attrs.motion)
  dom.setAttr('data-led', r.attrs.led)
  dom.setAttr('data-glass', r.attrs.glass)
  dom.style(r.css)
  dom.link(IDS.fonts, fontsHref(r.fonts))
  dom.sheet(r.cssUrl === null ? null : sheet)
}

export function cacheEntryOf(r: Resolved, sheet: string | null): CacheEntry {
  const kept = r.cssUrl !== null && sheet !== null
  return {
    css: r.css,
    attrs: r.attrs,
    only: r.only,
    cssUrl: kept ? r.cssUrl : null,
    sheet: kept ? sheet : null,
    fontsUrl: fontsHref(r.fonts),
  }
}

export function reconcile(list: ThemeEntry[], choice: Choice): { choice: Choice; dropCache: string | null } {
  if (choice.id === FALLBACK_ID || pick(list, choice.id)) return { choice, dropCache: null }
  return { choice: { ...choice, id: FALLBACK_ID, variant: null }, dropCache: choice.id }
}

export type Select = { kind: 'apply'; choice: Choice } | { kind: 'consent' } | { kind: 'none' }

export function select(list: ThemeEntry[], choice: Choice, id: string, accepted: Record<string, string>): Select {
  const e = pick(list, id)
  if (!e) return { kind: 'none' }
  if (needsConsent(e, accepted)) return { kind: 'consent' }
  return { kind: 'apply', choice: { ...choice, id: e.id, variant: e.id === choice.id ? choice.variant : null } }
}

const MODES = ['light', 'dark', 'system']
const EFFECTS = ['auto', 'on', 'off']

export function amend(choice: Choice, patch: Partial<Pick<Choice, 'mode' | 'accent' | 'variant' | 'effects'>>): Choice | null {
  const next = { ...choice }
  if (patch.mode !== undefined) {
    if (!MODES.includes(patch.mode)) return null
    next.mode = patch.mode
  }
  if (patch.effects !== undefined) {
    if (!EFFECTS.includes(patch.effects)) return null
    next.effects = patch.effects
  }
  if (patch.variant !== undefined) {
    if (patch.variant !== null && (typeof patch.variant !== 'string' || patch.variant.length > 40)) return null
    next.variant = patch.variant
  }
  if (patch.accent !== undefined) {
    const a = patch.accent === null ? null : accentOf(patch.accent)
    if (patch.accent !== null && !a) return null
    next.accent = a
  }
  return next
}

export type El = {
  id: string
  textContent: string | null
  rel?: string
  href?: string
  onload?: (() => void) | null
  getAttribute?(name: string): string | null
  remove(): void
}
export type Doc = {
  documentElement: { setAttribute(name: string, v: string): void }
  head: { lastElementChild?: El | null; appendChild(e: El): unknown; insertBefore(e: El, ref: El | null): unknown }
  getElementById(id: string): El | null
  createElement(tag: string): El
}

export function domFor(doc: Doc): Dom {
  const hrefs = new Map<string, string>()
  return {
    setAttr: (name, v) => doc.documentElement.setAttribute(name, v),
    style(css) {
      const cur = doc.getElementById(IDS.style)
      if (css === null) return cur?.remove()
      const el = cur ?? doc.createElement('style')
      if (!cur) {
        el.id = IDS.style
        doc.head.appendChild(el)
      }
      if (el.textContent !== css) el.textContent = css
    },
    link(id, href) {
      const cur = doc.getElementById(id)
      if (href === null) {
        hrefs.delete(id)
        return cur?.remove()
      }
      if (cur && (hrefs.get(id) === href || cur.getAttribute?.('href') === href)) {
        hrefs.set(id, href)
        return
      }
      const el = cur ?? doc.createElement('link')
      if (!cur) {
        el.id = id
        el.rel = 'stylesheet'
        doc.head.appendChild(el)
      }
      el.href = href
      hrefs.set(id, href)
    },
    sheet(css) {
      const cur = doc.getElementById(IDS.css)
      if (css === null) return cur?.remove()
      const el = cur ?? doc.createElement('style')
      if (!cur) el.id = IDS.css
      if (el.textContent !== css) el.textContent = css
      if (doc.head.lastElementChild !== el) doc.head.appendChild(el)
    },
  }
}

export function installFallback(doc: Doc, css: string): void {
  if (doc.getElementById(IDS.fallback)) return
  const el = doc.createElement('style')
  el.id = IDS.fallback
  el.textContent = css
  doc.head.insertBefore(el, doc.getElementById(IDS.style))
}
