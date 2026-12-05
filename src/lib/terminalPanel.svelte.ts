export const terminalPanel = $state({ open: null as string | null })

export function showTerminal(id: string): void {
  terminalPanel.open = id
}

export function toggleTerminal(id: string): void {
  terminalPanel.open = terminalPanel.open === id ? null : id
}

export function hideTerminal(): void {
  terminalPanel.open = null
}

let loading: Promise<typeof import('./Terminal.svelte')> | null = null
export function loadTerminal(): Promise<typeof import('./Terminal.svelte')> {
  loading ??= import('./Terminal.svelte')
  return loading
}
