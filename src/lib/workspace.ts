import type { AgentDetail, ChatMessage, SessionDetail, SessionSummary, ToolSession } from './types.ts'
import { statusDot, statusLabel, toolDot, toolLabel } from './sessionStatus.ts'
import { endedLabel } from './endedRow.ts'

export type Drafts = Record<string, { text: string; sending: boolean; notice: string; error: string }>
export type Row = SessionDetail | ToolSession

export const claudeApp = 'claude-code'
export const providerApp = (row: Row) => 'tool' in row ? row.tool : claudeApp
export const provider = (row: Row) => 'tool' in row ? row.toolName : 'Claude Code'
export const title = (row: Row) => 'tool' in row ? row.project || row.cwd || row.toolName : row.name
const place = (row: SessionSummary | ToolSession) => 'tool' in row ? row.tool + ':' + row.id : 'claude:' + row.id
export const identity = (row: SessionSummary | ToolSession) => 'tool' in row ? place(row) : place(row) + ':' + row.sessionId
export const dot = (row: Row) => 'tool' in row ? toolDot(row) : statusDot(row.status)
export const status = (row: Row) => 'tool' in row ? toolLabel(row)
  : row.hosted && row.exitCode !== undefined ? endedLabel(row.exitCode) : statusLabel(row.status)

const sameProcess = (row: Row, selected: string) => !('tool' in row) && selected.startsWith(place(row) + ':')

export function chosen(rows: Row[], selected: string): Row | undefined {
  return rows.find(row => identity(row) === selected) ?? rows.find(row => sameProcess(row, selected)) ?? rows[0]
}

export function known(all: Row[], selected: string): boolean {
  return selected !== '' && all.some(row => identity(row) === selected || sameProcess(row, selected))
}

export type Provider = { app: string; name: string; count: number }

export function providers(rows: Row[]): Provider[] {
  const found = new Map<string, Provider>()
  for (const row of rows) {
    const app = providerApp(row)
    const seen = found.get(app)
    if (seen) seen.count++
    else found.set(app, { app, name: provider(row), count: 1 })
  }
  return [...found.values()].sort((a, b) =>
    Number(b.app === claudeApp) - Number(a.app === claudeApp) || a.name.localeCompare(b.name))
}

export function searchRows(rows: Row[], app: string, query: string): Row[] {
  const term = query.trim().toLowerCase()
  return rows.filter(row => {
    if (app && providerApp(row) !== app) return false
    if (!term) return true
    return [title(row), provider(row), row.repo, row.cwd, row.activity, 'branch' in row && row.branch]
      .some(value => value && value.toLowerCase().includes(term))
  }).sort((a, b) => Number(b.status === 'waiting') - Number(a.status === 'waiting'))
}

export type PageRead = { kind: 'page'; page: AgentDetail } | { kind: 'missing' } | { kind: 'failed' }

export function readPage(request: Promise<AgentDetail | null>): Promise<PageRead> {
  return request.then(
    (page): PageRead => page ? { kind: 'page', page } : { kind: 'missing' },
    (): PageRead => ({ kind: 'failed' }),
  )
}

export function chatMessages(page: AgentDetail | null): ChatMessage[] {
  if (page?.excerpt) return [
    { role: 'user' as const, at: null, text: page.excerpt.first },
    { role: 'assistant' as const, at: null, text: page.excerpt.final },
  ].filter(message => message.text)
  return page?.conversation?.messages ?? []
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
