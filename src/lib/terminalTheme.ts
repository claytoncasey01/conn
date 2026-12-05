// xterm.js parses oklch and translucent colours through a canvas,
// so every colour is an opaque #rrggbb.
import type { ITheme } from '@xterm/xterm'
import defaultTheme from '../../themes/default/theme.json'
import { composite, contrast, parseColor, type Rgba } from './theme/color.ts'
import type { TokenSet } from './theme/types.ts'

export type XtermTheme = ITheme

export const TEXT_CONTRAST_MIN = 4.5
export const CURSOR_CONTRAST_MIN = 3

type Ansi = 'black' | 'red' | 'green' | 'yellow' | 'blue' | 'magenta' | 'cyan' | 'white' | 'brightBlack' | 'brightRed' | 'brightGreen' | 'brightYellow' | 'brightBlue' | 'brightMagenta' | 'brightCyan' | 'brightWhite'

const CHROMATIC = ['red', 'green', 'yellow', 'blue', 'magenta', 'cyan'] as const
type Chromatic = (typeof CHROMATIC)[number]
const BRIGHT_OF: Record<Chromatic, Ansi> = { red: 'brightRed', green: 'brightGreen', yellow: 'brightYellow', blue: 'brightBlue', magenta: 'brightMagenta', cyan: 'brightCyan' }
const HUE_TOKEN: Record<Chromatic, string> = { red: 'bad', green: 'ok', yellow: 'warn', blue: 'info', magenta: 'role-advisor', cyan: 'k-subtask' }
const CHROMATIC_INK: readonly Ansi[] = [...CHROMATIC, ...CHROMATIC.map(c => BRIGHT_OF[c])]

export const ANSI_INK_DARK: readonly Ansi[] = [...CHROMATIC_INK, 'brightBlack', 'white', 'brightWhite']
export const ANSI_INK_LIGHT: readonly Ansi[] = [...CHROMATIC_INK, 'black', 'brightBlack']

const BRIGHT_MIX = 0.35
const PAPER_MIX = 0.12
const SELECTION_MIX = 0.35
const SELECTION_INACTIVE_MIX = 0.22
const MIX_STEP = 0.05
const MIX_STEPS_MAX = 20

const BLACK: Rgba = { r: 0, g: 0, b: 0, a: 1 }
const WHITE: Rgba = { r: 255, g: 255, b: 255, a: 1 }
const FALLBACK = (defaultTheme as { tokens: { dark: Record<string, string> } }).tokens.dark

function tokenColor(tokens: Readonly<TokenSet>, name: string, under: Rgba): Rgba {
  const own = tokens[name] === undefined ? null : parseColor(tokens[name])
  const parsed = own ?? parseColor(FALLBACK[name] ?? '') ?? under
  return composite(parsed, under)
}

function mix(from: Rgba, to: Rgba, amount: number): Rgba {
  const channel = (a: number, b: number) => Math.round(a + (b - a) * amount)
  return { r: channel(from.r, to.r), g: channel(from.g, to.g), b: channel(from.b, to.b), a: 1 }
}

function readable(ink: Rgba, paper: Rgba, toward: Rgba, min: number): Rgba {
  for (let step = 0; step <= MIX_STEPS_MAX; step++) {
    const tried = mix(ink, toward, step * MIX_STEP)
    if (contrast(tried, paper) >= min) return tried
  }
  return toward
}

const extreme = (paper: Rgba): Rgba => (contrast(BLACK, paper) >= contrast(WHITE, paper) ? BLACK : WHITE)

function wash(paper: Rgba, tint: Rgba, text: Rgba, start: number): Rgba {
  for (let step = 0; step <= MIX_STEPS_MAX; step++) {
    const tried = mix(paper, tint, Math.max(0, start - step * MIX_STEP))
    if (contrast(text, tried) >= TEXT_CONTRAST_MIN) return tried
  }
  return paper
}

const hex = (c: Rgba): string => '#' + [c.r, c.g, c.b].map(n => n.toString(16).padStart(2, '0')).join('')

export function terminalTheme(tokens: Readonly<TokenSet>): XtermTheme {
  const background = tokenColor(tokens, 'bg', BLACK)
  const foreground = readable(tokenColor(tokens, 'tx', background), background, extreme(background), TEXT_CONTRAST_MIN)
  const bright = tokenColor(tokens, 'bright', background)
  const dark = contrast(background, BLACK) < contrast(foreground, BLACK)
  const ink = (c: Rgba) => readable(c, background, foreground, TEXT_CONTRAST_MIN)
  const paper = mix(background, foreground, PAPER_MIX)
  const muted = ink(tokenColor(tokens, 'mu', background))

  const ansi = {} as Record<Ansi, Rgba>
  for (const hue of CHROMATIC) {
    const base = tokenColor(tokens, HUE_TOKEN[hue], background)
    ansi[hue] = ink(base)
    ansi[BRIGHT_OF[hue]] = ink(mix(base, bright, BRIGHT_MIX))
  }
  ansi.brightBlack = muted
  if (dark) {
    ansi.black = paper
    ansi.white = foreground
    ansi.brightWhite = ink(bright)
  } else {
    ansi.black = foreground
    ansi.white = paper
    ansi.brightWhite = background
  }

  const cursor = readable(tokenColor(tokens, 'focus', background), background, foreground, CURSOR_CONTRAST_MIN)
  const accent = tokenColor(tokens, 'ac', background)
  const theme: XtermTheme = {
    background: hex(background),
    foreground: hex(foreground),
    cursor: hex(cursor),
    cursorAccent: hex(background),
    selectionBackground: hex(wash(background, accent, foreground, SELECTION_MIX)),
    selectionForeground: hex(foreground),
    selectionInactiveBackground: hex(wash(background, muted, foreground, SELECTION_INACTIVE_MIX)),
  }
  for (const name of Object.keys(ansi) as Ansi[]) theme[name] = hex(ansi[name])
  return theme
}

// A canvas does not know `ui-monospace`, and xterm.js measures its cells on one,
// so the list ends in `monospace`.
export function terminalFont(tokens: Readonly<TokenSet>): string {
  const family = tokens['font-mono']
  return family === undefined ? 'monospace' : `${family}, monospace`
}
