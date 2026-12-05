export type EffectOptions = Record<string, number | string | boolean>

export interface EffectEnv {
  reduced: boolean
  hidden(): boolean
  raf(cb: (t: number) => void): number
  caf(id: number): void
  now(): number
}

/* Validate options before any side effect: what a mount starts before a throw escapes the host */
export type Mount = (root: HTMLElement, options: EffectOptions, tokens: Readonly<Record<string, string>>, env: EffectEnv) => () => void

export type EffectLayer = 'behind' | 'above'

export interface EffectModule {
  name: string
  mount: Mount
  /* `export const layer` is where the effect draws; missing, or not 'above', is behind */
  layer?: EffectLayer
}

export type RegisteredEffect = { mount: Mount; layer: EffectLayer }
