// Tells the server the theme's background, so a program asking for it (OSC 11)
// picks a palette that reads on it.
import { api } from './api.ts'
import { terminalTheme } from './terminalTheme.ts'
import type { TokenSet } from './theme/types.ts'

export function backgroundSender(): (tokens: Readonly<TokenSet>) => Promise<void> {
  let sent: string | null = null
  return async (tokens) => {
    const background = terminalTheme(tokens).background
    if (!background || background === sent) return
    sent = background
    try {
      const r = await api('/api/term/background', {
        method: 'PUT',
        headers: { 'x-conn': '1', 'content-type': 'application/json' },
        body: JSON.stringify({ background }),
      })
      if (!r.ok) sent = null
    } catch {
      sent = null
    }
  }
}
