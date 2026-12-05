import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { composite, contrast, parseColor, type Rgba } from '../src/lib/theme/color.ts'
import { HEAD as RAIN_HEAD } from '../src/effects/rain.ts'
import { CHIP_BACKING, CHIP_DIM } from '../src/lib/chipStyle.ts'
import { looks, mixOklab, type Look } from './looks.ts'

const BLACK: Rgba = { r: 0, g: 0, b: 0, a: 1 }
const color = (l: Look, slot: string): Rgba => {
  const c = parseColor(l.tokens[slot] ?? '')
  assert.ok(c, `${l.name}: ${slot} is a color`)
  return c
}
const bgOf = (l: Look) => composite(color(l, 'bg'), BLACK)

const HEAD = parseColor(RAIN_HEAD)
assert.ok(HEAD, 'rain.ts names its head colour')

const surfaces = (l: Look): Rgba[] => [bgOf(l), composite({ ...color(l, 'bg'), a: CHIP_BACKING }, { ...HEAD, a: 1 })]

const TEXTS: Record<string, (l: Look) => Rgba> = {
  off: (l) => color(l, 'mu'),
  selected: (l) => mixOklab(color(l, 'role-lead'), 30, color(l, 'bright')),
}

export function dimmedFloor(l: Look, text: (l: Look) => Rgba, alpha: number): number {
  return Math.min(...surfaces(l).map((surface) => contrast({ ...text(l), a: alpha }, surface)))
}

test('a dimmed chip\'s text is at least 3:1 in every look, over the page and over a rain glyph head', () => {
  for (const l of looks()) {
    for (const [name, text] of Object.entries(TEXTS)) {
      const r = dimmedFloor(l, text, CHIP_DIM)
      assert.ok(r >= 3, `${l.name}: ${name} chip dimmed ${r.toFixed(2)}:1`)
    }
  }
})

test('a dimmed chip is still visibly dimmer than a live one, which is at least 4.5:1', () => {
  for (const l of looks()) {
    const live = contrast(color(l, 'mu'), bgOf(l))
    assert.ok(live >= 4.5, `${l.name}: live chip ${live.toFixed(2)}:1`)
    const dim = dimmedFloor(l, TEXTS.off, CHIP_DIM)
    assert.ok(dim < live * 0.85, `${l.name}: dimmed ${dim.toFixed(2)}:1 is not dimmer than live ${live.toFixed(2)}:1`)
  }
})

test('the check is not vacuous: the old dimming (45%) fails it in every look', () => {
  for (const l of looks()) assert.ok(dimmedFloor(l, TEXTS.off, 0.45) < 3, `${l.name}: 45% would pass`)
})

test('FilterBar takes the dimming and the backing from chipStyle.ts, and the backing applies only while an effect is behind the page', () => {
  const bar = readFileSync(new URL('../src/lib/FilterBar.svelte', import.meta.url), 'utf8')
  assert.match(bar, /import \{ CHIP_BACKING, CHIP_DIM \} from '\.\/chipStyle\.ts'/)
  assert.doesNotMatch(bar, /dim \? 0\.45/)
  assert.match(bar, /class="chipbar" role="toolbar"[^>]*style="--chip-back: \{BACKING\};/)
  assert.equal(bar.match(/background-color: var\(--chip-fill, transparent\)/g)?.length, 3)
  assert.doesNotMatch(bar, /background-color: \{BACKING\}|background: transparent/)
  const layer = readFileSync(new URL('../src/effects/browser.ts', import.meta.url), 'utf8').match(/export const LAYER_ID = '([^']+)'/)?.[1]
  assert.ok(layer, 'browser.ts names the layer')
  assert.match(bar, new RegExp(`:global\\(html:has\\(#${layer} canvas\\)\\) \\.chipbar \\{\\s*--chip-fill: var\\(--chip-back\\);`))
})

test('FilterBar keeps each chip\'s name as authored and speaks the group once: the group label is for the eye only', () => {
  const bar = readFileSync(new URL('../src/lib/FilterBar.svelte', import.meta.url), 'utf8')
  assert.match(bar, /aria-label=\{`\$\{c\.label\}\$\{c\.count === undefined \? '' : ` \$\{c\.count\}`\}`\}/)
  assert.match(bar, /<span class="hud cap" aria-hidden="true"/)
})
