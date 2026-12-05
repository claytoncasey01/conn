// Photosensitivity: a step is never more than 6% and never more than 8 a second.
import { createLoop } from './lib/frame.ts'
import { createOverlay, createSlot, darkOf, numberOption } from './lib/overlay.ts'
import type { Mount } from './lib/types.ts'

export const name = 'flicker'
export const layer = 'above'

export const AMOUNT_MAX = 0.06
const HZ_MAX = 8
const slot = createSlot()

export const mount: Mount = (root, options, tokens, env) => {
  const amount = numberOption(options, 'amount', 0.03, 0, AMOUNT_MAX, 'flicker')
  const hz = numberOption(options, 'hz', 4, 1, HZ_MAX, 'flicker')
  if (env.reduced) return () => {}
  const release = slot.claim()
  if (!release) return () => {}
  let el: HTMLElement | undefined
  let loop: ReturnType<typeof createLoop> | undefined
  const teardown = () => {
    loop?.stop()
    el?.remove()
    release()
  }
  try {
    const veil = (el = createOverlay(root, `opacity:0;background:${darkOf(tokens)}`))
    loop = createLoop(env, () => void (veil.style.opacity = String(Math.random() * amount)), hz)
    loop.start()
  } catch (e) {
    teardown()
    throw e
  }
  return teardown
}
