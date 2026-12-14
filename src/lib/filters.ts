export interface Chip<T> { id: string; label: string; test: (item: T) => boolean }
export interface Group<T> { id: string; label: string; chips: Chip<T>[]; exclusive?: boolean }
export type Selection = Record<string, string[]>

export const emptySelection = (): Selection => ({})

export const isActive = (sel: Selection): boolean => Object.values(sel).some((ids) => ids.length > 0)

export const toggle = (sel: Selection, group: { id: string; exclusive?: boolean }, chipId: string): Selection => {
  const current = sel[group.id] ?? []
  let next: string[]
  if (current.includes(chipId)) next = current.filter((id) => id !== chipId)
  else next = group.exclusive ? [chipId] : [...current, chipId]
  const out: Selection = { ...sel }
  if (next.length) out[group.id] = next
  else delete out[group.id]
  return out
}

const passes = <T>(item: T, group: Group<T>, sel: Selection): boolean => {
  const ids = sel[group.id]
  if (!ids || ids.length === 0) return true
  return group.chips.some((chip) => ids.includes(chip.id) && chip.test(item))
}

export const matches = <T>(item: T, groups: Group<T>[], sel: Selection): boolean => groups.every((g) => passes(item, g, sel))

export const matching = <T>(items: T[], groups: Group<T>[], sel: Selection): T[] => items.filter((item) => matches(item, groups, sel))

export const chipCount = <T>(items: T[], groups: Group<T>[], sel: Selection, groupId: string, chipId: string): number => {
  const chip = groups.find((g) => g.id === groupId)?.chips.find((c) => c.id === chipId)
  if (!chip) return 0
  const others = groups.filter((g) => g.id !== groupId)
  return items.filter((item) => chip.test(item) && matches(item, others, sel)).length
}

export interface BarGroup {
  id: string
  label: string
  exclusive?: boolean
  cap?: number
  chips: { id: string; label: string; count?: number }[]
}

export const visibleChips = (g: BarGroup, selected: string[], expanded: boolean): { chips: BarGroup['chips']; hidden: number } => {
  if (!g.cap || expanded || g.chips.length <= g.cap) return { chips: g.chips, hidden: 0 }
  const chips = g.chips.filter((c, i) => i < g.cap! || selected.includes(c.id))
  return { chips, hidden: g.chips.length - chips.length }
}

export const barGroups = <T>(items: T[], groups: Group<T>[], sel: Selection): BarGroup[] =>
  groups.map((g) => ({
    id: g.id,
    label: g.label,
    exclusive: g.exclusive,
    chips: g.chips.map((c) => ({ id: c.id, label: c.label, count: chipCount(items, groups, sel, g.id, c.id) })),
  }))

export interface RepoChoice { id: string; label: string }

export const repoChoices = (repos: Iterable<string | null | undefined>, selected: readonly string[] = []): RepoChoice[] => {
  const out = new Map<string, string>()
  for (const r of repos) if (typeof r === 'string' && r !== '' && !out.has(r.toLowerCase())) out.set(r.toLowerCase(), r)
  for (const id of selected) if (!out.has(id)) out.set(id, id)
  if (out.size <= 1 && selected.length === 0) return []
  return [...out].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)).map(([id, label]) => ({ id, label }))
}

export const repoGroups = <T extends { repo?: string | null }>(items: readonly T[], sel: Selection): Group<T>[] => {
  const chips = repoChoices(items.map((i) => i.repo), Object.hasOwn(sel, 'repo') ? sel.repo : [])
  if (chips.length === 0) return []
  return [{ id: 'repo', label: 'Repo', chips: chips.map((c) => ({ id: c.id, label: c.label, test: (i: T) => (i.repo ?? '').toLowerCase() === c.id })) }]
}

export const repoBarGroups = (repos: readonly string[], counts: Record<string, number>, selected: readonly string[], cap?: number): BarGroup[] => {
  const chips = repoChoices(repos, selected)
  if (chips.length === 0) return []
  return [{ id: 'repo', label: 'Repo', cap, chips: chips.map((c) => ({ id: c.id, label: c.label, count: Object.hasOwn(counts, c.id) ? counts[c.id] : 0 })) }]
}
