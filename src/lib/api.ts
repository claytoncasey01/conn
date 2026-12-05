import { header, secret } from './apiKey.ts'
import { KEY_PROTOCOL_PREFIX, SESSION_ID, TERMINAL_PROTOCOL } from './terminal.ts'

export type ApiInit = Omit<RequestInit, 'headers'> & { headers?: Record<string, string> }

const API_PATH = /^\/api\//

const CLIMBS = /(^|\/)(\.|%2e){1,2}(\/|\?|#|$)|\\/i

// A path outside the server's /api routes is refused, so the secret goes nowhere else.
export function api(path: string, init: ApiInit = {}): Promise<Response> {
  if (!API_PATH.test(path) || CLIMBS.test(path)) return Promise.reject(new Error(`not an /api route: ${path.slice(0, 80)}`))
  return globalThis.fetch(path, { ...init, headers: { ...init.headers, ...header() } })
}

// The secret travels as the second subprotocol: a browser's WebSocket can set
// no header, and a URL leaks.
export function termSocket(id: string, key: string | null = secret(), host: string = location.host): WebSocket | null {
  if (key === null) return null
  if (!SESSION_ID.test(id)) return null
  return new WebSocket(`ws://${host}/api/term/${id}`, [TERMINAL_PROTOCOL, KEY_PROTOCOL_PREFIX + key])
}
