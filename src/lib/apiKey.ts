// The secret arrives in the address fragment, which no request sends.
// It is kept in sessionStorage, never a cookie.

export const KEY = 'conn.apiKey'
const SECRET = /^[A-Za-z0-9_-]{43}$/
const PREFIX = '#k='

type Place = { hash: string; pathname: string; search: string }
type Hist = { replaceState(data: unknown, unused: string, url?: string): void }
type Store = Pick<Storage, 'getItem' | 'setItem'>

function storage(): Store | null {
  try {
    return globalThis.sessionStorage ?? null
  } catch {
    return null
  }
}

export function takeFromFragment(place: Place = location, hist: Hist = history, store: Store | null = storage()): boolean {
  if (!place.hash.startsWith(PREFIX)) return false
  const text = place.hash.slice(PREFIX.length)
  // Cleared even when it held no secret, so nothing that looks like one stays in the address bar.
  hist.replaceState(null, '', place.pathname + place.search)
  if (!SECRET.test(text)) return false
  try {
    store?.setItem(KEY, text)
  } catch {
    return false
  }
  return true
}

export function secret(store: Store | null = storage()): string | null {
  let text: string | null = null
  try {
    text = store?.getItem(KEY) ?? null
  } catch {
    return null
  }
  return text !== null && SECRET.test(text) ? text : null
}

export function header(store: Store | null = storage()): Record<string, string> {
  const text = secret(store)
  return text === null ? {} : { authorization: `Bearer ${text}` }
}

let listening = false

// Registered before the router's hashchange listener, so the router never sees #k=.
export function startTaking(): void {
  if (listening) return
  listening = true
  takeFromFragment()
  addEventListener('hashchange', () => void takeFromFragment())
}
