import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { inTerminalApp } from './jump.ts'

test('only a session whose terminal Conn knows, outside Conn, can be jumped to', () => {
  for (const [name, row, want] of [
    ['in cmux or Rex', { canReply: true }, true],
    ['in another terminal', { canReply: false }, false],
    ['inside Conn', { canReply: true, hosted: true }, false],
    ['ended inside Conn', { canReply: false, hosted: true }, false],
  ] as const) {
    assert.equal(inTerminalApp(row), want, name)
  }
})

test('Chat and the Fleet card both offer it, for those sessions only', () => {
  for (const [file, row] of [['./SessionWorkspace.svelte', 'current'], ['../pages/Sessions.svelte', 's']] as const) {
    const source = readFileSync(new URL(file, import.meta.url), 'utf8')
    assert.match(source, new RegExp(`\\{#if inTerminalApp\\(${row}\\)\\}\\s*<JumpButton id=\\{${row}\\.id\\} name=\\{${row}\\.name\\}`), file)
  }
})
