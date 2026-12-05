export type SheenSurface = {
  getBoundingClientRect(): { left: number; top: number }
  style: { setProperty(name: string, value: string): void; removeProperty(name: string): void }
}

export type SheenPage = {
  addEventListener(type: 'pointermove' | 'pointerout', listener: (e: SheenPointer) => void, options: { passive: true }): void
  requestAnimationFrame(callback: () => void): void
  lit(): boolean
  onRestyle(callback: () => void): void
}

export type SheenPointer = { pointerType: string; clientX: number; clientY: number; surface: SheenSurface | null; leftPage: boolean }

export function placeOn(rect: { left: number; top: number }, x: number, y: number): { mx: string; my: string } {
  return { mx: `${Math.round(x - rect.left)}px`, my: `${Math.round(y - rect.top)}px` }
}

export function trackSheen(page: SheenPage): void {
  let over: SheenSurface | null = null
  let shining = false
  let queued: SheenPointer | null = null
  const leave = () => {
    if (over && shining) {
      over.style.removeProperty('--mx')
      over.style.removeProperty('--my')
    }
    over = null
    shining = false
  }
  const frame = () => {
    const e = queued
    queued = null
    if (!e) return
    const surface = e.leftPage ? null : e.surface
    if (surface !== over) {
      leave()
      over = surface
      shining = surface !== null && page.lit()
    }
    if (!over || !shining) return
    const at = placeOn(over.getBoundingClientRect(), e.clientX, e.clientY)
    over.style.setProperty('--mx', at.mx)
    over.style.setProperty('--my', at.my)
  }
  const queue = (e: SheenPointer) => {
    if (e.pointerType !== 'mouse') return
    if (!queued) page.requestAnimationFrame(frame)
    queued = e
  }
  page.onRestyle(leave)
  page.addEventListener('pointermove', queue, { passive: true })
  page.addEventListener('pointerout', (e) => (e.leftPage ? queue(e) : undefined), { passive: true })
}

export function browserSheenPage(doc: Document, win: Window): SheenPage {
  const surfaceOf = (target: EventTarget | null): SheenSurface | null => (target instanceof Element ? target.closest<HTMLElement>('.surf') : null)
  return {
    addEventListener: (type, listener, options) =>
      doc.addEventListener(
        type,
        (e) =>
          listener({
            pointerType: e.pointerType,
            clientX: e.clientX,
            clientY: e.clientY,
            surface: surfaceOf(e.target),
            leftPage: type === 'pointerout' && e.relatedTarget === null,
          }),
        options,
      ),
    requestAnimationFrame: (callback) => void win.requestAnimationFrame(callback),
    lit: () => win.getComputedStyle(doc.documentElement).getPropertyValue('--look-sheen').trim() !== 'none',
    onRestyle: (callback) =>
      new MutationObserver(callback).observe(doc.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-mode'] }),
  }
}
