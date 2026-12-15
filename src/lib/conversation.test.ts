import assert from 'node:assert/strict'
import { test } from 'node:test'
import leadGolden from '../../testdata/answers/history/lead.json'
import recorded from '../../testdata/answers/sessions/conversation.json'
import { chatMessages, fetchConversation, lastNumber, merged, readConversation, type ConversationUpdate, type Thread } from './conversation.ts'
import type { AgentDetail, ChatMessage } from './types.ts'

const updates = recorded as Record<keyof typeof recorded, ConversationUpdate>
const said = (text: string): ChatMessage => ({ role: 'user', at: null, text })
const [asked, answered] = updates.everything.messages

test('a first update becomes the thread, numbered from its first message', () => {
  const thread = merged(null, updates.everything)
  assert.deepEqual(thread, { first: 0, messages: [asked, answered], earlier: false })
  assert.equal(lastNumber(thread), 1)
  assert.equal(lastNumber(null), -1)
})

test('a later update appends only the new messages', () => {
  const held: Thread = { first: 0, messages: [asked], earlier: false }
  assert.deepEqual(merged(held, updates.rest).messages, [asked, answered])
})

test('an update with nothing new keeps the same thread', () => {
  const held = merged(null, updates.everything)
  assert.equal(merged(held, updates.nothingNew), held)
})

test('messages the server let go are dropped from the front', () => {
  const held: Thread = { first: 2, messages: [said('a'), said('b'), said('c')], earlier: true }
  assert.deepEqual(merged(held, { from: 5, first: 4, messages: [said('d')], earlier: true }),
    { first: 4, messages: [said('c'), said('d')], earlier: true })
})

test('an update that does not follow on replaces the thread', () => {
  const held: Thread = { first: 0, messages: [said('a')], earlier: false }
  assert.deepEqual(merged(held, { from: 7, first: 7, messages: [said('z')], earlier: true }),
    { first: 7, messages: [said('z')], earlier: true })
})

test('the live read asks only for messages after the last one held', async () => {
  const asks: number[] = []
  const held: Thread = { first: 0, messages: [asked], earlier: false }
  const read = await readConversation(held, async after => { asks.push(after); return updates.rest })
  assert.deepEqual(asks, [0])
  assert.deepEqual(read, { kind: 'thread', thread: { first: 0, messages: [asked, answered], earlier: false }, excerpt: false })
})

test('an ended session reads its archive, and the live conversation while History has none', async () => {
  const live = async () => updates.everything
  const archived = await readConversation(null, live, async () => leadGolden.recorded as unknown as AgentDetail)
  assert.deepEqual(archived, { kind: 'thread', thread: { first: 0, messages: [asked, answered], earlier: false }, excerpt: false })
  const older = await readConversation(null, live, async () => leadGolden.older as unknown as AgentDetail)
  assert.equal(older.kind === 'thread' && older.excerpt, true)
  const fallback = await readConversation(null, live, async () => null)
  assert.deepEqual(fallback, { kind: 'thread', thread: merged(null, updates.everything), excerpt: false })
})

test('a conversation Conn does not have is missing, not a failure worth retrying', async () => {
  assert.deepEqual(await readConversation(null, async () => null), { kind: 'missing' })
  assert.deepEqual(await readConversation(null, async () => { throw new Error('HTTP 500') }), { kind: 'failed' })
})

test('the fetch names the last message held, and a session that is gone is missing', async () => {
  const urls: string[] = []
  const answer = (status: number, body: unknown) => async (url: string) => {
    urls.push(url)
    return new Response(JSON.stringify(body), { status })
  }
  assert.deepEqual(await fetchConversation('42', 3, answer(200, updates.rest)), updates.rest)
  assert.deepEqual(urls, ['/api/sessions/42/conversation?after=3'])
  assert.equal(await fetchConversation('42', -1, answer(404, { error: 'not found' })), null)
  await assert.rejects(fetchConversation('42', -1, answer(500, {})))
})

test('an older archive shows its first prompt and final response, a recorded one its messages', () => {
  assert.deepEqual(chatMessages(leadGolden.older as unknown as AgentDetail), [
    { role: 'user', at: null, text: 'fix the login' },
    { role: 'assistant', at: null, text: 'done' },
  ])
  assert.deepEqual(chatMessages(leadGolden.recorded as unknown as AgentDetail), leadGolden.recorded.conversation.messages)
})
