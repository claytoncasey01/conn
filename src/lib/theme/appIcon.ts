import { BRAND_MARK_SHAPES, BRAND_PIXEL_SHAPES, BRAND_TUBE_SHAPES } from './brandMark.ts'
import { composite, parseColor, type Rgba } from './color.ts'
import { pick, resolveTheme } from './resolve.ts'
import { FALLBACK_ID, ID, type Choice } from './storage.ts'
import type { ThemeEntry, ThemeManifest, TokenSet } from './types.ts'

export const ICON_LIMITS = { pixels: 1024, maxBytes: 4 << 20 } as const

export type Drawing = 'solid' | 'tube' | 'pixel' | 'phosphor'

export type IconSpec = { drawing: Drawing; mark: string; ground: string }

export const CLASSIC: IconSpec = { drawing: 'solid', mark: '#3bcfcf', ground: '#000000' }

const DRAWINGS: Record<string, Drawing> = { conn: 'solid', 'conn-tube': 'tube', 'conn-pixel': 'pixel', 'conn-phosphor': 'phosphor' }

const BLACK: Rgba = { r: 0, g: 0, b: 0, a: 1 }
const hex = (c: Rgba) => `#${[c.r, c.g, c.b].map((n) => Math.round(n).toString(16).padStart(2, '0')).join('')}`

const opaque = (c: Rgba): string => hex(composite(c, BLACK))

function mix(a: string, b: string, t: number): string {
  const [x, y] = [parseColor(a) ?? BLACK, parseColor(b) ?? BLACK]
  return hex({ r: x.r + (y.r - x.r) * t, g: x.g + (y.g - x.g) * t, b: x.b + (y.b - x.b) * t, a: 1 })
}

export function iconSpecOf(tokens: Readonly<TokenSet>): IconSpec {
  const drawing = DRAWINGS[tokens['glyph-brand'] ?? ''] ?? 'solid'
  const [ac, bg] = [parseColor(tokens.ac ?? ''), parseColor(tokens.bg ?? '')]
  if (!ac || !bg) return CLASSIC
  return { drawing, mark: opaque(ac), ground: drawing === 'solid' ? CLASSIC.ground : opaque(bg) }
}

export const isClassic = (spec: IconSpec): boolean =>
  spec.drawing === CLASSIC.drawing && spec.mark === CLASSIC.mark && spec.ground === CLASSIC.ground

export const iconKey = (spec: IconSpec): string => (isClassic(spec) ? 'classic' : `${spec.drawing} ${spec.mark} ${spec.ground}`)

export type IconChoice = 'match' | 'classic' | { theme: string }

export function iconChoiceOf(v: unknown): IconChoice {
  if (v === 'classic') return 'classic'
  if (typeof v === 'string' && v.startsWith('theme:') && ID.test(v.slice('theme:'.length))) return { theme: v.slice('theme:'.length) }
  return 'match'
}

export const iconChoiceText = (c: IconChoice): string => (typeof c === 'string' ? c : `theme:${c.theme}`)

export function iconSpecFor(choice: IconChoice, args: { list: ThemeEntry[]; theme: Choice; fallback: ThemeManifest }): IconSpec {
  if (choice === 'classic') return CLASSIC
  const base: Choice = typeof choice === 'string' ? args.theme : { id: choice.theme, mode: 'dark', accent: null, variant: null, effects: 'auto' }
  const resolved = resolveTheme({ list: args.list, choice: { ...base, mode: 'dark' }, systemDark: true, accepted: {}, fallback: args.fallback })
  return iconSpecOf(resolved.tokens)
}

export function pinnable(list: ThemeEntry[]): { id: string; name: string }[] {
  const ids = [...new Set(list.map((e) => e.id))].filter((id) => id !== FALLBACK_ID)
  return ids.flatMap((id) => {
    const e = pick(list, id)
    return e ? [{ id, name: e.manifest.name }] : []
  })
}

// 824 of the 1024 grid is the size macOS gives its own icons;
// the mark's box is make-app-icon.swift's.
const TILE = 'x="100" y="100" width="824" height="824" rx="185"'
const PLACE = 'transform="translate(512 512) scale(20.6) translate(-17.3 -16)"'
const PLACE_PIXEL = 'transform="translate(512 512) scale(21) translate(-18 -16)"'

const glow = (spread: number, strength: number) =>
  '<filter id="glow" x="-50%" y="-50%" width="200%" height="200%">' +
  `<feGaussianBlur in="SourceGraphic" stdDeviation="${spread}" result="blur"/>` +
  `<feComponentTransfer in="blur" result="soft"><feFuncA type="linear" slope="${strength}"/></feComponentTransfer>` +
  '<feMerge><feMergeNode in="soft"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'

const litTile = (spec: IconSpec, share: number) =>
  '<linearGradient id="tile" x1="0" y1="0" x2="0" y2="1">' +
  `<stop offset="0" stop-color="${mix(spec.ground, spec.mark, share)}"/><stop offset="1" stop-color="${spec.ground}"/></linearGradient>`

const svg = (defs: string, body: string) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${ICON_LIMITS.pixels}" height="${ICON_LIMITS.pixels}" viewBox="0 0 1024 1024">` +
  `<defs>${defs}</defs>${body}</svg>`

export function iconSvg(spec: IconSpec): string {
  const { mark, ground } = spec
  switch (spec.drawing) {
    case 'tube':
      return svg(
        litTile(spec, 0.1) + glow(0.9, 0.9) + `<style>.bm-core{stroke:${mix(mark, '#ffffff', 0.72)}}</style>`,
        `<rect ${TILE} fill="url(#tile)"/>` +
          `<rect x="104" y="104" width="816" height="816" rx="181" fill="none" stroke="${mark}" stroke-opacity=".22" stroke-width="8"/>` +
          `<g ${PLACE} color="${mark}" filter="url(#glow)">${BRAND_TUBE_SHAPES}</g>`,
      )
    case 'pixel':
      return svg(
        litTile(spec, 0.07) + glow(0.45, 0.55),
        `<rect ${TILE} fill="url(#tile)"/><g ${PLACE_PIXEL} color="${mark}" filter="url(#glow)" shape-rendering="crispEdges">${BRAND_PIXEL_SHAPES}</g>`,
      )
    case 'phosphor':
      return svg(
        `<radialGradient id="screen" cx=".5" cy=".45" r=".7"><stop offset="0" stop-color="${mark}" stop-opacity=".13"/>` +
          `<stop offset="1" stop-color="${mark}" stop-opacity="0"/></radialGradient>` +
          glow(0.7, 0.7) +
          '<pattern id="scan" width="32" height="32" patternUnits="userSpaceOnUse"><rect y="20" width="32" height="12" fill="#000" fill-opacity=".38"/></pattern>' +
          `<clipPath id="clip"><rect ${TILE}/></clipPath>`,
        `<rect ${TILE} fill="${ground}"/><rect ${TILE} fill="url(#screen)"/>` +
          `<g ${PLACE} color="${mark}" filter="url(#glow)">${BRAND_MARK_SHAPES}</g><rect ${TILE} fill="url(#scan)" clip-path="url(#clip)"/>`,
      )
    case 'solid':
      return svg('', `<rect ${TILE} fill="${ground}"/><g ${PLACE} color="${mark}">${BRAND_MARK_SHAPES}</g>`)
  }
}
