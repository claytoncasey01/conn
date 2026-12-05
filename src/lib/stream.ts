// EventSource cannot send the secret's header, so the stream is read over fetch.
import { api } from './api.ts'

export const FRAME_CHARS_MAX = 16 << 20
export const RETRY_MS_DEFAULT = 1500
export const RETRY_MS_MIN = 500
export const RETRY_MS_MAX = 30_000

export type Parse = { buffer: string; data: string[]; dataChars: number; retryMs: number; skipLF: boolean }

export const newParse = (): Parse => ({ buffer: '', data: [], dataChars: 0, retryMs: RETRY_MS_DEFAULT, skipLF: false })

function restart(p: Parse): void {
  p.buffer = ''
  p.data = []
  p.dataChars = 0
  p.skipLF = false
}

export function feed(p: Parse, text: string): { events: string[]; overflow: boolean } {
  p.buffer += p.skipLF && text.startsWith('\n') ? text.slice(1) : text
  p.skipLF = false
  const events: string[] = []
  for (;;) {
    const end = p.buffer.search(/[\r\n]/)
    if (end < 0) break
    const line = p.buffer.slice(0, end)
    let next = end + 1
    if (p.buffer[end] === '\r') {
      if (end + 1 === p.buffer.length) p.skipLF = true
      else if (p.buffer[end + 1] === '\n') next = end + 2
    }
    p.buffer = p.buffer.slice(next)
    const event = line === '' ? dispatch(p) : field(p, line)
    if (event !== null) events.push(event)
  }
  if (p.buffer.length + p.dataChars > FRAME_CHARS_MAX) {
    restart(p)
    return { events, overflow: true }
  }
  return { events, overflow: false }
}

function dispatch(p: Parse): string | null {
  if (p.data.length === 0) return null
  const event = p.data.join('\n')
  p.data = []
  p.dataChars = 0
  return event
}

function field(p: Parse, line: string): null {
  if (line.startsWith(':')) return null
  const colon = line.indexOf(':')
  const name = colon < 0 ? line : line.slice(0, colon)
  let value = colon < 0 ? '' : line.slice(colon + 1)
  if (value.startsWith(' ')) value = value.slice(1)
  if (name === 'data') {
    p.data.push(value)
    p.dataChars += value.length + 1
  } else if (name === 'retry' && /^[0-9]{1,9}$/.test(value)) {
    p.retryMs = Math.min(RETRY_MS_MAX, Math.max(RETRY_MS_MIN, Number(value)))
  }
  return null
}

export type Handlers = { onData: (data: string) => void; onState: (connected: boolean) => void; onRefused?: () => void }
type Fetch = (path: string, init: { headers: Record<string, string>; cache: RequestCache; signal: AbortSignal }) => Promise<Response>
export type Deps = { fetch: Fetch; wait: (ms: number) => Promise<void> }

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))

export function startStream(path: string, handlers: Handlers, deps: Deps = { fetch: api, wait: sleep }): () => void {
  const p = newParse()
  let stopped = false
  let controller: AbortController | null = null
  void (async () => {
    while (!stopped) {
      controller = new AbortController()
      restart(p)
      await connect(path, p, handlers, deps.fetch, controller)
      handlers.onState(false)
      if (stopped) break
      await deps.wait(p.retryMs)
    }
  })()
  return () => {
    stopped = true
    controller?.abort()
  }
}

async function connect(path: string, p: Parse, handlers: Handlers, fetcher: Fetch, controller: AbortController): Promise<void> {
  try {
    const r = await fetcher(path, { headers: { accept: 'text/event-stream' }, cache: 'no-store', signal: controller.signal })
    if (!r.ok || !r.body) {
      if (r.status === 401) handlers.onRefused?.()
      await r.body?.cancel().catch(() => {})
      return
    }
    handlers.onState(true)
    const reader = r.body.pipeThrough(new TextDecoderStream()).getReader()
    for (;;) {
      const { done, value } = await reader.read()
      if (done) return
      const out = feed(p, value)
      for (const event of out.events) handlers.onData(event)
      if (out.overflow) {
        controller.abort()
        return
      }
    }
  } catch {
  }
}
