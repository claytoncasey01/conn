import { attention, diffAlerts, newSeen, type Alert } from './alerts.ts'
import type { Where } from './alertSettings.ts'
import { findBridge, nativeRequest, nativeSettings, nativeShow, nativeStatus, permissionOf, type Permission } from './nativeNotify.ts'
import type { Snapshot } from './types.ts'

const KEY = 'conn:alerts'

const bridge = findBridge()

export const alerts = $state({
  where: (bridge ? 'app' : 'browser') as Where,
  supported: bridge !== null || typeof Notification !== 'undefined',
  permission: 'default' as Permission,
  enabled: false,
  blocked: false,
})

const stored = () => {
  try {
    return localStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}
const remember = (on: boolean) => {
  try {
    localStorage.setItem(KEY, on ? '1' : '0')
  } catch {}
}

function settle(permission: Permission) {
  alerts.permission = permission
  alerts.blocked = permission === 'denied' || permission === 'unavailable'
  alerts.enabled = stored() && permission === 'granted'
}

export async function readPermission() {
  if (bridge) settle(await nativeStatus(bridge))
  else if (alerts.supported) settle(permissionOf(Notification.permission))
}

void readPermission()
window.addEventListener('focus', () => void readPermission())

window.addEventListener('conn-notification-click', (event) => {
  const to = (event as CustomEvent<unknown>).detail
  if (typeof to === 'string' && to.startsWith('#/')) location.hash = to
})

export async function toggleAlerts() {
  if (!alerts.supported) return
  if (alerts.enabled) {
    alerts.enabled = false
    remember(false)
    return
  }
  const asked = alerts.permission === 'granted' ? 'granted' : bridge ? await nativeRequest(bridge) : permissionOf(await Notification.requestPermission())
  remember(asked === 'granted')
  settle(asked)
}

export async function openNotificationSettings() {
  if (bridge) await nativeSettings(bridge)
}

const seen = newSeen()
let count = 0

function applyTitle() {
  const base = document.title.replace(/^\(\d+\) /, '')
  const want = count ? `(${count}) ${base}` : base
  if (document.title !== want) document.title = want
}

let watching = false
function watchTitle() {
  if (watching) return
  watching = true
  const el = document.querySelector('title')
  if (el) new MutationObserver(applyTitle).observe(el, { childList: true, characterData: true, subtree: true })
}

function popUp(a: Alert) {
  if (bridge) {
    void nativeShow(bridge, a)
    return
  }
  try {
    const n = new Notification(a.title, { body: a.body, tag: a.tag })
    n.onclick = () => {
      window.focus()
      location.hash = a.href
      n.close()
    }
  } catch {}
}

export function onSnapshot(snap: Snapshot) {
  const raised = diffAlerts(seen, snap)
  count = attention(snap)
  watchTitle()
  applyTitle()
  if (!alerts.enabled || (document.hasFocus() && !document.hidden)) return
  for (const a of raised) popUp(a)
}
