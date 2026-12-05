export const MAX_PATTERNS = 25
const MAX_FOLDER = 1024

export interface ReposSettings {
  allow: string[] | null
  clones: Record<string, string>
  cloneRoot: string | null
}

// Checked as typed, before lowercasing: a lookalike such as the Kelvin sign must not become a name.
const OWNER = /^[A-Za-z0-9][A-Za-z0-9_.-]*$/
const REPO_PART = /^[A-Za-z0-9_.][A-Za-z0-9_.-]*$/
const dots = (s: string) => /^\.+$/.test(s)
const REPO = /^(?!\.+\/)(?!.*\/\.+$)[A-Za-z0-9][A-Za-z0-9_.-]*\/[A-Za-z0-9_.][A-Za-z0-9_.-]*$/

export type PatternResult = { ok: true; pattern: string } | { ok: false; reason: string }

export function parsePattern(raw: string): PatternResult {
  const s = raw.trim()
  if (!s) return { ok: false, reason: 'Type owner/repo or owner/*' }
  if (/\s/.test(s)) return { ok: false, reason: 'A name has no spaces' }
  const parts = s.split('/')
  if (parts.length !== 2 || !parts[0] || !parts[1]) return { ok: false, reason: 'Use owner/repo or owner/*' }
  const [owner, repo] = parts
  if (owner === '*') return { ok: false, reason: 'A star stands for a whole repo name after an owner: owner/*' }
  if (owner.includes('*') || (repo !== '*' && repo.includes('*'))) return { ok: false, reason: 'A star can only be a whole repo name: owner/*' }
  if (!OWNER.test(owner)) return { ok: false, reason: 'The owner starts with a letter or digit and has letters, digits, dots, dashes and underscores only' }
  if (repo !== '*' && (!REPO_PART.test(repo) || dots(repo))) return { ok: false, reason: 'The repo name has letters, digits, dots, dashes and underscores only, and does not start with a dash' }
  return { ok: true, pattern: s.toLowerCase() }
}

export const repoName = (s: string): boolean => REPO.test(s)

export function covered(repo: string, allow: readonly string[] | null): boolean {
  if (!allow || !repoName(repo)) return false
  const r = repo.toLowerCase()
  const owner = r.slice(0, r.indexOf('/'))
  return allow.some((p) => {
    const q = p.toLowerCase()
    return q === r || q === `${owner}/*`
  })
}

export type AddResult = { ok: true; list: string[]; pattern: string } | { ok: false; reason: string }

export function addPattern(list: readonly string[], raw: string): AddResult {
  const p = parsePattern(raw)
  if (!p.ok) return p
  if (list.includes(p.pattern)) return { ok: false, reason: `${p.pattern} is already in the list` }
  if (list.length >= MAX_PATTERNS) return { ok: false, reason: `At most ${MAX_PATTERNS} patterns: remove one first` }
  return { ok: true, list: [...list, p.pattern], pattern: p.pattern }
}

export const removePattern = (list: readonly string[], p: string): string[] => list.filter((x) => x !== p)

export function saveProblem(list: readonly string[]): string | null {
  if (list.length === 0) return 'Add at least one repository'
  if (list.length > MAX_PATTERNS) return `At most ${MAX_PATTERNS} patterns`
  return null
}

export type AddCheck = { state: 'empty' } | { state: 'ok'; pattern: string } | { state: 'error'; reason: string }

export function addCheck(raw: string, list: readonly string[]): AddCheck {
  if (!raw.trim()) return { state: 'empty' }
  const r = addPattern(list, raw)
  return r.ok ? { state: 'ok', pattern: r.pattern } : { state: 'error', reason: r.reason }
}

export const matchedText = (n: number): string => `${n} ${n === 1 ? 'repo' : 'repos'} matched`

export function matchedCount(pattern: string, repos: readonly string[]): number {
  return new Set(repos.filter((r) => covered(r, [pattern])).map((r) => r.toLowerCase())).size
}

export function suggestions(seen: readonly { repo: string }[], list: readonly string[]): string[] {
  const out = new Map<string, string>()
  for (const { repo } of seen) {
    if (!repoName(repo) || covered(repo, list)) continue
    if (!out.has(repo.toLowerCase())) out.set(repo.toLowerCase(), repo)
  }
  return [...out.entries()].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)).map(([, v]) => v)
}

export const sameList = (a: readonly string[], b: readonly string[]): boolean => a.length === b.length && a.every((x, i) => x === b[i])

export function folderProblem(raw: string): string | null {
  const s = raw.trim()
  if (!s) return null
  if (/[\r\n\0]/.test(s)) return 'A folder is one line'
  if (s.length > MAX_FOLDER) return 'That path is too long'
  if (!s.startsWith('/')) return 'Use an absolute path, one that starts with /'
  return null
}

export function clonesFrom(saved: Record<string, string>, rows: readonly string[], drafts: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  const shown = new Set(rows.map((r) => r.toLowerCase()))
  for (const [k, v] of Object.entries(saved)) if (!shown.has(k)) out[k] = v
  for (const r of rows) {
    const v = (drafts[r] ?? '').trim()
    if (v) out[r.toLowerCase()] = v
  }
  return out
}

export const savePatterns = (saved: ReposSettings, list: readonly string[]): ReposSettings => ({ allow: [...list], clones: saved.clones, cloneRoot: saved.cloneRoot })

export const saveClones = (saved: ReposSettings, rows: readonly string[], drafts: Record<string, string>, root: string): ReposSettings => ({
  allow: saved.allow,
  clones: clonesFrom(saved.clones, rows, drafts),
  cloneRoot: root.trim() || null,
})

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

export const wrotePatterns = (allow: readonly string[]): string => `Saved ${plural(allow.length, 'repository pattern', 'repository patterns')}: ${allow.join(', ')}`

export function wroteClones(clones: Record<string, string>, root: string | null): string {
  const keys = Object.keys(clones)
  const folders = keys.length ? `Saved ${plural(keys.length, 'clone folder', 'clone folders')} (${keys.join(', ')})` : 'Saved: no clone folders set'
  return root ? `${folders} and the clones folder ${root}` : `${folders}, no clones folder`
}

export const howText = (how: string | null): string => (how === 'settings' ? 'set in Settings' : how === 'root' ? 'in the clones folder' : how === 'projects' ? 'in ~/projects' : '')

export const nextFocusIndex = (left: number, at: number): number => (left <= 0 ? -1 : Math.min(at, left - 1))

export const BROWSE_REPOS_MAX = 100

export const ownerCountText = (n: number): string => (n >= BROWSE_REPOS_MAX ? `first ${BROWSE_REPOS_MAX} repos` : `${n} ${n === 1 ? 'repo' : 'repos'}`)

export const MAX_LISTED = 20

const CHANNEL_TYPED = /^#?[A-Za-z0-9._-]{1,80}$/
const KEY_TYPED = /^[A-Za-z][A-Za-z0-9]{1,9}$/

export type NameResult = { ok: true; name: string } | { ok: false; reason: string }

export function parseChannel(raw: string): NameResult {
  const s = raw.trim()
  if (!s) return { ok: false, reason: 'Type a channel name, like #code-review' }
  if (/\s/.test(s)) return { ok: false, reason: 'A channel name has no spaces' }
  if (!CHANNEL_TYPED.test(s)) return { ok: false, reason: 'A channel name is # then letters, digits, dots, dashes or underscores' }
  return { ok: true, name: `#${s.replace(/^#/, '').toLowerCase()}` }
}

export function parseJiraKey(raw: string): NameResult {
  const s = raw.trim()
  if (!s) return { ok: false, reason: 'Type a Jira project key, like PROJ' }
  if (/\s/.test(s)) return { ok: false, reason: 'A project key has no spaces' }
  if (!KEY_TYPED.test(s)) return { ok: false, reason: 'A project key is a letter then 1 to 9 letters or digits, like PROJ' }
  return { ok: true, name: s.toUpperCase() }
}

const BRANCH = /^[A-Za-z0-9][A-Za-z0-9._/-]*$/

export type BranchResult = { ok: true; branch: string | null } | { ok: false; reason: string }

export function parseBaseBranch(raw: string): BranchResult {
  const s = raw.trim()
  if (!s) return { ok: true, branch: null }
  if (/\s/.test(s)) return { ok: false, reason: 'A branch name has no spaces' }
  if (s.length > 100) return { ok: false, reason: 'A branch name is at most 100 characters' }
  if (!BRANCH.test(s)) return { ok: false, reason: 'A branch name is letters, digits and . _ - /, starting with a letter or digit, like main' }
  if (s.includes('..') || s.includes('//') || s.includes('/.') || s.includes('@{') || s.endsWith('/') || s.endsWith('.') || s.endsWith('.lock')) {
    return { ok: false, reason: 'Not a branch name git takes: no .., //, /., @{, and no / or . or .lock at the end' }
  }
  return { ok: true, branch: s }
}

export type AddNameResult = { ok: true; list: string[]; name: string } | { ok: false; reason: string }

export function addName(list: readonly string[], raw: string, parse: (raw: string) => NameResult): AddNameResult {
  const p = parse(raw)
  if (!p.ok) return p
  if (list.includes(p.name)) return { ok: false, reason: `${p.name} is already in the list` }
  if (list.length >= MAX_LISTED) return { ok: false, reason: `At most ${MAX_LISTED}: remove one first` }
  return { ok: true, list: [...list, p.name], name: p.name }
}

export type NameCheck = { state: 'empty' } | { state: 'ok'; name: string } | { state: 'error'; reason: string }

export function nameCheck(raw: string, list: readonly string[], parse: (raw: string) => NameResult): NameCheck {
  if (!raw.trim()) return { state: 'empty' }
  const r = addName(list, raw, parse)
  return r.ok ? { state: 'ok', name: r.name } : { state: 'error', reason: r.reason }
}

export interface SlackSettings {
  enabled: boolean
  channels: string[]
  dms: boolean
  draftChannel: string | null
}
export type ReviewMove = 'first' | 'all' | 'never'
export type SessionLayout = 'shared' | 'split'

export const REVIEW_MOVES: readonly { value: ReviewMove; label: string }[] = [
  { value: 'first', label: 'After the first PR' },
  { value: 'all', label: 'After every PR' },
  { value: 'never', label: "Never, I'll do it myself" },
]
export const SESSION_LAYOUTS: readonly { value: SessionLayout; label: string }[] = [
  { value: 'shared', label: 'One shared session' },
  { value: 'split', label: 'One session per repository' },
]

export interface AtlassianSettings {
  enabled: boolean
  jira: {
    projects: string[]
    buildRepo: string | null
    baseBranch?: string | null
    baseBranches: Record<string, string>
    reviewMove: ReviewMove
    sessionLayout: SessionLayout
  }
}

function savedBranches(draft: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const repo of Object.keys(draft).sort()) {
    const parsed = parseBaseBranch(draft[repo])
    if (parsed.ok && parsed.branch) out[repo.toLowerCase()] = parsed.branch
  }
  return out
}

export function baseBranchProblems(draft: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [repo, text] of Object.entries(draft)) {
    const parsed = parseBaseBranch(text)
    if (!parsed.ok) out[repo] = parsed.reason
  }
  return out
}

export const baseBranchRepos = (allow: readonly string[] | null, rows: readonly { repo: string }[], draft: Record<string, string>): string[] =>
  buildRepoOptions(allow, [...rows, ...Object.keys(draft).map((repo) => ({ repo }))], null)

export const slackSection = (s: SlackSettings): SlackSettings => ({
  enabled: s.enabled,
  channels: [...s.channels],
  dms: s.dms,
  draftChannel: s.draftChannel !== null && s.channels.includes(s.draftChannel) ? s.draftChannel : null,
})

export const atlassianSection = (a: AtlassianSettings): AtlassianSettings => {
  const base = parseBaseBranch(a.jira.baseBranch ?? '')
  return {
    enabled: a.enabled,
    jira: {
      projects: [...a.jira.projects],
      buildRepo: a.jira.buildRepo,
      baseBranch: base.ok ? base.branch : null,
      baseBranches: savedBranches(a.jira.baseBranches),
      reviewMove: a.jira.reviewMove,
      sessionLayout: a.jira.sessionLayout,
    },
  }
}

export const sameSlack = (a: SlackSettings, b: SlackSettings): boolean =>
  a.enabled === b.enabled && a.dms === b.dms && a.draftChannel === b.draftChannel && sameList(a.channels, b.channels)
const sameBranches = (a: Record<string, string>, b: Record<string, string>): boolean => JSON.stringify(savedBranches(a)) === JSON.stringify(savedBranches(b))
export const sameAtlassian = (a: AtlassianSettings, b: AtlassianSettings): boolean =>
  a.enabled === b.enabled &&
  a.jira.buildRepo === b.jira.buildRepo &&
  (a.jira.baseBranch ?? null) === (b.jira.baseBranch ?? null) &&
  sameBranches(a.jira.baseBranches, b.jira.baseBranches) &&
  a.jira.reviewMove === b.jira.reviewMove &&
  a.jira.sessionLayout === b.jira.sessionLayout &&
  sameList(a.jira.projects, b.jira.projects)

export function draftChannelOptions(channels: readonly string[]): { value: string | null; label: string }[] {
  if (channels.length === 0) return []
  return [{ value: null, label: `First channel (${channels[0]})` }, ...channels.map((c) => ({ value: c, label: c }))]
}

export function buildRepoOptions(allow: readonly string[] | null, rows: readonly { repo: string }[], current: string | null): string[] {
  const out = new Map<string, string>()
  const add = (r: string) => {
    if (repoName(r) && covered(r, allow) && !out.has(r.toLowerCase())) out.set(r.toLowerCase(), r)
  }
  for (const p of allow ?? []) add(p)
  for (const { repo } of rows) add(repo)
  if (current) add(current)
  return [...out.entries()].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)).map(([, v]) => v)
}

export type ModuleState = 'unchecked' | 'ok' | 'failing' | 'off'
export interface ModuleStatus {
  state: ModuleState
  detail: string
  at: number | null
}
export const STATE_TONES: Record<ModuleState, 'ok' | 'bad' | 'mute'> = { ok: 'ok', failing: 'bad', unchecked: 'mute', off: 'mute' }

export function agoText(at: number | null, now: number): string {
  if (at === null || !Number.isFinite(at)) return ''
  const s = Math.max(0, Math.round((now - at) / 1000))
  if (s < 45) return 'just now'
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min ago`
  const h = Math.round(m / 60)
  if (h < 48) return `${h} h ago`
  return `${Math.round(h / 24)} d ago`
}

export const stateWord = (state: ModuleState): string => (state === 'ok' ? 'Working' : state === 'failing' ? 'Failing' : '')

export function statusLine(s: ModuleStatus, now: number): string {
  const word = stateWord(s.state)
  const text = word ? `${word}: ${s.detail}` : s.detail
  return s.at === null ? text : `${text} · ${agoText(s.at, now)}`
}

export interface SourcesInput {
  github: boolean
  slackOn: boolean
  channels: readonly string[]
  dms: boolean
  requested: boolean
  allOpen: boolean
}

export const slackReads = (i: SourcesInput): { channel: boolean; dm: boolean } => ({ channel: i.slackOn && i.channels.length > 0, dm: i.slackOn && i.dms })

const joinWords = (xs: readonly string[], last: 'and' | 'or'): string => (xs.length <= 1 ? (xs[0] ?? '') : `${xs.slice(0, -1).join(', ')} ${last} ${xs[xs.length - 1]}`)

export function listsSentence(i: SourcesInput): string {
  if (!i.github) return 'Lists: nothing. GitHub is off, so there is no Reviews screen and conn reads no PR.'
  const slack = slackReads(i)
  const where: string[] = []
  if (slack.channel) where.push(`posted in ${joinWords(i.channels, 'or')}`)
  if (slack.dm) where.push('sent to you in a DM')
  if (!i.requested && !i.allOpen && where.length === 0) return 'Lists: nothing. Turn on a source below.'
  if (i.allOpen) {
    const head = 'Lists: every open, non-draft PR in your allowed repositories that you did not write.'
    if (where.length === 0) return head
    return `${head} PRs ${where.join(', or ')} show their Slack links; the rest are tagged "not in a channel".`
  }
  const parts: string[] = []
  if (i.requested) parts.push('PRs that request your review')
  if (slack.channel) parts.push(`PRs posted in ${joinWords(i.channels, 'or')}`)
  if (slack.dm) parts.push('PRs sent to you in a DM')
  const body = `Lists: ${joinWords(parts, 'and')}.`
  if (where.length > 0) return `${body} A PR that is only ready for review, with no message about it, is left out.`
  return `${body} Reviews makes no Slack call.`
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
const onOff = (b: boolean) => (b ? 'on' : 'off')

export const wroteGithub = (enabled: boolean): string => `Saved: GitHub is ${onOff(enabled)}`

export function wroteSlack(s: SlackSettings): string {
  const channels = s.channels.length ? `${count(s.channels.length, 'channel', 'channels')} (${s.channels.join(', ')})` : 'no channels'
  const draft = s.draftChannel ? `, drafts in ${s.draftChannel}` : s.channels.length ? `, drafts in ${s.channels[0]}` : ', no drafts'
  return `Saved: Slack is ${onOff(s.enabled)}, ${channels}, DM scan ${onOff(s.dms)}${draft}`
}

export function wroteAtlassian(a: AtlassianSettings): string {
  const keys = a.jira.projects.length ? `${count(a.jira.projects.length, 'project', 'projects')} (${a.jira.projects.join(', ')})` : 'no projects'
  return `Saved: Atlassian is ${onOff(a.enabled)}, ${keys}${a.jira.buildRepo ? `, default repository ${a.jira.buildRepo}` : ''}${a.jira.baseBranch ? `, base branch ${a.jira.baseBranch}` : ''}`
}

export const wroteReviews = (r: { requested: boolean; allOpen: boolean }): string =>
  `Saved: "Requests me" is ${onOff(r.requested)}, "Every open non-draft PR" is ${onOff(r.allOpen)}`
