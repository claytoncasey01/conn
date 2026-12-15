import { api } from './api.ts'
import type { AgentDetail, ChatMessage } from './types.ts'

type Fetch = (url: string) => Promise<Response>

export interface ConversationUpdate { from: number; first: number; messages: ChatMessage[]; earlier: boolean }
export interface Thread { first: number; messages: ChatMessage[]; earlier: boolean }
export type ConversationRead = { kind: 'thread'; thread: Thread; excerpt: boolean } | { kind: 'missing' } | { kind: 'failed' }

export const lastNumber = (thread: Thread | null) => thread ? thread.first + thread.messages.length - 1 : -1

export function merged(thread: Thread | null, update: ConversationUpdate): Thread {
  if (!thread || update.from !== lastNumber(thread) + 1) {
    return { first: update.from, messages: update.messages, earlier: update.earlier }
  }
  if (!update.messages.length && update.first <= thread.first) return thread
  const kept = thread.messages.slice(Math.max(0, update.first - thread.first))
  return { first: Math.max(thread.first, update.first), messages: [...kept, ...update.messages], earlier: update.earlier }
}

export async function fetchConversation(id: string, after: number, f: Fetch = api): Promise<ConversationUpdate | null> {
  const r = await f(`/api/sessions/${encodeURIComponent(id)}/conversation?after=${after}`)
  if (r.status === 404) return null
  if (!r.ok) throw new Error(`HTTP ${r.status}`)
  return r.json()
}

export function chatMessages(page: AgentDetail): ChatMessage[] {
  if (page.excerpt) return [
    { role: 'user' as const, at: null, text: page.excerpt.first },
    { role: 'assistant' as const, at: null, text: page.excerpt.final },
  ].filter(message => message.text)
  return page.conversation?.messages ?? []
}

export async function readConversation(
  thread: Thread | null,
  live: (after: number) => Promise<ConversationUpdate | null>,
  archived?: () => Promise<AgentDetail | null>,
): Promise<ConversationRead> {
  try {
    const page = archived ? await archived() : null
    if (page) {
      const earlier = Boolean(page.conversation?.earlier)
      return { kind: 'thread', thread: { first: 0, messages: chatMessages(page), earlier }, excerpt: Boolean(page.excerpt) }
    }
    const update = await live(lastNumber(thread))
    return update ? { kind: 'thread', thread: merged(thread, update), excerpt: false } : { kind: 'missing' }
  } catch {
    return { kind: 'failed' }
  }
}
