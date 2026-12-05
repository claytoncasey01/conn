import { agentName, dur } from './format.ts'
import { isTeammateAgent } from './team.ts'
import type { Agent, Ask, AskKind, AskOption, SessionDetail } from './types.ts'

export interface AskOwner {
  session: SessionDetail
  viaLead: boolean
  via?: string
}

const mateSession = (lead: SessionDetail, agentId: string, sessions: SessionDetail[]) => sessions.find(s => s.sessionId === agentId && s.team?.leadId === lead.id)

function teammateAbove(session: SessionDetail, agent: Agent): Agent | null {
  const seen = new Set<string>()
  for (let p = agent.parentId; p && !seen.has(p); ) {
    seen.add(p)
    const up = session.agents.find(a => a.id === p)
    if (!up) return null
    if (isTeammateAgent(up)) return up
    p = up.parentId
  }
  return null
}

export function askOwner(session: SessionDetail, agentId: string, sessions: SessionDetail[]): AskOwner | null {
  if (agentId === 'lead') return { session, viaLead: false }
  const agent = session.agents.find(a => a.id === agentId)
  if (!agent) return null
  if (isTeammateAgent(agent)) {
    const own = mateSession(session, agentId, sessions)
    return own ? { session: own, viaLead: false } : null
  }
  if (agent.status === 'done') return null
  const mate = teammateAbove(session, agent)
  const mates = mate ? mateSession(session, mate.id, sessions) : undefined
  if (mate && mates) return mates.status === 'waiting' ? { session: mates, viaLead: true, via: mate.id } : null
  return session.status === 'waiting' ? { session, viaLead: true, via: 'lead' } : null
}

export function waitingAgents(session: SessionDetail, sessions: SessionDetail[]): Set<string> {
  const out = new Set<string>()
  for (const id of ['lead', ...session.agents.map(a => a.id)]) {
    const o = askOwner(session, id, sessions)
    if (o && !o.viaLead && o.session.status === 'waiting') out.add(id)
  }
  return out
}

export const viaName = (session: SessionDetail, via: string): string => {
  const mate = via === 'lead' ? undefined : session.agents.find(a => a.id === via)
  return mate ? `teammate ${agentName(mate)}` : 'the lead'
}

export const waitedFor = (ask: Ask, now: number): string => dur(now - ask.since)

const KEY = /^[1-9]$/
const MAX_PICKS = 7

export type PanelKind = 'none' | 'lead' | 'noterminal' | 'pending' | 'permission' | 'question' | 'unknown' | 'text'

export function panelView(s: Pick<SessionDetail, 'status' | 'canReply' | 'ask'>, viaLead: boolean, ask: Ask | null = s.ask ?? null): { view: PanelKind; allow?: AskOption; deny?: AskOption } {
  if (!ask && s.status !== 'waiting') return { view: 'none' }
  if (viaLead) return { view: 'lead' }
  if (!s.canReply) return { view: 'noterminal' }
  if (!ask) return { view: 'pending' }
  const o = ask.options
  if (!o.every(x => KEY.test(x.key))) return { view: 'unknown' }
  if (ask.kind === 'permission') {
    const allow = o.filter(x => x.role === 'allow')
    const deny = o.filter(x => x.role === 'deny')
    return o.length === 2 && allow.length === 1 && deny.length === 1 ? { view: 'permission', allow: allow[0], deny: deny[0] } : { view: 'unknown' }
  }
  if (ask.kind === 'question') {
    const ok = o.length > 0 && o.length <= MAX_PICKS && o.every(x => x.role === 'pick') && new Set(o.map(x => x.key)).size === o.length
    return { view: ok ? 'question' : 'unknown' }
  }
  return { view: ask.kind === 'text' ? 'text' : 'unknown' }
}

export const answerBody = (askId: string, choice: string) => ({ askId, choice })

const KINDS: AskKind[] = ['question', 'permission', 'text', 'unknown']
const ROLES = ['pick', 'allow', 'deny']

export function askFromJson(v: unknown): Ask | null {
  const a = v as Partial<Ask> | null
  if (!a || typeof a !== 'object' || !KINDS.includes(a.kind as AskKind)) return null
  if (typeof a.id !== 'string' || typeof a.title !== 'string' || typeof a.text !== 'string' || typeof a.since !== 'number' || !Array.isArray(a.options)) return null
  const okOpt = (o: unknown) => !!o && typeof (o as AskOption).key === 'string' && typeof (o as AskOption).label === 'string' && ROLES.includes((o as AskOption).role)
  if (!a.options.every(okOpt)) return null
  return { kind: a.kind as AskKind, id: a.id, title: a.title, text: a.text, options: a.options.map(o => ({ key: o.key, label: o.label, role: o.role })), since: a.since }
}

export type AnswerResult = { ok: true } | { ok: false; conflict: true; ask: Ask | null; error: string } | { ok: false; conflict?: undefined; unsure?: boolean; error: string }

const errorOf = (j: { error?: unknown }, status: number) => (typeof j.error === 'string' && j.error ? j.error : `HTTP ${status}`)
const bodyOf = (body: unknown) => (body && typeof body === 'object' ? body : {}) as { ok?: unknown; error?: unknown; ask?: unknown }

export function parseAnswer(status: number, body: unknown): AnswerResult {
  const j = bodyOf(body)
  if (status >= 200 && status < 300) return j.ok === true ? { ok: true } : { ok: false, unsure: true, error: `HTTP ${status} without a confirmation` }
  if (status === 409) return { ok: false, conflict: true, ask: askFromJson(j.ask), error: errorOf(j, 409) }
  return status >= 500 ? { ok: false, unsure: true, error: errorOf(j, status) } : { ok: false, error: errorOf(j, status) }
}

export function parseOk(status: number, body: unknown): { ok: true } | { ok: false; error: string } {
  const j = bodyOf(body)
  return status >= 200 && status < 300 && j.ok === true ? { ok: true } : { ok: false, error: errorOf(j, status) }
}

const OPENED = 'terminal opened'

// The text may hold a Rex label, which anything running in Rex can set, so it stays plain text.
export function parseOpened(status: number, body: unknown): { ok: true; text: string } | { ok: false; error: string } {
  const r = parseOk(status, body)
  if (!r.ok) return r
  const text = (body as { text?: unknown }).text
  return { ok: true, text: typeof text === 'string' && text ? plainText(text) : OPENED }
}

// Bidi, zero-width and other invisible characters, and control characters but newline and tab.
const HIDDEN = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F\u00AD\u061C\u180E\u200B-\u200F\u2028-\u202E\u2060-\u2064\u2066-\u2069\uFEFF\uFFF9-\uFFFB]|[\u{E0000}-\u{E007F}]/gu

export const plainText = (s: string): string => s.replace(HIDDEN, c => `<U+${c.codePointAt(0)!.toString(16).toUpperCase().padStart(4, '0')}>`)

export const ARM_MS = 700
export const STUCK_MS = 8000
export const CHANGED = 'the prompt changed — check it again'
export const UNSURE = 'the answer may or may not have arrived: look at the terminal'

export interface PanelState {
  liveId: string
  shownId: string
  shownAt: number
  override: Ask | null
  overrideAt: number
  last: Ask | null
  notice: string
  error: string
  opened: string
  sent: { id: string; at: number; sure: boolean } | null
}

export const newPanel = (now: number): PanelState => ({ liveId: '', shownId: '', shownAt: now, override: null, overrideAt: 0, last: null, notice: '', error: '', opened: '', sent: null })

const patch = (s: PanelState, p: Partial<PanelState>): PanelState => ((Object.keys(p) as (keyof PanelState)[]).every(k => s[k] === p[k]) ? s : { ...s, ...p })

export const shownAsk = (st: PanelState, live: Ask | null | undefined, waiting: boolean): Ask | null => (st.override && (waiting || live) ? st.override : (live ?? null))

export function sync(st: PanelState, live: Ask | null | undefined, waiting: boolean, now: number, snapAt: number): PanelState {
  let s = st
  const liveId = live?.id ?? ''
  if (liveId !== s.liveId) {
    const caughtUp = !!s.override && s.override.id === liveId
    s = patch(s, { liveId, override: null, ...(caughtUp ? {} : { notice: '', error: '', opened: '' }) })
  } else if (s.override && snapAt !== s.overrideAt) {
    s = patch(s, { override: null })
  }
  if (live && s.last?.id !== live.id) s = patch(s, { last: live })
  const ask = shownAsk(s, live, waiting)
  if (!ask && !waiting) s = patch(s, { override: null, last: null, notice: '', error: '', opened: '' })
  const id = ask?.id ?? ''
  if (id !== s.shownId) s = patch(s, { shownId: id, shownAt: now })
  if (s.sent && ((id && id !== s.sent.id) || (!ask && !waiting))) s = patch(s, { sent: null })
  return s
}

export const armedId = (st: PanelState, now: number): string => (st.shownId && now - st.shownAt >= ARM_MS ? st.shownId : '')

export const isLocked = (st: PanelState, shownId: string): boolean => !!st.sent && (st.sent.id === shownId || !shownId)
export const isStuck = (st: PanelState, now: number): boolean => !!st.sent && (!st.sent.sure || now - st.sent.at >= STUCK_MS)

export const pressable = (st: PanelState, shown: Ask | null, sending: boolean, now: number): string => {
  const id = armedId(st, now)
  return id && shown?.id === id && !sending && !isLocked(st, id) ? id : ''
}

export function pendingBody(st: PanelState, locked: boolean): 'none' | 'reply' | 'unread' | 'reread' {
  if (locked) return 'none'
  if (st.last?.kind === 'text') return 'reply'
  return st.last ? 'reread' : 'unread'
}

export function statusLine(st: PanelState, sending: boolean, locked: boolean): string {
  if (sending) return 'SENDING…'
  const parts: string[] = []
  if (locked && st.sent) parts.push(st.sent.sure ? 'SENT ✓ · waiting for the screen to move on' : UNSURE)
  if (st.opened) parts.push(st.opened)
  return parts.join(' · ')
}

export const begin = (st: PanelState): PanelState => patch(st, { notice: '', error: '' })

export function onResult(st: PanelState, clicked: string, shown: Ask | null, r: AnswerResult, now: number, snapAt: number): PanelState {
  if (r.ok) return patch(st, { sent: { id: clicked, at: now, sure: true }, notice: '', error: '' })
  if (!r.conflict) return patch(st, { error: r.error, notice: '', ...(r.unsure ? { sent: { id: clicked, at: now, sure: false } } : {}) })
  if (!r.ask || r.ask.id === clicked) return patch(st, { error: r.error, notice: '' })
  return patch(st, { notice: CHANGED, error: '', ...(shown?.id === clicked ? { override: r.ask, overrideAt: snapAt } : {}) })
}

export interface BoxMetrics { scrollTop: number; scrollHeight: number; clientHeight: number; lineHeight: number }

const SLACK_PX = 2

export function linesBelow(m: BoxMetrics): number {
  const px = m.scrollHeight - m.clientHeight - m.scrollTop
  return px <= SLACK_PX ? 0 : Math.ceil(px / Math.max(1, m.lineHeight))
}

export function readGate(readTo: string, id: string, m: BoxMetrics): { more: number; readTo: string } {
  const more = linesBelow(m)
  return { more, readTo: more === 0 ? id : readTo }
}

export const mustScrollFirst = (readTo: string, ask: Pick<Ask, 'id' | 'text'>): boolean => !!ask.text && readTo !== ask.id
