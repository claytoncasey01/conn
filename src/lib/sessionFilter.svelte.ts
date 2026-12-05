import { emptySelection, type Selection } from './filters.ts'

export const sessionFilter = $state({ selection: emptySelection() as Selection })
