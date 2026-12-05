import type { EffectModule, RegisteredEffect } from './types.ts'

export function buildRegistry(modules: Record<string, unknown>): Record<string, RegisteredEffect> {
  const kept = Object.values(modules)
    .map((m) => m as Partial<EffectModule> | null)
    .filter((m): m is EffectModule => !!m && typeof m.name === 'string' && typeof m.mount === 'function')
    .map((m): [string, RegisteredEffect] => [m.name, { mount: m.mount, layer: m.layer === 'above' ? 'above' : 'behind' }])
  // fromEntries defines own properties, so a module named __proto__ is a key, not a prototype write
  return Object.fromEntries(kept)
}
