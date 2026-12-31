export type AgentStatus = 'running' | 'done' | 'stalled'
export type SessionStatus = 'busy' | 'waiting' | 'idle'

export interface ToolCall {
  id: string
  name: string
  summary: string
  /** ms epoch. */
  at: number
  ms: number | null
  error: boolean
  result: string
}

export interface Agent {
  id: string
  /** 'teammate' is a claude of its own, started by the lead. */
  type: string
  description: string
  model: string
  status: AgentStatus
  /** 1 is spawned by the lead, 2+ by another agent. */
  depth: number
  parentId: string | null
  startedAt: number
  lastAt: number
  endedAt: number | null
  calls: number
  errors: number
  nested: number
  lastAction: string
  tools: Record<string, number>
  tokensOut: number
  costUsd: number
  task: string
  result: string
  inCall?: boolean
}

export interface LogLine {
  at: number
  who: 'lead' | 'advisor' | 'agent'
  label: string
  text: string
}

/** The tab that started it: a run key, pr-<number> or self-<repo>-<number> names it. */
export type SessionKind = 'build' | 'adhoc' | 'review' | 'selfreview'

export interface SessionSummary {
  /** A live session's pid, or the host's id for a hosted one. */
  id: string
  pid: number
  /** The Claude session uuid. */
  sessionId: string
  name: string
  kind: SessionKind
  cwd: string
  project: string
  /** Lowercase `owner/repo` of the folder's GitHub origin. */
  repo: string | null
  branch: string
  status: SessionStatus
  waitingFor: string | null
  /** The dashboard can type into its terminal. */
  canReply: boolean
  hosted?: boolean
  exitCode?: number
  /** The ports of the local servers its Rex terminal runs. */
  servers?: number[]
  ask: Ask | null
  startedAt: number
  updatedAt: number
  model: string
  mode: string
  pr: { number: number; url: string } | null
  shells: number
  /** Tokens in the last context, and the window they are measured against. */
  ctxTokens: number
  ctxWindow: number
  leadCalls: number
  advisorCalls: number
  advisorModel: string
  agentsTotal: number
  agentsRunning: number
  activity: string
  costUsd: number
  /** Some responses had no known price and are left out of costUsd. */
  costPartial: boolean
}

/** One call to the advisor; its answer is encrypted in the transcript. */
export interface Consult {
  id: string
  at: number
  endedAt: number | null
  by: string
  byLabel: string
  before: string
  after: string
}

export interface Archived {
  endedAt: number
  source: 'live' | 'backfill'
  transcriptAvailable: boolean
  resumedFrom: string | null
}

export interface SessionTeam {
  name: string
  leadSessionId: string
  leadId: string | null
}

export interface SessionDetail extends SessionSummary {
  lead: Agent
  consults: Consult[]
  agents: Agent[]
  log: LogLine[]
  tools: Record<string, number>
  errors: number
  archived?: Archived
  /** Set on a teammate of a lead, whose cost is already in the lead's. */
  team?: SessionTeam | null
}

/** A Rex terminal running an AI coding tool other than Claude Code. */
export interface ToolSession {
  /** The terminal's Rex block. */
  id: string
  /** The app name the tool reports, such as `codex`. */
  tool: string
  /** The tool's own name, such as `Codex`. */
  toolName: string
  cwd: string
  project: string
  repo: string | null
  status: SessionStatus
  waitingFor: string | null
  /** The tool's last turn ended in an error; it waits for input again. */
  failed: boolean
  activity: string
  updatedAt: number
}

export interface Snapshot {
  at: number
  sessions: SessionDetail[]
  /** Terminals running another AI coding tool; `sessions` are Claude Code's. */
  otherTools: ToolSession[]
  runs: Run[]
  /** `error` is set when History is off or its database cannot be read. */
  history: { failed: number; backfill: { total: number; done: number } | null; error: string | null }
  reviews: ReviewsView
  myPrs?: MyPrsView
  /** No repository allowlist is saved yet; every page but themes and Settings says so. */
  setup: boolean
  /** The Atlassian module is enabled and lists a Jira project. */
  openWork: boolean
  resumed?: { sessions: ResumedSession[] }
  where?: string
}

export interface ResumedSession {
  id: string
  name: string
}

export interface ChatMessage {
  role: 'user' | 'assistant'
  text: string
  at: number | null
}

export interface AgentDetail {
  conversation?: { messages: ChatMessage[] | null; earlier: boolean }
  excerpt?: { first: string; final: string }
  agent: Agent
  toolCalls: ToolCall[]
}

export type ResearchModel = 'haiku' | 'sonnet'

export interface Ticket {
  key: string
  title: string
  type: string
  status: string
  statusCategory: 'new' | 'indeterminate' | 'done' | ''
  priority: string
  assignee: string
  mine: boolean
  desc: string
  links: number
  comments: number | null
}

export interface WorkList {
  tickets: Ticket[]
  fetchedAt: number | null
  fetching: boolean
  fetchStartedAt: number | null
  step: string | null
  needsAuth: string[]
  error: string | null
  truncated: boolean
  projects: string[]
  build: WorkBuild
}

export interface BuildRepo {
  repo: string
  base: string | null
  ready: boolean
  reason: string | null
}

export interface WorkBuild {
  repos: BuildRepo[]
  default: string | null
  layout: RunLayout
}

export type RunStage = 'research' | 'ask' | 'build' | 'pr'
export type RunState =
  | 'starting'
  | 'researching'
  | 'asking'
  | 'building'
  | 'pr_open'
  | 'failed'
  | 'interrupted'
  | 'cancelled'

export type SourceName = 'JIRA' | 'CONFLUENCE' | 'SLACK' | 'CODE'

export interface RunAgent {
  id: 'jira' | 'confluence' | 'slack' | 'code'
  name: string
  model: string
  state: 'queued' | 'running' | 'done' | 'error'
  finding: string
  startedAt: number | null
  endedAt: number | null
}

export interface RunAnswered {
  q: string
  a: string
  src: SourceName
  where: string
  conf: 'HIGH' | 'MEDIUM' | 'LOW'
}

export interface RunQuestion {
  id: string
  text: string
  why: string
  choices: { id: string; label: string }[]
  answer: string | null
}

export interface RunLog {
  at: number
  kind: 'status' | 'branch' | 'agent' | 'source' | 'ask' | 'build' | 'pr' | 'error'
  text: string
}

export interface RunSession {
  name: string
  sessionId: string | null
  pid: number | null
  status: SessionStatus | null
}

export interface RunRepo {
  /** "" for a run from before Settings. */
  repo: string
  base: string
  prBase: string
  branch: string
  worktree: string
  session: RunSession | null
  /** Claude's id for the build session, kept to resume it after it exits. */
  claudeSessionId: string | null
  manualCommand: string | null
  ahead: number
  dirty: number
  pr: { url: string; number: number; status?: PrStatus } | null
  cleaned: boolean | null
}

export type RunLayout = 'shared' | 'split'

export interface PrStatus {
  state: 'open' | 'draft' | 'merged' | 'closed'
  checks: {
    state: 'none' | 'pending' | 'passing' | 'failing'
    total: number
    pending: number
    failed: string[]
  }
  review: string
  mergeable: string
  at: number
}

export interface Run {
  key: string
  title: string
  model: ResearchModel
  state: RunState
  stage: RunStage
  startedAt: number
  updatedAt: number
  jiraStatus: string
  agents: RunAgent[]
  answered: RunAnswered[]
  questions: RunQuestion[]
  log: RunLog[]
  error: string | null
  repos: RunRepo[]
  layout: RunLayout
}

export type SummaryState = 'none' | 'queued' | 'running' | 'ready' | 'failed'

export interface HistoryRow {
  id: string
  name: string
  kind: SessionKind
  project: string
  repo: string | null
  branch: string
  startedAt: number
  endedAt: number
  model: string
  costUsd: number
  agents: number
  advisorCalls: number
  errors: number
  outcome: string
  prNumber: number | null
  ticketKey: string | null
  source: 'live' | 'backfill'
  glance: string
  summaryState: SummaryState
}

export interface HistoryList {
  rows: HistoryRow[]
  total: number
  counts: Record<string, Record<string, number>>
  facets: { models: string[]; projects: string[]; repos: string[] }
}

export interface HistoryEntry {
  row: HistoryRow
  detail: SessionDetail
  summary: { text: string; model: string; at: number; state: SummaryState; error: string | null }
}

export type ReviewState = 'new' | 'reviewing' | 'waiting' | 'rereview' | 'ready' | 'done'

export interface ReviewFinding {
  path: string
  line: number
  side: 'RIGHT' | 'LEFT'
  severity: string
  body: string
  /** Null when the diff was not read: the finding then goes in the review's body. */
  inline: boolean | null
}

export interface ReviewDraft {
  /** Names the launch the draft belongs to; POST /api/reviews/post sends it back. */
  launchAt: number
  /** Mtime of the review file in ms; the post is refused once the file was written again. */
  fileAt: number
  commit: string
  headMoved: boolean
  summary: string
  verdict: 'approve' | 'comment' | ''
  findings: ReviewFinding[]
  dropped: number
  postedAt: number | null
  url: string | null
  problems: string[]
}

export interface ReviewRow {
  /** Lowercase `owner/repo#number`: the key of the row, the REVIEW press and the seen marks. */
  key: string
  repo: string
  noClone: string | null
  /** A pattern covering this repo could not be searched at the last poll, so REVIEW waits. */
  stale?: boolean
  number: number
  title: string
  author: string
  url: string
  baseRef: string
  state: ReviewState
  reAsked: 'github' | 'slack' | null
  updated: boolean
  slackUrl: string | null
  dmUrl: string | null
  /** False when only "every open PR" lists it while the channel scan is on. */
  inChannel: boolean
  checks: PrStatus['checks']['state']
  createdAt: number
  updatedAt: number
  ended: 'merged' | 'closed' | null
  session: { name: string; status: SessionStatus } | null
  launches: number
  draft: ReviewDraft | null
}

/** The Reviews tab's state; it has no GET route, only `Snapshot.reviews`. */
export interface ReviewsView {
  channel: string
  enabled: boolean
  disabledReason: string | null
  me: string | null
  rows: ReviewRow[]
  lastPollAt: number | null
  lastScanAt: number | null
  error: string | null
  slack: 'ok' | 'needs-auth' | 'error' | 'unused'
  slackError: string | null
  dmError: string | null
  /** `seq` is the last REFRESH press, `done` the last one whose poll has finished. */
  refresh: { seq: number; done: number }
  capped?: string[]
  failed?: { pattern: string; error: string }[]
  storeError?: string | null
  /** The rate limit is used up: Reviews asks again after this time (ms). */
  pausedUntil?: number | null
  sources?: { requested: boolean; channels: string[]; dms: boolean; allOpen: boolean }
  legacy?: LegacyReview[]
}

export interface LegacyReview {
  number: number
  folder: string | null
  at: number
}

export type MyPrStatus = 'no-clone' | 'fork' | 'draft-pr' | 'running' | 'waiting' | 'findings' | 'ready' | 'draft-failed' | 'idle'

export interface RowThread {
  id: string
  by: string
  path: string | null
  line: number | null
  text: string
  /** A later commit changed its line: unresolved, but no longer an open finding. */
  outdated?: boolean
  proposal: { text: string; state: 'proposed' | 'replied' | 'posted' | 'skipped' | 'failed'; error: string | null } | null
}

export interface MyPrRow {
  repo: string
  number: number
  title: string
  url: string
  draft: boolean
  createdAt: number
  lastCommentAt: number
  openBot: number
  openHuman: number
  outdated: number
  partial: boolean
  threads: RowThread[]
  round: number
  status: MyPrStatus
  canStart: boolean
  reason: string | null
  label: 'Self-review' | 'Re-review'
  /** The saved Slack draft; not `draft`, which is the PR's own flag. */
  slackDraft?: MyPrDraft | null
  draftOff?: true
  error?: string | null
  draftRetryAt?: number | null
  ignoredReplies?: number
  /** The newest round's note on what it fixed, from its replies file: private, never posted. */
  roundSummary: { round: number; launchAt: number; text: string } | null
}

export interface MyPrDraft {
  sha: string
  text: string
  state: 'saved' | 'failed'
  error: string | null
  at: number
  tries: number
  channel?: string
}

export interface MyPrsView {
  at: number
  me: string | null
  error: string | null
  capped: boolean
  refresh: { seq: number; done: number }
  loaded: boolean
  /** A failed Slack draft is final once `tries` reaches this. */
  draftMaxTries: number
  channel: string | null
  off?: 'setup' | 'github' | null
  warning?: string | null
  /** GraphQL points the last poll cost, what is left, and when it resets (ms). */
  rate?: { cost: number; remaining: number; resetAt: number } | null
  pausedUntil?: number | null
  rows: MyPrRow[]
}

/** What a screen asks: a `question`, a tool `permission`, the input box (`text`) or `unknown`. */
export type AskKind = 'question' | 'permission' | 'text' | 'unknown'
/** One choice; `key` is the digit that picks it. */
export interface AskOption { key: string; label: string; role: 'pick' | 'allow' | 'deny' }
/** `id` names this exact prompt: a click is honored only while the screen still has it. */
export interface Ask { kind: AskKind; id: string; title: string; text: string; options: AskOption[]; since: number }
