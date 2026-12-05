import { createLoop } from './lib/frame.ts'
import { booleanOption, createOverlay, createSlot, darkOf, numberOption } from './lib/overlay.ts'
import type { Mount } from './lib/types.ts'

export const name = 'scanlines'
export const layer = 'above'

// It draws over content, so the strongest it may be is capped whatever a theme asks for
export const OPACITY_MAX = 0.2
const slot = createSlot()

export const mount: Mount = (root, options, tokens, env) => {
  const opacity = numberOption(options, 'opacity', 0.14, 0, OPACITY_MAX, 'scanlines')
  const pitch = Math.round(numberOption(options, 'pitch', 3, 2, 12, 'scanlines'))
  const crawlAsked = numberOption(options, 'crawl', 0, 0, 20, 'scanlines')
  const crawl = crawlAsked === 0 ? 0 : Math.max(1, crawlAsked)
  const grille = booleanOption(options, 'grille', false, 'scanlines')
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
    const dark = darkOf(tokens)
    const lines = `repeating-linear-gradient(to bottom,transparent 0,transparent ${pitch - 1}px,${dark} ${pitch - 1}px,${dark} ${pitch}px)`
    const aperture = `repeating-linear-gradient(to right,color-mix(in srgb, ${tokens.ac || 'white'} 22%, transparent) 0 1px,color-mix(in srgb, ${dark} 30%, transparent) 1px 2px,transparent 2px 3px)`
    const lines_ = (el = createOverlay(root, `opacity:${opacity};background:${grille ? `${lines},${aperture}` : lines}`))
    if (crawl > 0 && !env.reduced) {
      const span = pitch * 8
      let t = 0
      loop = createLoop(env, (dt) => {
        t = (t + dt / 1000) % crawl
        lines_.style.backgroundPosition = `0 ${((t / crawl) * span).toFixed(2)}px${grille ? ', 0 0' : ''}`
      }, 30)
      loop.start()
    }
  } catch (e) {
    teardown()
    throw e
  }
  return teardown
}
