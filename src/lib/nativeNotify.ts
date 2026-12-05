import { oneLine, type Alert } from './alerts.ts'

// Inside Conn.app, WebKit answers the Web Notification API with `denied`, so alerts go to the app.

export type Permission = 'default' | 'granted' | 'denied' | 'unavailable'

export interface Bridge {
  postMessage(message: unknown): Promise<unknown>
}

export const NOTIFICATION_LIMITS = { title: 256, body: 1024, tag: 128, href: 512 } as const

export function findBridge(page: unknown = globalThis): Bridge | null {
  const handler = (page as { webkit?: { messageHandlers?: { connNotify?: { postMessage?: unknown } } } }).webkit?.messageHandlers?.connNotify
  return typeof handler?.postMessage === 'function' ? (handler as Bridge) : null
}

const PERMISSIONS: readonly Permission[] = ['default', 'granted', 'denied', 'unavailable']

export const permissionOf = (answer: unknown): Permission => (PERMISSIONS.includes(answer as Permission) ? (answer as Permission) : 'unavailable')

export const fitNotification = (alert: Alert): Alert => ({
  title: oneLine(alert.title, NOTIFICATION_LIMITS.title - 1),
  body: oneLine(alert.body, NOTIFICATION_LIMITS.body - 1),
  tag: alert.tag.slice(0, NOTIFICATION_LIMITS.tag),
  href: alert.href,
})

async function ask(bridge: Bridge, message: object): Promise<Permission> {
  try {
    return permissionOf(await bridge.postMessage(message))
  } catch {
    return 'unavailable'
  }
}

export const nativeStatus = (bridge: Bridge): Promise<Permission> => ask(bridge, { kind: 'status' })

export const nativeRequest = (bridge: Bridge): Promise<Permission> => ask(bridge, { kind: 'request' })

export async function nativeShow(bridge: Bridge, alert: Alert): Promise<void> {
  try {
    await bridge.postMessage({ kind: 'show', ...fitNotification(alert) })
  } catch {}
}

export async function nativeSettings(bridge: Bridge): Promise<void> {
  try {
    await bridge.postMessage({ kind: 'settings' })
  } catch {}
}
