import { buildRegistry } from './lib/build.ts'
import type { RegisteredEffect } from './lib/types.ts'

// Vite rewrites import.meta.glob at build time; Bun has none, so the library is empty there
function modules(): Record<string, unknown> {
  try {
    return import.meta.glob(['./*.ts', '!./registry.ts', '!./browser.ts', '!./*.test.ts'], { eager: true })
  } catch {
    return {}
  }
}

export const registry: Record<string, RegisteredEffect> = buildRegistry(modules())
