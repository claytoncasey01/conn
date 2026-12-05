const LABELS: Record<string, string> = { build: 'Build', adhoc: 'Ad hoc', review: 'Review', selfreview: 'Self-review' }

export const kindLabel = (kind: string): string => LABELS[kind] ?? kind
