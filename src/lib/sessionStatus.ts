import type { SessionStatus, ToolSession } from './types.ts'

export const statusDot = (status: SessionStatus): string =>
  status === 'waiting' ? 'var(--warn)' : status === 'busy' ? 'var(--role-lead)' : 'color-mix(in oklab, var(--mu) 65%, var(--bg))'

export const statusLabel = (status: SessionStatus): string => (status === 'waiting' ? 'Needs input' : status === 'busy' ? 'Live' : 'Idle')

export const toolDot = (tool: Pick<ToolSession, 'status' | 'failed'>): string => (tool.failed ? 'var(--bad)' : statusDot(tool.status))

export const toolLabel = (tool: Pick<ToolSession, 'status' | 'failed'>): string => (tool.failed ? 'Error' : statusLabel(tool.status))
