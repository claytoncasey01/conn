import type { MyPrRow } from './types.ts'

export type MyPrsSort = 'opened' | 'comment'

export function sortRows(rows: MyPrRow[], by: MyPrsSort): MyPrRow[] {
  const key = (r: MyPrRow) => (by === 'comment' ? r.lastCommentAt : r.createdAt)
  return [...rows].sort((a, b) => key(b) - key(a))
}

type Store = Pick<Storage, 'getItem' | 'setItem'>
const SORT_KEY = 'conn.myprs.sort'

const browserStore = (): Store | null => {
  try {
    return globalThis.localStorage ?? null
  } catch {
    return null
  }
}

export function loadSort(storage: Store | null = browserStore()): MyPrsSort {
  try {
    return storage?.getItem(SORT_KEY) === 'comment' ? 'comment' : 'opened'
  } catch {
    return 'opened'
  }
}

export function saveSort(by: MyPrsSort, storage: Store | null = browserStore()): void {
  try {
    storage?.setItem(SORT_KEY, by)
  } catch {
  }
}
