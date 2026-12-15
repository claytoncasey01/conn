import type { SessionSummary } from './types.ts'
import { identity } from './workspace.ts'
import { hideTerminal } from './terminalPanel.svelte.ts'
import { emptySelection, type Selection } from './filters.ts'

export const sessionFilter = $state({ selection: emptySelection() as Selection, provider: '', selected: '', started: '', fleet: false, query: '' })

export function showProvider(app: string) {
  sessionFilter.provider = app
  sessionFilter.selection = emptySelection()
  sessionFilter.query = ''
}

export function showChat(session: SessionSummary) {
  hideTerminal()
  showProvider('')
  sessionFilter.fleet = false
  sessionFilter.started = ''
  sessionFilter.selected = identity(session)
}
