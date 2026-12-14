import assert from 'node:assert/strict'
import { test } from 'node:test'
import { barGroups, matches } from './filters.ts'
import { sessionGroups } from './sessionGroups.ts'
import type { AgentDetail, SessionDetail, ToolSession } from './types.ts'
import leadGolden from '../../testdata/answers/history/lead.json'
import { chatMessages, chosen, known, identity, messageParts, providers, readPage, searchRows } from './workspace.ts'

const claude = { id: '1', sessionId: 'a', name: 'Restore tabs', pr: null, model: 'sonnet', branch: 'fix/order', repo: 'demo/ui', status: 'idle' } as SessionDetail
const tool = { id: '1', tool: 'opencode', toolName: 'OpenCode', repo: 'demo/api', status: 'waiting', activity: 'Run tests' } as ToolSession
const rows = [claude, tool]

test('provider counts, input priority, and search include Rex terminals', () => {
  assert.deepEqual(providers(rows), [
    { app: 'claude-code', name: 'Claude Code', count: 1 }, { app: 'opencode', name: 'OpenCode', count: 1 },
  ])
  assert.deepEqual(searchRows(rows, '', ''), [tool, claude])
  assert.deepEqual(searchRows(rows, 'claude-code', 'ORDER'), [claude])
  assert.deepEqual(searchRows(rows, 'opencode', 'demo'), [tool])
  assert.deepEqual(searchRows(rows, '', ' run tests '), [tool])
  assert.deepEqual(searchRows(rows, 'claude-code', 'demo/api'), [])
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

test('the selection follows a session through /clear and falls back without forgetting it', () => {
  const other = { ...claude, id: '12', sessionId: 'c', status: 'waiting' } as SessionDetail
  const cleared = { ...claude, sessionId: 'b' }
  assert.equal(chosen([other, cleared], identity(claude)), cleared)
  assert.equal(chosen([other, tool], identity(claude)), other)
  assert.equal(chosen([other, tool], identity(tool)), tool)
  assert.equal(chosen([], identity(claude)), undefined)
})

test('a selection is kept while its session runs, even when a search hides it', () => {
  const other = { ...claude, id: '12', sessionId: 'c' } as SessionDetail
  assert.equal(known([other, claude], identity(claude)), true)
  assert.equal(known([other, { ...claude, sessionId: 'b' }], identity(claude)), true)
  assert.equal(known([other], identity(claude)), false)
  assert.equal(known([other, claude], ''), false)
})

test('message formatting preserves literal HTML and code and bounds the number of parts', () => {
  assert.deepEqual(messageParts('**Read** `file`\n```html\n<b>raw</b>\n```'), [
    { kind: 'bold', text: 'Read' }, { kind: 'text', text: ' ' }, { kind: 'code', text: 'file' },
    { kind: 'text', text: '\n' }, { kind: 'block', text: '<b>raw</b>' },
  ])
  assert.ok(messageParts('`a` '.repeat(800)).length <= 256)
})

test('a conversation Conn does not have is missing, not a failure worth retrying', async () => {
  const page = { conversation: { messages: [], earlier: false } } as unknown as AgentDetail
  assert.deepEqual(await readPage(Promise.resolve(page)), { kind: 'page', page })
  assert.deepEqual(await readPage(Promise.resolve(null)), { kind: 'missing' })
  assert.deepEqual(await readPage(Promise.reject(new Error('HTTP 500'))), { kind: 'failed' })
})

test('an older archive shows its first prompt and final response, a recorded one its messages', () => {
  assert.deepEqual(chatMessages(leadGolden.older as unknown as AgentDetail), [
    { role: 'user', at: null, text: 'fix the login' },
    { role: 'assistant', at: null, text: 'done' },
  ])
  assert.deepEqual(chatMessages(leadGolden.recorded as unknown as AgentDetail), leadGolden.recorded.conversation.messages)
  assert.deepEqual(chatMessages(null), [])
})
