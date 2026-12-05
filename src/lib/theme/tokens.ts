export type SlotSpec = {
  kind: 'color' | 'length' | 'number' | 'enum' | 'shadow' | 'font'
  min?: number
  max?: number
  unit?: string
  pxOnly?: boolean
  values?: string[]
  end?: string
}

const color: SlotSpec = { kind: 'color' }
const colors = (...names: string[]): [string, SlotSpec][] => names.map((n) => [n, color])

export const SLOTS: Record<string, SlotSpec> = Object.freeze(
  Object.fromEntries([
    ...colors('bg', 'panel', 'raise', 'sunk', 'hover', 'line', 'line2', 'tx', 'bright', 'mu', 'onac', 'ac', 'ac-soft', 'ac-line'),
    ...colors('ok', 'warn', 'bad', 'idle', 'info'),
    ...colors('k-bug', 'k-epic', 'k-task', 'k-story', 'k-subtask', 'teammate'),
    ...colors('role-lead', 'role-agent', 'role-advisor'),
    ...colors('edge', 'stall'),
    ...colors('focus', 'meter-track', 'meter-lit', 'meter-lead'),
    ['font-ui', { kind: 'font', values: ['system-ui', 'ui-sans-serif', 'sans-serif'], end: 'system-ui' }],
    ['font-mono', { kind: 'font', values: ['ui-monospace', 'monospace'], end: 'ui-monospace' }],
    ['case', { kind: 'enum', values: ['none', 'lowercase', 'uppercase'] }],
    ['tracking', { kind: 'length', unit: 'em', min: -0.05, max: 0.3 }],
    ['radius', { kind: 'length', unit: 'px', min: 0, max: 24 }],
    ['led', { kind: 'enum', values: ['circle', 'diamond', 'square'] }],
    ['border-style', { kind: 'enum', values: ['solid', 'dashed', 'dotted'] }],
    ['lift', { kind: 'shadow' }],
    ['glow', { kind: 'number', min: 0, max: 1 }],
    ['blur', { kind: 'length', unit: 'px', min: 0, max: 16 }],
    ['motion', { kind: 'enum', values: ['calm', 'power'] }],
    // Keywords and bounded numbers only: no text from a theme ever becomes CSS of its own.
    ['font-body', { kind: 'enum', values: ['ui', 'mono'] }],
    ['chrome', { kind: 'enum', values: ['styled', 'authored'] }],
    ['text-glow', { kind: 'number', min: 0, max: 1 }],
    ['cursor', { kind: 'enum', values: ['bar', 'block'] }],
    ['hover-lift', { kind: 'enum', values: ['off', 'on'] }],
    ['meter', { kind: 'enum', values: ['smooth', 'segmented'] }],
    ['backdrop', { kind: 'enum', values: ['none', 'grid', 'lines', 'dots'] }],
    ['backdrop-size', { kind: 'length', unit: 'px', min: 12, max: 96 }],
    ['backdrop-strength', { kind: 'number', min: 0, max: 1 }],
    ['orbs', { kind: 'enum', values: ['none', 'soft', 'bright'] }],
    ['orbs-tint', { kind: 'enum', values: ['roles', 'accent', 'edge'] }],
    ['backdrop-scan', { kind: 'number', min: 0, max: 1 }],
    ['header', { kind: 'enum', values: ['flat', 'frost', 'rule', 'glint'] }],
    ['header-shape', { kind: 'enum', values: ['bar', 'float'] }],
    ['stage', { kind: 'enum', values: ['plain', 'dots', 'hud'] }],
    ['stage-backing', { kind: 'number', min: 0, max: 1 }],
    ['card-fill', { kind: 'enum', values: ['plain', 'wash', 'glass'] }],
    ['glass-tint', { kind: 'number', min: 0, max: 0.6 }],
    ['glass-blur', { kind: 'length', unit: 'px', pxOnly: true, min: 0, max: 40 }],
    ['glass-saturate', { kind: 'number', min: 1, max: 2.4 }],
    ['glass-edge', { kind: 'number', min: 0, max: 1 }],
    ['card-sheen', { kind: 'number', min: 0, max: 1 }],
    ['wallpaper-strength', { kind: 'number', min: 0, max: 1 }],
    ...colors('wallpaper-1', 'wallpaper-2', 'wallpaper-3', 'wallpaper-4', 'wallpaper-5'),
    ['card-corner', { kind: 'enum', values: ['round', 'square', 'chamfer', 'notch'] }],
    ['card-cut', { kind: 'length', unit: 'px', pxOnly: true, min: 4, max: 20 }],
    ['card-frame', { kind: 'enum', values: ['none', 'hairline', 'bold', 'double', 'rule'] }],
    ['card-marks', { kind: 'enum', values: ['none', 'brackets', 'ticks', 'gutter'] }],
    ['card-stripe', { kind: 'enum', values: ['off', 'on'] }],
    ['card-rim', { kind: 'number', min: 0, max: 1 }],
    ['card-bloom', { kind: 'number', min: 0, max: 1 }],
    ['card-glow', { kind: 'number', min: 0, max: 1 }],
    ['card-shadow', { kind: 'enum', values: ['none', 'lift', 'halo'] }],
    ['glyph-arrow', { kind: 'enum', values: ['triangle', 'chevron', 'arrow', 'none'] }],
    ['glyph-bullet', { kind: 'enum', values: ['triangle', 'dot', 'dash', 'prompt', 'none'] }],
    ['glyph-sep', { kind: 'enum', values: ['slash', 'dot', 'bar', 'dash'] }],
    ['glyph-brand', { kind: 'enum', values: ['conn', 'conn-tube', 'conn-pixel', 'conn-phosphor', 'blocks', 'prompt', 'diamond', 'none'] }],
    ['wire-style', { kind: 'enum', values: ['line', 'cable', 'rail', 'dash'] }],
    ['wire-width', { kind: 'length', unit: 'px', pxOnly: true, min: 1, max: 6 }],
    ['wire-head', { kind: 'enum', values: ['arrow', 'plug', 'dot', 'bar', 'none'] }],
    ['wire-crawl', { kind: 'enum', values: ['off', 'on'] }],
    ['wire-flow', { kind: 'enum', values: ['packets', 'blocks', 'pulse', 'glyphs', 'none'] }],
    ['wire-glyphs', { kind: 'enum', values: ['binary', 'hex', 'kana', 'ascii'] }],
    ['wire-signal', { kind: 'enum', values: ['roles', 'lead', 'bright', 'tx'] }],
    ['wire-speed', { kind: 'number', min: 0.25, max: 4 }],
    ['tree-orbits', { kind: 'enum', values: ['off', 'on'] }],
    ['node-beat', { kind: 'enum', values: ['off', 'on'] }],
  ]),
)

export const FROM_VAR: Readonly<Record<string, string>> = Object.freeze({
  'ac-soft': 'color-mix(in oklch, var(--ac) 14%, transparent)',
  'ac-line': 'color-mix(in oklch, var(--ac) 40%, transparent)',
  edge: 'var(--mu)',
  stall: 'color-mix(in oklch, var(--warn) 50%, var(--bad))',
  'card-glow': 'var(--glow)',
  focus: 'var(--ac)',
  'meter-track': 'var(--line)',
  'meter-lit': 'var(--ac)',
  'meter-lead': 'var(--role-lead)',
})

export const GLASS_DEFAULT = Object.freeze({ tint: 0.55, blur: 10, saturate: 1 })

export const GLASS = Object.freeze({
  light: Object.freeze({ tone: 0.06, sheen: 0.32, edgeGlow: 0.14, edge: 1 }),
  dark: Object.freeze({ tone: -0.1, sheen: 0.1, edgeGlow: 0.04, edge: 0.45 }),
})

export const WALLPAPER = Object.freeze([
  Object.freeze({ x: 0.12, y: 0.18, rx: 0.38, ry: 0.46 }),
  Object.freeze({ x: 0.86, y: 0.12, rx: 0.42, ry: 0.5 }),
  Object.freeze({ x: 0.7, y: 0.92, rx: 0.46, ry: 0.52 }),
  Object.freeze({ x: 0.22, y: 0.96, rx: 0.34, ry: 0.4 }),
  Object.freeze({ x: 0.5, y: 0.48, rx: 0.3, ry: 0.34 }),
])
export const WALLPAPER_FADE = 0.72

export const ALLOWED_FONTS: readonly string[] = ['Chakra Petch', 'JetBrains Mono', 'IBM Plex Sans', 'IBM Plex Mono', 'Share Tech Mono']

export const KNOWN_EFFECTS = ['rain', 'scanlines', 'vignette', 'flicker', 'glow', 'roll', 'grain']

export const LIMITS = { manifestBytes: 65536, cssBytes: 262144, userThemes: 100 }
