import { plainText } from './ask.ts'
import { agentName } from './format.ts'
import { needsMe, readyCount } from './myPrsBadge.ts'
import { isBlocker } from './reviewDraft.ts'
import { href } from './routes.ts'
import type { Ask, MyPrsView, ReviewRow, ReviewsView, SessionDetail, Snapshot } from './types.ts'

export interface Alert {
  tag: string
  title: string
  body: string
  href: string
}

export interface Spell {
  id: string
  said: string
  quiet: boolean
}

export interface Seen {
  seeded: boolean
  sessions: Map<string, string>
  asks: Map<string, Spell>
  runs: Map<string, string>
  checks: Map<string, string>
  myprsSeeded: boolean
  myprs: Set<string>
  reviewsSeeded: boolean
  ready: Set<string>
  rounds: Set<string>
}

export const newSeen = (): Seen => ({ seeded: false, sessions: new Map(), asks: new Map(), runs: new Map(), checks: new Map(), myprsSeeded: false, myprs: new Set(), reviewsSeeded: false, ready: new Set(), rounds: new Set() })

// Invisible and bidi characters are escaped so a prompt cannot spoof what an alert says.
export function oneLine(s: string, max: number): string {
  const t = plainText(s.replace(/[\u0000-\u001F\u007F-\u009F]+/g, ' ')).replace(/\s+/g, ' ').trim()
  if (t.length <= max) return t
  const cut = t.slice(0, max).replace(/[\uD800-\uDBFF]$/, '').replace(/<(U(\+[0-9A-F]{0,6})?)?$/, '')
  return cut.trimEnd() + '…'
}

const TITLE_MAX = 80
const BODY_MAX = 120
const FAILED_TITLE_MAX = 50
export const MAX_SEEN_READY = 500
export const MAX_SEEN_ROUNDS = 500
const NO_SUMMARY_LINE = 'summary written'
const PREFIX: Record<Ask['kind'], string> = { permission: 'Permission needed: ', question: 'Question: ', text: 'Waiting for your message: ', unknown: 'Needs input: ' }

const words = (a: Ask): string => `${a.title}\n${a.text}`
const untitled = (a: Ask): boolean => a.kind === 'unknown' && !a.title

const askBody = (a: Ask): string => {
  const said = a.kind === 'question' ? a.title || a.text : a.kind === 'unknown' ? [a.title, a.text].filter(Boolean).join(': ') : a.text
  if (!oneLine(said, BODY_MAX)) return a.kind === 'text' ? 'Waiting for your message' : 'Needs input'
  return PREFIX[a.kind] + oneLine(said, BODY_MAX)
}

function target(s: SessionDetail, sessions: SessionDetail[]): { title: string; href: string } {
  const own = { title: oneLine(s.name, TITLE_MAX), href: href.agent(s.id, 'lead') }
  if (!s.team?.leadId) return own
  const lead = sessions.find(l => l.id === s.team!.leadId)
  const agent = lead?.agents.find(a => a.id === s.sessionId)
  return lead && agent ? { title: `${own.title} · ${oneLine(agentName(agent), TITLE_MAX)}`, href: href.agent(lead.id, agent.id) } : own
}

function myPrsAlerts(seen: Seen, view: MyPrsView | undefined): Alert[] {
  if (!view?.loaded) return []
  const first = !seen.myprsSeeded
  const out: Alert[] = []
  for (const r of view.rows) {
    const d = r.slackDraft
    if (!d) continue
    const tag = `myprs:${r.repo}#${r.number}@${d.sha}:${d.state}`
    if (first && (d.state === 'saved' || (d.state === 'failed' && d.tries >= view.draftMaxTries))) {
      seen.myprs.add(tag)
      continue
    }
    if (!needsMe(r, view.draftMaxTries)) continue
    if (seen.myprs.has(tag)) continue
    seen.myprs.add(tag)
    if (first) continue
    if (d.state === 'failed') {
      const title = oneLine(r.title, FAILED_TITLE_MAX)
      const why = oneLine(d.error ?? '', BODY_MAX - title.length - 2) || 'the draft failed'
      out.push({ tag, title: 'Draft needs you', body: title ? `${title}: ${why}` : why, href: href.myprs() })
    } else out.push({ tag, title: 'Ready to post', body: oneLine(r.title, BODY_MAX), href: href.myprs() })
  }
  seen.myprsSeeded = true
  return out
}

const countOf = (n: number, noun: string): string => (n === 0 ? `no ${noun}s` : `${n} ${noun}${n === 1 ? '' : 's'}`)

function readyBody(row: ReviewRow): string {
  const draft = row.draft!
  const blockers = draft.findings.filter(isBlocker).length
  const parts = [draft.verdict, blockers > 0 ? countOf(blockers, 'blocker') : '', countOf(draft.findings.length, 'comment')]
  return parts.filter(Boolean).join(', ')
}

function remember(set: Set<string>, tag: string, max: number): boolean {
  if (set.has(tag)) return false
  set.add(tag)
  for (const oldest of set) {
    if (set.size <= max) break
    set.delete(oldest)
  }
  return true
}

function reviewReadyAlerts(seen: Seen, view: ReviewsView | undefined): Alert[] {
  if (!view || view.lastPollAt === null) return []
  const first = !seen.reviewsSeeded
  const out: Alert[] = []
  for (const r of view.rows) {
    if (!r.draft || r.state !== 'ready') continue
    const tag = `v${r.key}:${r.draft.launchAt}`
    const isNew = remember(seen.ready, tag, MAX_SEEN_READY)
    if (!isNew || first) continue
    out.push({ tag, title: oneLine(`${r.repo}#${r.number} review ready`, TITLE_MAX), body: readyBody(r), href: href.reviews(r.key) })
  }
  seen.reviewsSeeded = true
  return out
}

function summaryLine(text: string): string {
  const line = text.split('\n').find(l => oneLine(l, BODY_MAX) !== '') ?? ''
  return oneLine(line, BODY_MAX) || NO_SUMMARY_LINE
}

function roundAlerts(seen: Seen, view: MyPrsView | undefined): Alert[] {
  if (!view?.loaded) return []
  const first = !seen.myprsSeeded
  const out: Alert[] = []
  for (const r of view.rows) {
    if (!r.roundSummary) continue
    const tag = `m${r.repo}#${r.number}:${r.roundSummary.launchAt}`
    const isNew = remember(seen.rounds, tag, MAX_SEEN_ROUNDS)
    if (!isNew || first) continue
    const title = oneLine(`${r.repo}#${r.number} self-review round ${r.roundSummary.round} done`, TITLE_MAX)
    out.push({ tag, title, body: summaryLine(r.roundSummary.text), href: href.myprs(`${r.repo}#${r.number}`) })
  }
  return out
}

export function diffAlerts(seen: Seen, snap: Snapshot): Alert[] {
  const out: Alert[] = []
  const first = !seen.seeded
  const nextSessions = new Map<string, string>()
  const nextAsks = new Map<string, Spell>()
  for (const s of snap.sessions) {
    nextSessions.set(s.id, s.status)
    const ask = s.ask ?? null
    const was = seen.sessions.get(s.id)
    if (s.status === 'waiting') {
      const prev = was === 'waiting' ? seen.asks.get(s.id) : undefined
      const alert = (body: string) => {
        const { title, href: to } = target(s, snap.sessions)
        out.push({ tag: `s${s.id}`, title: `${title} needs input`, body, href: to })
      }
      if (first || !prev) {
        if (!first) alert(ask ? askBody(ask) : oneLine(s.waitingFor ?? 'waiting on you', BODY_MAX))
        const prompt = !!ask && !untitled(ask)
        nextAsks.set(s.id, { id: ask?.id ?? '', said: prompt ? words(ask) : '', quiet: first && !prompt })
        continue
      }
      const spell = { ...prev }
      if (ask && ask.id !== spell.id) {
        const noise = ask.kind === 'unknown' && !ask.title
        if (!noise) {
          if (!spell.quiet && words(ask) !== spell.said) alert(askBody(ask))
          spell.said = words(ask)
          spell.quiet = false
        }
        spell.id = ask.id
      }
      nextAsks.set(s.id, spell)
      continue
    }
    if (first) continue
    if (s.status === 'idle' && (was === 'busy' || was === 'waiting'))
      out.push({ tag: `s${s.id}`, title: `${oneLine(s.name, TITLE_MAX)} finished`, body: s.activity || 'idle', href: `#/s/${s.id}` })
  }
  const nextRuns = new Map<string, string>()
  const nextChecks = new Map<string, string>()
  for (const r of snap.runs) {
    nextRuns.set(r.key, r.state)
    const was = seen.runs.get(r.key)
    if (!first && was !== r.state) {
      if (r.state === 'asking') out.push({ tag: `r${r.key}`, title: `${r.key} has questions`, body: `${r.questions.filter(q => q.answer === null).length} for you before the build starts`, href: `#/work/${r.key}` })
      else if (r.state === 'failed') out.push({ tag: `r${r.key}`, title: `${r.key} failed`, body: r.error ?? 'the run stopped', href: `#/work/${r.key}` })
    }
    for (const leg of r.repos) {
      const pr = leg.pr?.status
      if (!pr) continue
      const id = r.repos.length > 1 ? `${r.key} ${leg.repo.toLowerCase()}` : r.key
      const outcome = pr.state === 'merged' || pr.state === 'closed' ? pr.state : pr.checks.state === 'failing' || pr.checks.state === 'passing' ? pr.checks.state : ''
      nextChecks.set(id, outcome)
      if (!first && outcome && seen.checks.get(id) !== outcome) {
        const title = { merged: `${id} PR merged`, closed: `${id} PR closed`, failing: `${id} checks failed`, passing: `${id} checks passed` }[outcome]!
        out.push({ tag: `p${id}`, title, body: outcome === 'failing' ? pr.checks.failed.join(', ') || `PR #${leg.pr!.number}` : `PR #${leg.pr!.number}`, href: `#/work/${r.key}` })
      }
    }
  }
  seen.seeded = true
  seen.sessions = nextSessions
  seen.asks = nextAsks
  seen.runs = nextRuns
  seen.checks = nextChecks
  out.push(...reviewReadyAlerts(seen, snap.reviews))
  out.push(...roundAlerts(seen, snap.myPrs))
  out.push(...myPrsAlerts(seen, snap.myPrs))
  return out
}

export const attention = (snap: Snapshot): number =>
  snap.sessions.filter(s => s.status === 'waiting').length + snap.runs.filter(r => r.state === 'asking').length + readyCount(snap.myPrs)
