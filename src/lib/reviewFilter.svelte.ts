import { emptySelection, type Selection } from './filters.ts'

export const reviewFilter = $state({ selection: emptySelection() as Selection })
