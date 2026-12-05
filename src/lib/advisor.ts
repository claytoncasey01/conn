export type AdvisorChoice = 'claude-code' | 'fable' | 'opus' | 'sonnet'

export const DEFAULT_ADVISOR: AdvisorChoice = 'claude-code'

export const ADVISOR_CHOICES: readonly { value: AdvisorChoice; label: string }[] = [
  { value: 'claude-code', label: 'Claude Code’s setting' },
  { value: 'fable', label: 'Fable' },
  { value: 'opus', label: 'Opus' },
  { value: 'sonnet', label: 'Sonnet' },
]

const VALUES: readonly unknown[] = ADVISOR_CHOICES.map((c) => c.value)

export const advisorOf = (v: unknown): AdvisorChoice => (VALUES.includes(v) ? (v as AdvisorChoice) : DEFAULT_ADVISOR)

export const advisorLabel = (v: unknown): string => ADVISOR_CHOICES.find((c) => c.value === advisorOf(v))!.label

export type AdvisorPick = AdvisorChoice | ''

export const ADVISOR_PICKS: readonly { value: AdvisorPick; label: string }[] = [{ value: '', label: 'As in Settings' }, ...ADVISOR_CHOICES]

export function withAdvisor<T extends object>(body: T, pick: AdvisorPick): T | (T & { advisor: AdvisorChoice }) {
  return pick === '' ? body : { ...body, advisor: pick }
}
