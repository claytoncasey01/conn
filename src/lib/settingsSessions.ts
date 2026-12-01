// The "Where sessions open" card's pure parts. The server is the judge of the section (settings.json's `sessions`); the page reads
// what it sends, keeps a draft, and sends the whole section on save. No setting names a program: "My terminal" is cmux or Rex. No
// browser globals.

import { advisorLabel, advisorOf, type AdvisorChoice } from './advisor.ts'

export type Where = 'inside' | 'terminal' | 'command'

/** The terminal app a session set to open in "My terminal" opens in. */
export type TerminalApp = 'cmux' | 'rex'

/** Where a session opens in Rex: the Rex session conn made, or the one `rexSession` names. */
export type RexPlacement = 'conn' | 'session'

/**
 * The `sessions` section as `settings.json` holds it. `advisor` is the one a session conn starts runs when its start picks none.
 * `rexSession` is a Rex session id, empty when none is picked (and then `rexPlacement` is `conn`).
 */
export interface SessionsSettings {
  where: Where
  resumeOnLaunch: boolean
  advisor: AdvisorChoice
  terminalApp: TerminalApp
  rexPlacement: RexPlacement
  rexSession: string
}

/** The three choices, each with the one line of help the card shows under it. */
export const WHERE_CHOICES: readonly { value: Where; label: string; help: string }[] = [
  { value: 'inside', label: 'Inside Conn', help: 'Each session runs in a terminal inside Conn, on the Sessions and Open work pages. No terminal app is needed.' },
  { value: 'terminal', label: 'My terminal', help: 'Each session opens in your terminal app: a new cmux workspace, or a Rex window.' },
  { value: 'command', label: 'Show me the command', help: 'Nothing starts by itself: conn shows the command to paste into sh, bash, zsh or fish (not csh or tcsh).' },
]

/** The terminal apps, each with the name the page says it by. */
export const APP_CHOICES: readonly { value: TerminalApp; label: string }[] = [
  { value: 'cmux', label: 'cmux' },
  { value: 'rex', label: 'Rex' },
]

const WHERES: readonly unknown[] = WHERE_CHOICES.map((c) => c.value)
const APPS: readonly unknown[] = APP_CHOICES.map((c) => c.value)
const PLACEMENTS: readonly unknown[] = ['conn', 'session']

// A Rex session id as rex prints it: session: and a lowercase UUID (the server's own rule).
const REX_SESSION = /^session:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/

const isObj = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

/** The section as the server sent it, each field of the right type or its default; any other key is not read. */
export function readSessions(v: unknown): SessionsSettings {
  const o = isObj(v) ? v : {}
  const rexSession = typeof o.rexSession === 'string' && REX_SESSION.test(o.rexSession) ? o.rexSession : ''
  const placed = PLACEMENTS.includes(o.rexPlacement) ? (o.rexPlacement as RexPlacement) : 'conn'
  return {
    where: WHERES.includes(o.where) ? (o.where as Where) : 'inside',
    resumeOnLaunch: typeof o.resumeOnLaunch === 'boolean' ? o.resumeOnLaunch : true,
    advisor: advisorOf(o.advisor),
    terminalApp: APPS.includes(o.terminalApp) ? (o.terminalApp as TerminalApp) : 'cmux',
    // A placement in a Rex session with none picked is the conn session, as the server reads it.
    rexPlacement: placed === 'session' && rexSession === '' ? 'conn' : placed,
    rexSession,
  }
}

/**
 * The body a save sends: the whole section. A placement in a Rex session with none picked is sent as conn, as `readSessions` reads it: the
 * placement is hidden once another app or place is chosen, and the server refuses a session placement with none picked.
 */
export const sessionsSection = (s: SessionsSettings): SessionsSettings => ({
  where: s.where,
  resumeOnLaunch: s.resumeOnLaunch,
  advisor: s.advisor,
  terminalApp: s.terminalApp,
  rexPlacement: s.rexSession === '' ? 'conn' : s.rexPlacement,
  rexSession: s.rexSession,
})

export const sameSessions = (a: SessionsSettings, b: SessionsSettings): boolean =>
  a.where === b.where &&
  a.resumeOnLaunch === b.resumeOnLaunch &&
  a.advisor === b.advisor &&
  a.terminalApp === b.terminalApp &&
  a.rexPlacement === b.rexPlacement &&
  a.rexSession === b.rexSession

/** The line a save leaves: where sessions now open (in which terminal app), whether they resume, and their advisor. */
export function wroteSessions(s: SessionsSettings): string {
  return `${wroteWhere(s)}. Advisor: ${advisorLabel(s.advisor)}`
}

function wroteWhere(s: SessionsSettings): string {
  if (s.where === 'inside') return `Saved: sessions open inside Conn, and ${s.resumeOnLaunch ? 'resume' : 'do not resume'} when conn starts`
  const app = s.terminalApp === 'rex' ? 'Rex' : 'cmux'
  const opened = s.where === 'command' ? 'conn shows the command to paste' : `sessions open in ${app}`
  // Sessions that ran inside Conn are kept, not resumed, while new ones open elsewhere (the server's resumeKept).
  const kept = s.resumeOnLaunch ? 'those that ran inside Conn resume once sessions open inside Conn again' : 'those that ran inside Conn do not resume'
  return `Saved: ${opened}, and ${kept}`
}

/** A Rex session as the server lists it: its id, and the label the page says it by. */
export interface RexSession {
  id: string
  label: string
}

/** One line of the "A session of my own" list: `label` is what the line shows, and `gone` marks the saved id that Rex no longer lists. */
export interface RexSessionChoice extends RexSession {
  gone: boolean
}

/** The label of the Rex session conn makes (rex.ConnLabel): "Rex session: conn" is that one, so it is not offered as another. */
const CONN_LABEL = 'conn'

const GONE_LABEL = 'a session that no longer exists'

// A Rex session id's prefix, and how many hex digits of the UUID after it tell two sessions with one label apart.
const ID_PREFIX = 'session:'
const SHORT_ID_DIGITS = 8

/**
 * The Rex sessions offered as "A session of my own", by label, in the order Rex listed them. The session labelled conn is left out (choosing conn
 * is the other placement), unless it is the saved one. A saved id Rex does not list is kept, last, so the draft never drops it.
 */
export function rexSessionChoices(list: readonly RexSession[], saved: string): RexSessionChoice[] {
  const offered = list.filter((s) => s.label !== CONN_LABEL || s.id === saved)
  const choices = offered.map((s) => ({ id: s.id, label: shownLabel(s, offered), gone: false }))
  if (saved === '' || list.some((s) => s.id === saved)) return choices
  return [...choices, { id: saved, label: GONE_LABEL, gone: true }]
}

/** What a Rex session's line shows: its label; its id when it has none; and its label with the start of its id when another offered shares it. */
function shownLabel(s: RexSession, offered: readonly RexSession[]): string {
  if (s.label === '') return s.id
  const shared = offered.filter((o) => o.label === s.label).length > 1
  return shared ? `${s.label} (${s.id.slice(ID_PREFIX.length, ID_PREFIX.length + SHORT_ID_DIGITS)})` : s.label
}
