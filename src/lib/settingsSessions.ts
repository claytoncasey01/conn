// The "Where sessions open" card's pure parts. The server is the judge of the section (settings.json's `sessions`); the page reads
// what it sends, keeps a draft, and sends the whole section on save. No setting names a program: "My terminal" is cmux or Rex. No
// browser globals.

import { advisorLabel, advisorOf, type AdvisorChoice } from './advisor.ts'

export type Where = 'inside' | 'terminal' | 'command'

export type TerminalApp = 'cmux' | 'rex'

export type RexPlacement = 'conn' | 'session'

/** The `sessions` section as `settings.json` holds it. `advisor` is the one a session conn starts runs when its start picks none. */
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
  { value: 'terminal', label: 'My terminal', help: 'Each session opens in your terminal app, chosen below: cmux or Rex.' },
  { value: 'command', label: 'Show me the command', help: 'Nothing starts by itself: conn shows the command to paste into sh, bash, zsh or fish (not csh or tcsh).' },
]

const TERMINAL_HELP: Readonly<Record<TerminalApp, string>> = {
  cmux: 'Each session opens in a new cmux workspace. Rex is the other terminal app, chosen below.',
  rex: 'Each session opens in a new Rex window, in the Rex session chosen below. cmux is the other terminal app.',
}

export const whereHelp = (where: Where, app: TerminalApp): string =>
  where === 'terminal' ? TERMINAL_HELP[app] : (WHERE_CHOICES.find((c) => c.value === where)?.help ?? '')

export const APP_CHOICES: readonly { value: TerminalApp; label: string }[] = [
  { value: 'cmux', label: 'cmux' },
  { value: 'rex', label: 'Rex' },
]

const WHERES: readonly unknown[] = WHERE_CHOICES.map((c) => c.value)
const APPS: readonly unknown[] = APP_CHOICES.map((c) => c.value)
const PLACEMENTS: readonly unknown[] = ['conn', 'session']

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
    rexPlacement: placed === 'session' && rexSession === '' ? 'conn' : placed,
    rexSession,
  }
}

/** The body a save sends: the whole section. The server refuses a Rex session placement with none picked, so that goes as conn. */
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

export const rexUnpicked = (s: SessionsSettings): boolean => s.rexPlacement === 'session' && s.rexSession === ''

export const sessionsDiffer = (draft: SessionsSettings, saved: SessionsSettings): boolean => !sameSessions(sessionsSection(draft), saved)

export const sessionsUntouched = (draft: SessionsSettings, base: SessionsSettings): boolean => sameSessions(draft, base)

/** The line a save leaves: where sessions now open, whether they resume, and their advisor. */
export function wroteSessions(sent: SessionsSettings, unpicked = false): string {
  return `${wroteWhere(sent, unpicked)}. Advisor: ${advisorLabel(sent.advisor)}`
}

function wroteWhere(s: SessionsSettings, unpicked: boolean): string {
  if (s.where === 'inside') return `Saved: sessions open inside Conn, and ${s.resumeOnLaunch ? 'resume' : 'do not resume'} when conn starts`
  const opened = s.where === 'command' ? 'conn shows the command to paste' : `sessions open in ${appLabel(s.terminalApp)}${whereInRex(s, unpicked)}`
  // Sessions that ran inside Conn are kept, not resumed, while new ones open elsewhere (the server's resumeKept).
  const kept = s.resumeOnLaunch ? 'those that ran inside Conn resume once sessions open inside Conn again' : 'those that ran inside Conn do not resume'
  return `Saved: ${opened}, and ${kept}`
}

const appLabel = (app: TerminalApp): string => APP_CHOICES.find((c) => c.value === app)?.label ?? app

function whereInRex(s: SessionsSettings, unpicked: boolean): string {
  if (s.terminalApp !== 'rex') return ''
  if (s.rexPlacement === 'session') return ', in the Rex session you picked'
  return unpicked ? ', in the Rex session conn, since no Rex session of your own is picked' : ', in the Rex session conn'
}

export interface RexSession {
  id: string
  label: string
}

export interface RexSessionChoice extends RexSession {
  gone: boolean
}

const CONN_LABEL = 'conn'

const GONE_LABEL = 'a session that no longer exists'

const ID_PREFIX = 'session:'
const SHORT_ID_DIGITS = 8

export function rexSessionChoices(list: readonly RexSession[], saved: string): RexSessionChoice[] {
  const offered = list.filter((s) => s.label !== CONN_LABEL || s.id === saved)
  const choices = offered.map((s) => ({ id: s.id, label: shownLabel(s, offered), gone: false }))
  if (saved === '' || list.some((s) => s.id === saved)) return choices
  return [...choices, { id: saved, label: GONE_LABEL, gone: true }]
}

function shownLabel(s: RexSession, offered: readonly RexSession[]): string {
  if (s.label === '') return s.id
  const shared = offered.filter((o) => o.label === s.label).length > 1
  return shared ? `${s.label} (${s.id.slice(ID_PREFIX.length, ID_PREFIX.length + SHORT_ID_DIGITS)})` : s.label
}
