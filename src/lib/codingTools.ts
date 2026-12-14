// The AI coding tools besides Claude Code that Conn lists, by the app name each reports.
const NAMES: Record<string, string> = {
  codex: 'Codex',
  antigravity: 'Antigravity',
  opencode: 'OpenCode',
}

export const toolName = (app: string): string => NAMES[app] ?? app
