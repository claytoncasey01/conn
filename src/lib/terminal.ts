import type { IDisposable, IFunctionIdentifier, IParser, ITerminalOptions } from '@xterm/xterm'

// The secret rides as a subprotocol, never in the URL, a cookie or the DOM.
export const TERMINAL_PROTOCOL = 'conn.term.v1'
export const KEY_PROTOCOL_PREFIX = 'conn.key.'
export const SESSION_ID = /^[0-9a-f]{32}$/

export const INPUT_BYTES_MAX = 64 << 10
export const FRAME_BYTES_MAX = INPUT_BYTES_MAX + 256
const PASTE_MARKER_BYTES = 12
export const PASTE_BYTES_MAX = INPUT_BYTES_MAX - PASTE_MARKER_BYTES
export const SIZE_MAX = 1000
export const CELLS_MAX = 1 << 18
export const SCROLLBACK_LINES = 5000
export const RESIZE_DEBOUNCE_MS = 150
const SERVER_FRAME_CHARS_MAX = 64
const LINK_CHARS_MAX = 2048

export const QUIET_CSI: readonly IFunctionIdentifier[] = [
  { final: 'c' },
  { prefix: '>', final: 'c' },
  { prefix: '=', final: 'c' },
  { final: 'n' },
  { prefix: '?', final: 'n' },
  { prefix: '>', final: 'q' },
  { intermediates: '$', final: 'p' },
  { prefix: '?', intermediates: '$', final: 'p' },
  { prefix: '?', final: 'u' },
  { final: 't' },
  { final: 'x' },
]

export const QUIET_DCS: readonly IFunctionIdentifier[] = [
  { intermediates: '$', final: 'q' },
  { intermediates: '+', final: 'q' },
]

export const QUIET_OSC: readonly number[] = [
  0, 1, 2, 4, 5, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 52, 104, 105, 110, 111, 112, 113, 114, 115, 116, 117, 118, 119,
]

const taken = () => true

// A handler added later runs first, and xterm.js adds its own at construction.
export function silence(parser: IParser): IDisposable[] {
  return [
    ...QUIET_CSI.map(id => parser.registerCsiHandler(id, taken)),
    ...QUIET_DCS.map(id => parser.registerDcsHandler(id, taken)),
    ...QUIET_OSC.map(ident => parser.registerOscHandler(ident, taken)),
  ]
}

export function linkTarget(text: string, ownOrigin: string): string | null {
  if (text.length > LINK_CHARS_MAX) return null
  let url: URL
  try {
    url = new URL(text)
  } catch {
    return null
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return null
  if (url.hostname === '') return null
  if (url.username !== '' || url.password !== '') return null
  // A page of Conn would load in the app window, which keeps its own pages there.
  if (url.origin === ownOrigin) return null
  return url.href
}

export type LinkCallbacks = {
  activate(event: MouseEvent, uri: string): void
  hover(event: MouseEvent, uri: string): void
  leave(event: MouseEvent, uri: string): void
}

const NO_LINKS: LinkCallbacks = { activate: () => {}, hover: () => {}, leave: () => {} }

export const MINIMUM_CONTRAST = 4.5

export function terminalOptions(links: LinkCallbacks = NO_LINKS): ITerminalOptions {
  return {
    allowProposedApi: true,
    altClickMovesCursor: false,
    convertEol: false,
    cursorBlink: false,
    disableStdin: false,
    ignoreBracketedPasteMode: false,
    logLevel: 'off',
    macOptionClickForcesSelection: false,
    macOptionIsMeta: false,
    minimumContrastRatio: MINIMUM_CONTRAST,
    rightClickSelectsWord: false,
    screenReaderMode: false,
    scrollback: SCROLLBACK_LINES,
    scrollOnUserInput: true,
    tabStopWidth: 8,
    linkHandler: { activate: links.activate, hover: links.hover, leave: links.leave, allowNonHttpProtocols: false },
    windowOptions: {
      restoreWin: false, minimizeWin: false, setWinPosition: false, setWinSizePixels: false, raiseWin: false, lowerWin: false,
      refreshWin: false, setWinSizeChars: false, maximizeWin: false, fullscreenWin: false, getWinState: false,
      getWinPosition: false, getWinSizePixels: false, getScreenSizePixels: false, getCellSizePixels: false,
      getWinSizeChars: false, getScreenSizeChars: false, getIconTitle: false, getWinTitle: false, pushTitle: false,
      popTitle: false,
    },
  }
}

const FOCUS_REPORTS = new Set(['\x1b[I', '\x1b[O'])
const SGR_MOUSE = /^\x1b\[<(\d+);\d+;\d+([Mm])$/
const MOTION_BIT = 32

// Focus reports count as input to the host; a mouse report only while focused,
// or a passing pointer types.
export function forwardable(data: string, focused: boolean): boolean {
  if (FOCUS_REPORTS.has(data)) return false
  if (SGR_MOUSE.test(data)) return focused
  return true
}

export const isMouseReport = (data: string): boolean => SGR_MOUSE.test(data)
export const isMouseRelease = (data: string): boolean => SGR_MOUSE.exec(data)?.[2] === 'm'
export function isMotionReport(data: string): boolean {
  const report = SGR_MOUSE.exec(data)
  if (!report) return false
  return report[2] === 'M' && (Number(report[1]) & MOTION_BIT) !== 0
}

const PASTE_MARKERS = /\x1b\[20[01]~/g
const PASTE_CONTROLS = /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g

export const cleanPaste = (text: string): string => text.replace(PASTE_MARKERS, '').replace(PASTE_CONTROLS, '')

export const hasLineBreak = (text: string): boolean => /[\r\n]/.test(text)

const LONE_SURROGATE = /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g

const encoder = new TextEncoder()
const utf8Length = (text: string): number => encoder.encode(text).length

const inputFrameText = (text: string): string => JSON.stringify({ t: 'input', d: text })

export function inputFrame(data: string): string | null {
  if (data.length > INPUT_BYTES_MAX) return null
  if (data === '') return null
  const text = data.replace(LONE_SURROGATE, '\uFFFD')
  if (utf8Length(text) > INPUT_BYTES_MAX) return null
  const frame = inputFrameText(text)
  if (utf8Length(frame) > FRAME_BYTES_MAX) return null
  return frame
}

export type Size = { cols: number; rows: number }

export function fitSize(proposed: Size | undefined): Size | null {
  if (!proposed) return null
  const cols = Math.min(SIZE_MAX, Math.floor(proposed.cols))
  const rows = Math.min(SIZE_MAX, Math.floor(proposed.rows))
  if (!(cols >= 1) || !(rows >= 1)) return null
  return { cols, rows: Math.min(rows, Math.floor(CELLS_MAX / cols)) }
}

export type ServerFrame = { t: 'replay-end' } | { t: 'paste-closed' } | { t: 'exit'; code: number }

export function parseFrame(text: string): ServerFrame | null {
  if (text.length > SERVER_FRAME_CHARS_MAX) return null
  let value: unknown
  try {
    value = JSON.parse(text)
  } catch {
    return null
  }
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return null
  const frame = value as Record<string, unknown>
  const keys = Object.keys(frame).sort().join(',')
  if (frame.t === 'replay-end' && keys === 't') return { t: 'replay-end' }
  if (frame.t === 'paste-closed' && keys === 't') return { t: 'paste-closed' }
  if (frame.t === 'exit' && keys === 'code,t' && Number.isInteger(frame.code)) return { t: 'exit', code: frame.code as number }
  return null
}

export type Notice = { text: string; reconnect: boolean }

const RATE_REASON = "input over the session's rate"

const REASONS: Record<string, string> = {
  "input over the session's rate": 'Conn closed the terminal: input came faster than the session takes it. Nothing more was typed.',
  'malformed frame': 'Conn closed the terminal: it refused a frame from this page.',
  'terminal size out of range': 'Conn closed the terminal: it refused the size this page asked for.',
  "fell behind the program's output": 'The terminal fell behind the program\'s output and was closed.',
  'the replay took too long to write': 'The terminal took too long to catch up with the program and was closed.',
}

export function closeNotice(code: number, reason: string, exitCode: number | null): Notice {
  if (exitCode !== null) return { text: `The program exited with code ${exitCode}.`, reconnect: false }
  const known = Object.hasOwn(REASONS, reason) ? REASONS[reason] : null
  switch (code) {
    case 1001:
      return { text: 'Conn is stopping, so the terminal closed.', reconnect: true }
    case 1013:
      return { text: known ?? 'The terminal fell behind and was closed.', reconnect: true }
    case 1006:
      return { text: 'Could not attach to the terminal: the session may have ended, or has as many viewers as it takes.', reconnect: true }
    case 1008:
      if (reason === RATE_REASON) return { text: REASONS[RATE_REASON], reconnect: true }
      return { text: known ?? 'Conn closed the terminal: it refused input from this page.', reconnect: false }
    case 1003:
    case 1009:
      return { text: 'Conn closed the terminal: it refused a frame from this page.', reconnect: false }
    case 1011:
      return { text: 'The terminal failed.', reconnect: false }
    default:
      return { text: `The terminal closed (code ${code}).`, reconnect: false }
  }
}

export type Socket = Pick<WebSocket, 'binaryType' | 'protocol' | 'send' | 'close' | 'onopen' | 'onmessage' | 'onclose' | 'onerror'>

export type Screen = { reset(): void; write(data: Uint8Array, done: () => void): void }

// Past WRITE_PENDING_BYTES_MAX the terminal closes before xterm.js's own queue
// reaches the 50 MB at which it throws.
export const WRITE_PENDING_BYTES_MAX = 16 << 20
export const WRITE_PENDING_BYTES_HIGH = 1 << 20
export const WRITE_PENDING_BYTES_LOW = 256 << 10
export const HOLD_QUIET_MS = 1500

export type Phase = 'connecting' | 'replaying' | 'live' | 'ended' | 'closed'
export type View = {
  phase: Phase
  exitCode: number | null
  notice: Notice | null
  note: string
  lagging: boolean
  held: boolean
  pasteClosed: boolean
}

export type Link = {
  input(data: string, focused: boolean): void
  drawing(): boolean
  dismiss(): void
  resize(size: Size): void
  detach(): void
}

export type Frame = (run: () => void) => void

export type AttachOptions = { frame: Frame; heard?: () => void; now?: () => number }

const NORMAL_CLOSE = 1000
export const TOO_LARGE = `That is too large to type at once: at most ${PASTE_BYTES_MAX >> 10} KiB, sent whole. Nothing was typed.`
const HELD = 'The terminal is catching up with the program, so keys other than Ctrl-C are held. Once it has, press a key to type again, or Dismiss.'
export const PASTE_CLOSED = 'A paste was cut short and has been closed. Check the screen before typing.'
const RELEASED = 'Typing again. The key that ended the hold was not typed.'
// Interrupts always go through a hold, so the person can stop a program that floods its terminal.
const INTERRUPTS = new Set(['\x03', '\x1c'])

export function statusText(view: View): string {
  if (view.phase === 'ended') {
    if (view.exitCode !== null) return `Exited · ${view.exitCode}`
    return STATUS.ended
  }
  if (view.phase === 'closed') return STATUS.closed
  if (view.lagging) return 'Catching up…'
  if (view.held) return 'Held: press a key or click Dismiss'
  return STATUS[view.phase]
}

const STATUS: Record<Phase, string> = { connecting: 'Connecting…', replaying: 'Catching up…', live: 'Live', ended: 'Ended', closed: 'Closed' }
const FELL_BEHIND: Notice = { text: 'This page fell behind the program\'s output, so the terminal was closed.', reconnect: true }

export function attach(open: () => Socket | null, screen: Screen, show: (view: View) => void, options: AttachOptions): Link {
  const { frame } = options
  const heard = options.heard ?? (() => {})
  const now = options.now ?? (() => performance.now())
  let view: View = { phase: 'connecting', exitCode: null, notice: null, note: '', lagging: false, held: false, pasteClosed: false }
  let holdNote = ''
  let inputNote = ''
  let pasteClosedAt: number | null = null
  const noteNow = (): string => [pasteClosedAt === null ? '' : PASTE_CLOSED, inputNote, holdNote].filter(Boolean).join(' ')
  const noted = (next: Partial<View> = {}) => update({ ...next, note: noteNow(), pasteClosed: pasteClosedAt !== null })
  const ends = (next: Partial<View>) => {
    holdNote = ''
    inputNote = ''
    pasteClosedAt = null
    noted({ ...next, held: false, lagging: false })
  }
  let heldAt = 0
  let caughtUpAt = 0
  let wanted: Size | null = null
  let sent: Size | null = null
  let detached = false
  let pending = 0
  let motion: string | null = null
  const update = (next: Partial<View>) => {
    view = { ...view, ...next }
    if (!detached) show(view)
  }
  screen.reset()
  show(view)
  const socket = open()
  if (!socket) {
    update({ phase: 'closed', notice: closeNotice(1006, '', null) })
    return { input: () => {}, drawing: () => false, dismiss: () => {}, resize: () => {}, detach: () => {} }
  }
  socket.binaryType = 'arraybuffer'
  const opened = () => view.phase !== 'connecting' && view.phase !== 'closed'
  const sendSize = () => {
    if (!wanted || !opened()) return
    if (sent && sent.cols === wanted.cols && sent.rows === wanted.rows) return
    sent = wanted
    socket.send(JSON.stringify({ t: 'resize', cols: wanted.cols, rows: wanted.rows }))
  }
  const fellBehind = () => {
    if (view.phase === 'closed') return
    socket.close(NORMAL_CLOSE)
    ends({ phase: 'closed', notice: FELL_BEHIND })
  }
  const drawn = (size: number) => () => {
    pending -= size
    if (view.lagging && pending < WRITE_PENDING_BYTES_LOW) {
      caughtUpAt = now()
      update({ lagging: false })
    }
  }
  const draw = (data: ArrayBuffer) => {
    const size = data.byteLength
    if (pending + size > WRITE_PENDING_BYTES_MAX) return fellBehind()
    pending += size
    try {
      screen.write(new Uint8Array(data), drawn(size))
    } catch {
      return fellBehind()
    }
    if (!view.lagging && pending > WRITE_PENDING_BYTES_HIGH) update({ lagging: true })
  }
  const replayDrawn = () => {
    try {
      screen.write(new Uint8Array(0), () => {
        if (view.phase === 'replaying') update({ phase: 'live' })
      })
    } catch {
      fellBehind()
    }
  }
  socket.onopen = () => {
    if (socket.protocol !== TERMINAL_PROTOCOL) {
      socket.close(NORMAL_CLOSE)
      update({ phase: 'closed', notice: closeNotice(1006, '', null) })
      return
    }
    update({ phase: 'replaying' })
    sendSize()
  }
  socket.onmessage = (event: MessageEvent<unknown>) => {
    if (detached || view.phase === 'closed') return
    if (event.data instanceof ArrayBuffer) {
      heard()
      return draw(event.data)
    }
    if (typeof event.data !== 'string') return
    const message = parseFrame(event.data)
    if (message?.t === 'replay-end') {
      if (view.phase === 'replaying') replayDrawn()
    } else if (message?.t === 'paste-closed') {
      pasteClosedAt = now()
      noted()
    } else if (message?.t === 'exit') {
      ends({ phase: 'ended', exitCode: message.code, notice: closeNotice(NORMAL_CLOSE, '', message.code) })
    }
  }
  socket.onclose = (event: CloseEvent) => {
    if (view.phase === 'ended') return
    if (view.phase === 'closed') return
    ends({ phase: 'closed', notice: closeNotice(event.code, event.reason, null) })
  }
  socket.onerror = () => {}
  const typeFrames = (data: string) => {
    const text = inputFrame(data)
    if (text === null) {
      inputNote = TOO_LARGE
      noted()
      return
    }
    socket.send(text)
    if (isMouseReport(data)) return
    holdNote = ''
    inputNote = ''
    if (pasteClosedAt !== null) {
      if (now() - pasteClosedAt >= HOLD_QUIET_MS) pasteClosedAt = null
    }
    if (view.note !== noteNow()) noted()
  }
  const holds = (data: string): boolean => {
    const at = now()
    if (isMouseReport(data)) return view.held || view.lagging
    if (view.held) {
      const quiet = at - Math.max(heldAt, caughtUpAt) >= HOLD_QUIET_MS
      heldAt = at
      if (view.lagging || !quiet) return true
      holdNote = RELEASED
      noted({ held: false })
      return true
    }
    if (!view.lagging) return false
    heldAt = at
    holdNote = HELD
    noted({ held: true })
    return true
  }
  const interrupt = (data: string) => {
    if (view.phase !== 'live') {
      if (view.phase !== 'replaying') return
    }
    sendMotion()
    socket.send(inputFrameText(data))
  }
  const sendMotion = () => {
    const held = motion
    motion = null
    if (held === null) return
    if (detached || view.phase !== 'live') return
    typeFrames(held)
  }
  return {
    input(data, focused) {
      if (INTERRUPTS.has(data)) return interrupt(data)
      if (view.phase !== 'live') return
      if (!forwardable(data, focused)) return
      if (holds(data)) return
      if (isMotionReport(data)) {
        if (motion === null) frame(sendMotion)
        motion = data
        return
      }
      sendMotion()
      typeFrames(data)
    },
    drawing: () => pending > 0,
    dismiss() {
      holdNote = ''
      pasteClosedAt = null
      noted({ held: false })
    },
    resize(size) {
      const fitted = fitSize(size)
      if (!fitted) return
      wanted = fitted
      sendSize()
    },
    detach() {
      detached = true
      motion = null
      socket.close(NORMAL_CLOSE)
    },
  }
}
