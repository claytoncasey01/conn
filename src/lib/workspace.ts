import type { SessionDetail, SessionSummary, ToolSession } from './types.ts'
import { statusDot, statusLabel, toolDot, toolLabel } from './sessionStatus.ts'
import { endedLabel } from './endedRow.ts'

export type Drafts = Record<string, { text: string; sending: boolean; notice: string; error: string }>
export type Row = SessionDetail | ToolSession

export const provider = (row: Row) => 'tool' in row ? row.toolName : 'Claude Code'
export const title = (row: Row) => 'tool' in row ? row.project || row.cwd || row.toolName : row.name
export const identity = (row: SessionSummary | ToolSession) => 'tool' in row ? row.tool + ':' + row.id : 'claude:' + row.id + ':' + row.sessionId
export const dot = (row: Row) => 'tool' in row ? toolDot(row) : statusDot(row.status)
export const status = (row: Row) => 'tool' in row ? toolLabel(row)
  : row.hosted && row.exitCode !== undefined ? endedLabel(row.exitCode) : statusLabel(row.status)

export function providers(rows: Row[]) {
  const counts = new Map<string, number>()
  for (const row of rows) {
    const name = provider(row)
    counts.set(name, (counts.get(name) ?? 0) + 1)
  }
  return [...counts].sort(([a], [b]) => a === 'Claude Code' ? -1 : b === 'Claude Code' ? 1 : a.localeCompare(b))
}

export function searchRows(rows: Row[], name: string, query: string): Row[] {
  const term = query.trim().toLowerCase()
  return rows.filter(row => {
    if (name && provider(row) !== name) return false
    if (!term) return true
    return [title(row), provider(row), row.repo, row.cwd, row.activity, 'branch' in row && row.branch]
      .some(value => value && value.toLowerCase().includes(term))
  }).sort((a, b) => Number(b.status === 'waiting') - Number(a.status === 'waiting'))
}

type Part = { kind: 'text' | 'bold' | 'code' | 'block'; text: string }

// Keep formatting bounded even for pasted files with thousands of delimiters.
const maxParts = 256
export function messageParts(text: string): Part[] {
  const parts: Part[] = []
  let offset = 0
  for (const match of text.matchAll(/```(?:[\w+-]*\n)?([\s\S]*?)```|`([^`\n]+)`|\*\*([^*\n]+)\*\*/g)) {
    if (parts.length > maxParts - 3) break
    if (match.index > offset) parts.push({ kind: 'text', text: text.slice(offset, match.index) })
    const [, block, code, bold] = match
    if (block !== undefined) parts.push({ kind: 'block', text: block.trimEnd() })
    else if (code !== undefined) parts.push({ kind: 'code', text: code })
    else parts.push({ kind: 'bold', text: bold })
    offset = match.index + match[0].length
  }
  if (offset < text.length) parts.push({ kind: 'text', text: text.slice(offset) })
  return parts
}
