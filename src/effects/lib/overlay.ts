import type { EffectOptions } from './types.ts'

export function darkOf(tokens: Readonly<Record<string, string>>): string {
  return `color-mix(in srgb, ${tokens.bg || 'black'} 25%, black)`
}

export function numberOption(options: EffectOptions, key: string, fallback: number, lo: number, hi: number, who: string): number {
  const v = options[key]
  if (v === undefined) return fallback
  if (typeof v !== 'number' || !Number.isFinite(v)) throw new Error(`${who}: ${key} must be a number`)
  return Math.min(hi, Math.max(lo, v))
}

export function booleanOption(options: EffectOptions, key: string, fallback: boolean, who: string): boolean {
  const v = options[key]
  if (v === undefined) return fallback
  if (typeof v !== 'boolean') throw new Error(`${who}: ${key} must be true or false`)
  return v
}

export function createOverlay(root: HTMLElement, css: string): HTMLElement {
  const el = document.createElement('div')
  el.style.cssText = `position:absolute;inset:0;pointer-events:none;${css}`
  el.setAttribute('aria-hidden', 'true')
  root.appendChild(el)
  return el
}

// A release frees only its own claim, once: a stop called twice must not free a newer mount's hold
export function createSlot(): { claim(): (() => void) | null } {
  let held = false
  return {
    claim() {
      if (held) return null
      held = true
      let live = true
      return () => {
        if (!live) return
        live = false
        held = false
      }
    },
  }
}
