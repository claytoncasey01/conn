import type { MyPrRow, MyPrsView } from './types.ts'

export const needsMe = (r: MyPrRow, draftMaxTries: number): boolean => {
  const d = r.slackDraft
  if (!d) return false
  return d.state === 'failed' ? r.status === 'draft-failed' && d.tries >= draftMaxTries : r.status === 'ready' && d.state === 'saved'
}

export const readyCount = (view: MyPrsView | undefined): number => view?.rows.filter(r => needsMe(r, view.draftMaxTries)).length ?? 0
