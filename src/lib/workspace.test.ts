import assert from 'node:assert/strict'
import { test } from 'node:test'
import { barGroups, matches } from './filters.ts'
import { sessionGroups } from './sessionGroups.ts'
import type { SessionDetail, ToolSession } from './types.ts'
import { identity, messageParts, providers, searchRows } from './workspace.ts'

const claude = { id: '1', sessionId: 'a', name: 'Restore tabs', pr: null, model: 'sonnet', branch: 'fix/order', repo: 'demo/ui', status: 'idle' } as SessionDetail
const tool = { id: '1', tool: 'opencode', toolName: 'OpenCode', repo: 'demo/api', status: 'waiting', activity: 'Run tests' } as ToolSession
const rows = [claude, tool]

test('provider counts, input priority, and search include Rex terminals', () => {
  assert.deepEqual(providers(rows), [['Claude Code', 1], ['OpenCode', 1]])
  assert.deepEqual(searchRows(rows, '', ''), [tool, claude])
  assert.deepEqual(searchRows(rows, 'Claude Code', 'ORDER'), [claude])
  assert.deepEqual(searchRows(rows, 'OpenCode', 'demo'), [tool])
  assert.deepEqual(searchRows(rows, '', ' run tests '), [tool])
  assert.deepEqual(searchRows(rows, 'Claude Code', 'demo/api'), [])
})

test('status and repo counts include all providers while Claude-only filters exclude Rex', () => {
  const groups = sessionGroups(rows, {})
  const bar = barGroups(rows, groups, {})
  const count = (id: string) => bar.flatMap(group => group.chips).find(chip => chip.id === id)?.count
  assert.equal(count('needs'), 1)
  assert.equal(count('demo/api'), 1)
  assert.equal(count('none'), 1)
  assert.equal(matches(tool, groups, { pr: ['none'] }), false)
})

test('draft identity separates providers and reused process ids', () => {
  assert.notEqual(identity(tool), identity(claude))
  assert.notEqual(identity(claude), identity({ ...claude, sessionId: 'b' }))
})

test('message formatting preserves literal HTML and code and bounds the number of parts', () => {
  assert.deepEqual(messageParts('**Read** `file`\n```html\n<b>raw</b>\n```'), [
    { kind: 'bold', text: 'Read' }, { kind: 'text', text: ' ' }, { kind: 'code', text: 'file' },
    { kind: 'text', text: '\n' }, { kind: 'block', text: '<b>raw</b>' },
  ])
  assert.ok(messageParts('`a` '.repeat(800)).length <= 256)
})
