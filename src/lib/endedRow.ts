export const endedHosted = (row: { hosted?: boolean; exitCode?: number }): boolean => row.hosted === true && row.exitCode !== undefined

export const endedLabel = (exitCode: number): string => `Ended · ${exitCode}`

export const removeAsk = (name: string): string => `Remove ${name} from the list?`
