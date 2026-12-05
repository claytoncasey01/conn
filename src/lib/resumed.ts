import type { ResumedSession, Snapshot } from './types.ts'

export function resumedOf(snap: Snapshot | null): ResumedSession[] {
  return snap?.resumed?.sessions ?? []
}

export function resumedLine(sessions: ResumedSession[]): string {
  const count = sessions.length === 1 ? '1 session' : `${sessions.length} sessions`
  return `Resumed ${count} that ran when Conn quit: ${sessions.map(s => s.name).join(', ')}.`
}

export type Stop = (id: string, force: boolean) => Promise<{ ok: boolean; error?: string }>

export async function stopAll(sessions: ResumedSession[], stop: Stop): Promise<string[]> {
  const failed: string[] = []
  for (const session of sessions) {
    const r = await stop(session.id, true)
    if (!r.ok) failed.push(`${session.name}: ${r.error ?? 'failed'}`)
  }
  return failed
}

export function bannerShown(sessions: ResumedSession[], dismissed: ReadonlySet<string>): boolean {
  return sessions.some(s => !dismissed.has(s.id))
}
