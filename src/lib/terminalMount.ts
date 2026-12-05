import type { ITerminalAddon, ITerminalOptions, ITheme, Terminal } from '@xterm/xterm'
import { attach, cleanPaste, fitSize, hasLineBreak, inputFrame, isMouseRelease, isMouseReport, linkTarget, PASTE_CLOSED, RESIZE_DEBOUNCE_MS, silence, terminalOptions, TOO_LARGE } from './terminal.ts'
import type { Frame, LinkCallbacks, Link, Size, Socket, View } from './terminal.ts'

export type Term = Pick<
  Terminal,
  | 'parser' | 'modes' | 'cols' | 'rows' | 'options' | 'unicode' | 'loadAddon' | 'open' | 'onData' | 'write' | 'reset'
  | 'resize' | 'paste' | 'blur' | 'attachCustomWheelEventHandler' | 'attachCustomKeyEventHandler' | 'dispose'
>
export type Fit = ITerminalAddon & { proposeDimensions(): Size | undefined }
export type Host = Pick<HTMLElement, 'addEventListener' | 'removeEventListener'>

export type Look = { theme: ITheme; font: string; size: number }

export type Ask = { kind: 'link'; url: string; host: string } | { kind: 'paste'; lines: number }
export type PanelView = View & { ask: Ask | null; hover: string }

export type MountDeps = {
  host: Host
  page: Host
  makeTerminal(options: ITerminalOptions): Term
  makeFit(): Fit
  makeUnicode(): ITerminalAddon
  openSocket(): Socket | null
  watchSize(changed: () => void): { disconnect(): void }
  later(run: () => void, ms: number): () => void
  frame: Frame
  openLink(url: string): void
  ownOrigin: string
  leave(): void
  show(view: PanelView): void
  look: Look
}

export type Panel = {
  reconnect(): void
  stop(): void
  setLook(look: Look): void
  confirm(event: { isTrusted: boolean }): void
  dismiss(event: { isTrusted: boolean }): void
  cancel(): void
}

export const PASTE_CONFIRM_MS = 30_000

export const LEAVE_KEY = 'F6'

export const LEAVE_HINT = `${LEAVE_KEY} or Shift-Esc`

const leaves = (event: KeyboardEvent): boolean => event.key === LEAVE_KEY || (event.key === 'Escape' && event.shiftKey)

// Events a script could make are dropped before xterm.js sees them, unless real.
export const REAL_EVENTS_ONLY = [
  'keydown', 'keypress', 'keyup', 'beforeinput', 'input', 'compositionstart', 'compositionupdate', 'compositionend',
  'mousedown', 'mouseup', 'mousemove', 'click', 'dblclick', 'auxclick', 'contextmenu', 'wheel', 'pointerdown', 'pointerup',
  'pointermove', 'touchstart', 'touchmove', 'touchend',
] as const

const UNICODE_VERSION = '11'
const LINK_REFUSED = 'This link does not open from the terminal: only web pages outside Conn do.'
const PASTE_STALE = 'The screen changed, so the paste was not sent. Paste again to be asked again.'
const PASTE_EXPIRED = 'The paste waited too long for a confirmation, so it was not sent.'
const PASTE_NOT_LIVE = 'The terminal is not live, so the paste was not sent.'
const PASTE_START = '\x1b[200~'
const PASTE_END = '\x1b[201~'

type Listener = { type: string; run: (event: Event) => void }

export function mount(deps: MountDeps): Panel {
  let term: Term | null = null
  let fit: Fit | null = null
  let link: Link | null = null
  let look = deps.look
  let base: View = { phase: 'connecting', exitCode: null, notice: null, note: '', lagging: false, held: false, pasteClosed: false }
  let ask: Ask | null = null
  let held = ''
  let hover = ''
  let note = ''
  let cancelHeld = () => {}
  let stopped = false
  let focused = false
  let windowLeft = false
  let focusingClick = false
  let cancelMeasure = () => {}

  const render = () => {
    if (!stopped) deps.show({ ...base, note: shownNote(), ask, hover })
  }

  const shownNote = (): string => {
    if (note === '') return base.note
    if (!base.pasteClosed) return note
    const rest = base.note.slice(PASTE_CLOSED.length).trim()
    return [PASTE_CLOSED, note, rest].filter(Boolean).join(' ')
  }

  const shown = (next: View) => {
    if (next.note !== base.note) {
      if (next.note !== '') note = ''
    }
    base = next
    render()
  }

  const links: LinkCallbacks = {
    hover(_event, uri) {
      const target = linkTarget(uri, deps.ownOrigin)
      hover = target === null ? LINK_REFUSED : `Link to ${new URL(target).host}: hold Cmd or Ctrl and click to open ${target}`
      render()
    },
    leave() {
      hover = ''
      render()
    },
    activate(event, uri) {
      if (!event.isTrusted) return
      const target = linkTarget(uri, deps.ownOrigin)
      if (target === null) {
        hover = LINK_REFUSED
        return render()
      }
      if (!event.metaKey && !event.ctrlKey) return links.hover(event, uri)
      ask = { kind: 'link', url: target, host: new URL(target).host }
      render()
    },
  }

  const measure = () => {
    if (!term || !fit) return
    const size = fitSize(fit.proposeDimensions())
    if (!size) return
    if (size.cols !== term.cols || size.rows !== term.rows) term.resize(size.cols, size.rows)
    link?.resize(size)
  }

  const typed = (data: string) => {
    if (focusingClick && isMouseReport(data)) {
      if (isMouseRelease(data)) focusingClick = false
      return
    }
    if (note !== '') {
      note = ''
      render()
    }
    link?.input(data, focused)
  }

  const keyed = (event: KeyboardEvent): boolean => {
    if (!event.isTrusted) return false
    if (!leaves(event)) return true
    if (event.type === 'keydown') {
      term?.blur()
      deps.leave()
    }
    return false
  }

  const open = () => {
    const made = deps.makeTerminal({ ...terminalOptions(links), theme: look.theme, fontFamily: look.font, fontSize: look.size })
    // The queries are taken here before xterm.js's own answers.
    silence(made.parser)
    made.loadAddon(deps.makeUnicode())
    made.unicode.activeVersion = UNICODE_VERSION
    const fitter = deps.makeFit()
    made.loadAddon(fitter)
    made.attachCustomWheelEventHandler(event => event.isTrusted && focused)
    made.attachCustomKeyEventHandler(keyed)
    made.open(deps.host as HTMLElement)
    made.onData(typed)
    term = made
    fit = fitter
    const screen = { reset: () => made.reset(), write: (data: Uint8Array, done: () => void) => made.write(data, done) }
    link = attach(deps.openSocket, screen, shown, { frame: deps.frame, heard: () => dropHeld(PASTE_STALE) })
    measure()
  }

  function dropHeld(why: string) {
    if (ask?.kind !== 'paste') return
    cancelHeld()
    ask = null
    held = ''
    note = why
    render()
  }

  const close = () => {
    cancelHeld()
    note = ''
    link?.detach()
    term?.dispose()
    link = null
    term = null
    fit = null
    ask = null
    held = ''
    hover = ''
  }

  const paste = (text: string) => {
    if (!term) return
    if (!link) return
    if (base.phase !== 'live') return
    if (base.held) {
      note = PASTE_NOT_LIVE
      return render()
    }
    const clean = cleanPaste(text)
    if (clean === '') return
    if (inputFrame(PASTE_START + clean.replace(/\r?\n/g, '\r') + PASTE_END) === null) {
      note = TOO_LARGE
      return render()
    }
    note = ''
    const asks = !term.modes.bracketedPasteMode || link.drawing() || base.lagging
    if (hasLineBreak(clean) && asks) {
      cancelHeld()
      held = clean
      ask = { kind: 'paste', lines: clean.split(/\r\n|\r|\n/).length }
      cancelHeld = deps.later(() => dropHeld(PASTE_EXPIRED), PASTE_CONFIRM_MS)
      return render()
    }
    render()
    term.paste(clean)
  }

  const listeners: Listener[] = [
    ...REAL_EVENTS_ONLY.map((type): Listener => ({
      type,
      run: event => {
        if (event.isTrusted) return
        event.preventDefault()
        event.stopImmediatePropagation()
      },
    })),
    {
      type: 'pointerdown',
      run: event => {
        if (!event.isTrusted) return
        focusingClick = !focused || windowLeft
        windowLeft = false
      },
    },
    {
      type: 'paste',
      run: event => {
        event.preventDefault()
        event.stopImmediatePropagation()
        if (event.isTrusted) paste((event as ClipboardEvent).clipboardData?.getData('text/plain') ?? '')
      },
    },
    { type: 'drop', run: event => event.preventDefault() },
    { type: 'focusin', run: () => (focused = true) },
    { type: 'focusout', run: () => (focused = false) },
  ]
  for (const each of listeners) deps.host.addEventListener(each.type, each.run, { capture: true })
  const left = () => (windowLeft = true)
  deps.page.addEventListener('blur', left)
  const watcher = deps.watchSize(() => {
    cancelMeasure()
    cancelMeasure = deps.later(measure, RESIZE_DEBOUNCE_MS)
  })
  open()

  return {
    reconnect() {
      if (stopped) return
      close()
      open()
    },
    stop() {
      if (stopped) return
      stopped = true
      cancelMeasure()
      watcher.disconnect()
      for (const each of listeners) deps.host.removeEventListener(each.type, each.run, { capture: true })
      deps.page.removeEventListener('blur', left)
      close()
    },
    setLook(next) {
      look = next
      if (!term) return
      term.options.theme = next.theme
      if (term.options.fontFamily === next.font) return
      term.options.fontFamily = next.font
      measure()
    },
    confirm(event) {
      if (!event.isTrusted) return
      const waiting = ask
      const text = held
      cancelHeld()
      ask = null
      held = ''
      if (waiting?.kind === 'link') deps.openLink(waiting.url)
      if (waiting?.kind === 'paste') {
        if (base.phase === 'live' && !base.lagging && !base.held) term?.paste(text)
        else note = PASTE_NOT_LIVE
      }
      render()
    },
    dismiss(event) {
      if (!event.isTrusted) return
      link?.dismiss()
    },
    cancel() {
      cancelHeld()
      ask = null
      held = ''
      render()
    },
  }
}
