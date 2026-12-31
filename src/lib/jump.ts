/** A session in cmux or Rex: Conn can only type into a terminal it knows, and shows a hosted one itself. */
export const inTerminalApp = (row: { canReply: boolean; hosted?: boolean }): boolean => row.canReply && row.hosted !== true
