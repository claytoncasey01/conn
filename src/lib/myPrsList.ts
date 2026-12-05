import type { MyPrsView } from './types.ts'

export function listState(view: Pick<MyPrsView, 'loaded' | 'error' | 'rows' | 'off'>): 'setup' | 'github-off' | 'loading' | 'error' | 'empty' | 'rows' {
  if (view.off === 'setup') return 'setup'
  if (view.off === 'github') return 'github-off'
  if (view.rows.length > 0) return 'rows'
  if (view.error) return 'error'
  return view.loaded ? 'empty' : 'loading'
}

export function errorText(view: Pick<MyPrsView, 'error' | 'rows'>): string | null {
  if (!view.error) return null
  return `${view.error}${view.rows.length ? ' The list below is from the last time it could be read.' : ''}`
}
