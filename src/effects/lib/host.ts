import type { EffectSpec } from '../../lib/theme/types.ts'
import type { EffectEnv, EffectLayer, EffectOptions, RegisteredEffect } from './types.ts'

export type EffectsHost = {
  apply(effects: EffectSpec[], tokens: Readonly<Record<string, string>>, enabled: boolean): void
  dispose(): void
}

const LAYERS: readonly EffectLayer[] = ['behind', 'above']

export function createEffectsHost(deps: {
  registry: Record<string, RegisteredEffect>
  layer: (which: EffectLayer) => HTMLElement
  env: () => EffectEnv
}): EffectsHost {
  const roots: Record<EffectLayer, HTMLElement | null> = { behind: null, above: null }
  const stops: Record<EffectLayer, (() => void)[]> = { behind: [], above: [] }
  let mounted = ''

  const options = (o: unknown): EffectOptions =>
    Object.fromEntries(
      Object.entries(o && typeof o === 'object' ? o : {}).filter(([, v]) => typeof v === 'string' || typeof v === 'boolean' || (typeof v === 'number' && Number.isFinite(v))),
    ) as EffectOptions

  function removeAddedSince(layer: HTMLElement, before: number) {
    for (let n = layer.children?.length ?? 0; n > before; n--) layer.lastElementChild?.remove()
  }

  function unmountLayer(which: EffectLayer) {
    const was = stops[which]
    stops[which] = []
    for (const stop of was.reverse()) {
      try {
        stop()
      } catch {
      }
    }
    roots[which]?.replaceChildren?.()
  }

  function unmount() {
    for (const which of LAYERS) unmountLayer(which)
    mounted = ''
  }

  function dropLayer(which: EffectLayer) {
    unmountLayer(which)
    roots[which]?.remove()
    roots[which] = null
  }

  function dropAll() {
    for (const which of LAYERS) dropLayer(which)
    mounted = ''
  }

  const layerOf = (name: string): EffectLayer => (deps.registry[name].layer === 'above' ? 'above' : 'behind')

  return {
    apply(effects, tokens, enabled) {
      const env = deps.env()
      const wanted = enabled ? effects.filter((e) => !!e && typeof e.name === 'string' && Object.hasOwn(deps.registry, e.name)) : []
      if (!wanted.length) return dropAll()
      const needed = LAYERS.filter((which) => wanted.some((e) => layerOf(e.name) === which))
      const key = JSON.stringify([env.reduced, wanted.map((e) => [e.name, options(e.options)]), tokens])
      if (key === mounted && needed.every((which) => roots[which])) return
      unmount()
      for (const which of LAYERS) if (!needed.includes(which)) dropLayer(which)
      let complete = true
      for (const which of needed) {
        try {
          roots[which] ??= deps.layer(which)
        } catch {
          complete = false
        }
      }
      const frozen = Object.freeze({ ...tokens })
      for (const e of wanted) {
        const which = layerOf(e.name)
        const layer = roots[which]
        if (!layer) continue
        const before = layer.children?.length ?? 0
        let stop: unknown
        try {
          stop = deps.registry[e.name].mount(layer, options(e.options), frozen, env)
        } catch {
        }
        if (typeof stop === 'function') stops[which].push(stop as () => void)
        else removeAddedSince(layer, before)
      }
      if (complete) mounted = key
    },
    dispose: dropAll,
  }
}
