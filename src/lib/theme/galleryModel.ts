import type { IndexEntry } from './galleryTypes.ts'
import type { Mode, ThemeEntry, ThemeManifest } from './types.ts'

export type CardFilter = 'all' | 'installed' | 'community'

export type Card = {
  id: string
  name: string
  author: string
  version: string
  modes: Mode[]
  accent: string
  source: 'builtin' | 'gallery' | 'user' | 'community'
  action: 'Use' | 'Install' | 'Update' | 'Installed'
  entry: IndexEntry | null
  invalid?: string
}

function accentOf(m: ThemeManifest): string {
  const mode = m.modes.includes('dark') ? 'dark' : 'light'
  const variant = typeof m.accent === 'object' ? m.accent.variants[0]?.tokens.ac : undefined
  return variant ?? m.tokens[mode]?.ac ?? ''
}

const DOTTED = /^\d+(\.\d+)*$/

function compare(a: string, b: string): number | null {
  if (!DOTTED.test(a) || !DOTTED.test(b)) return null
  const x = a.split('.').map(Number)
  const y = b.split('.').map(Number)
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (x[i] ?? 0) - (y[i] ?? 0)
    if (d !== 0) return d
  }
  return 0
}

function wantsUpdate(index: string, installed: string): boolean {
  const c = compare(index, installed)
  if (c !== null) return c > 0
  return index !== installed && !DOTTED.test(index) && !DOTTED.test(installed)
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

function usable(e: unknown): e is IndexEntry {
  if (!isObject(e) || typeof e.id !== 'string' || typeof e.commit !== 'string' || typeof e.version !== 'string' || !isObject(e.manifest)) return false
  const m = e.manifest
  return typeof m.name === 'string' && typeof m.author === 'string' && typeof m.version === 'string' && Array.isArray(m.modes) && m.modes.length > 0 && isObject(m.tokens)
}

const card = (id: string, m: ThemeManifest, source: Card['source'], action: Card['action'], entry: IndexEntry | null): Card => ({
  id, name: m.name, author: m.author, version: m.version, modes: m.modes, accent: accentOf(m), source, action, entry,
})

export function cardsModel(index: IndexEntry[], installed: ThemeEntry[], filter: CardFilter, query: string): Card[] {
  const byId = new Map<string, IndexEntry>()
  for (const e of index as unknown[]) if (usable(e) && !byId.has(e.id)) byId.set(e.id, e)
  const cards: Card[] = []
  const have = new Set<string>()
  for (const t of installed) {
    have.add(t.id)
    const entry = byId.get(t.id) ?? null
    if (!t.manifest) {
      if (t.source === 'gallery') {
        cards.push({ id: t.id, name: t.id, author: '', version: '', modes: [], accent: '', source: 'gallery', action: entry ? 'Update' : 'Installed', entry, invalid: t.invalid })
      }
      continue
    }
    if (t.source === 'gallery') cards.push(card(t.manifest.id, t.manifest, 'gallery', entry && wantsUpdate(entry.version, t.manifest.version) ? 'Update' : 'Installed', entry))
    else cards.push(card(t.manifest.id, t.manifest, t.source, 'Use', null))
  }
  const rest = [...byId.values()].filter((e) => !have.has(e.id)).sort((a, b) => a.name.localeCompare(b.name))
  for (const e of rest) cards.push(card(e.id, e.manifest, 'community', 'Install', e))
  const q = query.trim().toLowerCase()
  const seen = new Set<string>()
  return cards.filter((c) => {
    const key = `${c.source}:${c.id}`
    if (seen.has(key)) return false
    seen.add(key)
    if (filter === 'installed' && c.source === 'community') return false
    if (filter === 'community' && c.source !== 'community' && c.source !== 'gallery') return false
    return !q || c.name.toLowerCase().includes(q) || c.author.toLowerCase().includes(q)
  })
}
