import { emptySelection, type Selection } from './filters.ts'

export const myPrsFilter = $state({ selection: emptySelection() as Selection })
