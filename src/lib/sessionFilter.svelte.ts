import type { SessionSummary } from './types.ts'
import { identity } from './workspace.ts'
import { hideTerminal } from './terminalPanel.svelte.ts'
import { emptySelection, type Selection } from './filters.ts'

export const sessionFilter = $state({ selection: emptySelection() as Selection, provider: '', selected: '', started: '', fleet: false, query: '' })

export function showChat(session: SessionSummary) {
  hideTerminal()
  sessionFilter.fleet = false
  sessionFilter.provider = ''
  sessionFilter.selection = emptySelection()
  sessionFilter.query = ''
  sessionFilter.started = ''
  sessionFilter.selected = identity(session)
}
