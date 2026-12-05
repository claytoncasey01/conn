// A CONN_CLAUDE that starts claude as a child never registers under the process id Conn started.

export const NOT_LINKED = 'Not linked to a Claude session yet'

export const NOT_LINKED_WHY =
  'Conn started this program, but no Claude session has registered under its process yet. If CONN_CLAUDE is a wrapper that starts claude as a child instead of running it in its place (exec), it never will: set CONN_CLAUDE to claude itself.'

export const notLinked = (s: { hosted?: boolean; sessionId: string; exitCode?: number }): boolean =>
  s.hosted === true && s.sessionId === '' && s.exitCode === undefined
