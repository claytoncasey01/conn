import { reduced } from '../lib/fx.ts'
import { createEffectsHost } from './lib/host.ts'
import type { EffectsHost } from './lib/host.ts'
import type { EffectEnv, EffectLayer } from './lib/types.ts'
import { registry } from './registry.ts'

export const LAYER_ID = 'conn-effects'
export const ABOVE_LAYER_ID = 'conn-effects-above'

// z-index -1 sits behind the page only while the page leaves its background to the body
const BEHIND_STYLE = 'position:fixed;inset:0;pointer-events:none;z-index:-1'
// 9000 clears the highest z-index in the app (6); pointer-events:none lets every click through
const ABOVE_STYLE = 'position:fixed;inset:0;pointer-events:none;z-index:9000'

export function effectsLayer(which: EffectLayer): HTMLElement {
  const id = which === 'above' ? ABOVE_LAYER_ID : LAYER_ID
  const found = document.getElementById(id)
  if (found) return found
  const el = document.createElement('div')
  el.id = id
  el.setAttribute('aria-hidden', 'true')
  el.style.cssText = which === 'above' ? ABOVE_STYLE : BEHIND_STYLE
  document.body.appendChild(el)
  return el
}

const env = (): EffectEnv => ({
  reduced: reduced(),
  hidden: () => document.hidden,
  raf: (cb) => requestAnimationFrame(cb),
  caf: (id) => cancelAnimationFrame(id),
  now: () => performance.now(),
})

export const browserEffectsHost = (): EffectsHost => createEffectsHost({ registry, layer: effectsLayer, env })
