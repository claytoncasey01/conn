import { covered, repoName } from './settingsModel.ts'

export const legacyCountText = (n: number): string => `${n} old review ${n === 1 ? 'record' : 'records'} conn could not place`

export function legacyChoices(allow: readonly string[] | null, seen: readonly string[]): string[] {
  const out = new Set<string>()
  for (const p of allow ?? []) if (!p.endsWith('/*') && repoName(p)) out.add(p.toLowerCase())
  for (const r of seen) if (repoName(r) && covered(r, allow)) out.add(r.toLowerCase())
  return [...out].sort()
}

export function legacyProblem(raw: string, allow: readonly string[] | null): string | null {
  const repo = raw.trim()
  if (!repo) return 'Write the repository as owner/repo'
  if (!repoName(repo)) return 'Write the repository as owner/repo'
  if (!covered(repo, allow)) return `${repo} is not an allowed repository`
  return null
}
