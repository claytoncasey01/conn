import { ICON_LIMITS, iconChoiceOf, iconChoiceText, iconKey, iconSpecFor, iconSvg, isClassic, type IconChoice, type IconSpec } from './theme/appIcon.ts'
import { theme } from './theme/theme.svelte.ts'
import defaultTheme from '../../themes/default/theme.json'
import type { ThemeManifest } from './theme/types.ts'

const KEY = 'conn:appIcon'

export interface IconBridge {
  postMessage(message: unknown): Promise<unknown>
}

export function findIconBridge(page: unknown = globalThis): IconBridge | null {
  const handler = (page as { webkit?: { messageHandlers?: { connIcon?: { postMessage?: unknown } } } }).webkit?.messageHandlers?.connIcon
  return typeof handler?.postMessage === 'function' ? (handler as IconBridge) : null
}

const bridge = findIconBridge()

const read = (key: string): string | null => {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}
const write = (key: string, value: string) => {
  try {
    localStorage.setItem(key, value)
  } catch {}
}

export const appIcon = $state({
  available: bridge !== null,
  choice: iconChoiceOf(read(KEY)) as IconChoice,
  error: null as string | null,
})

export const specFor = (choice: IconChoice): IconSpec =>
  iconSpecFor(choice, { list: theme.list, theme: theme.choice, fallback: defaultTheme as unknown as ThemeManifest })

export const svgUrl = (spec: IconSpec): string => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(iconSvg(spec))}`

async function png(spec: IconSpec): Promise<string> {
  const image = new Image()
  image.src = svgUrl(spec)
  await image.decode()
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = ICON_LIMITS.pixels
  const context = canvas.getContext('2d')
  if (!context) throw new Error('the page cannot draw')
  context.drawImage(image, 0, 0, ICON_LIMITS.pixels, ICON_LIMITS.pixels)
  const encoded = canvas.toDataURL('image/png').slice('data:image/png;base64,'.length)
  if ((encoded.length * 3) / 4 > ICON_LIMITS.maxBytes) throw new Error('the icon is too large')
  return encoded
}

let sending = false
let wanted: IconSpec | null = null
let sent: string | null = null

async function send(spec: IconSpec) {
  wanted = spec
  if (sending || !bridge) return
  sending = true
  try {
    while (wanted) {
      const next: IconSpec = wanted
      wanted = null
      const key = iconKey(next)
      if (key === sent) {
        appIcon.error = null
        continue
      }
      try {
        await bridge.postMessage(isClassic(next) ? { kind: 'classic' } : { kind: 'set', png: await png(next) })
        sent = key
        appIcon.error = null
      } catch (e) {
        appIcon.error = `The app icon did not change: ${e instanceof Error ? e.message : 'the app refused it'}`
      }
    }
  } finally {
    sending = false
  }
}

export function chooseIcon(choice: IconChoice): void {
  appIcon.choice = choice
  write(KEY, iconChoiceText(choice))
}

export function initAppIcon(): void {
  if (!bridge) return
  $effect.root(() => {
    $effect(() => {
      if (!theme.ready) return
      void send(specFor(appIcon.choice))
    })
  })
}
