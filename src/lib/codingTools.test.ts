import assert from 'node:assert/strict'
import { test } from 'node:test'
import { toolName } from './codingTools.ts'

test('each listed tool has its name', () => {
  for (const [app, name] of [
    ['codex', 'Codex'],
    ['antigravity', 'Antigravity'],
    ['opencode', 'OpenCode'],
  ]) {
    assert.equal(toolName(app), name)
  }
})

test('a tool Conn has no name for shows as it reports itself', () => {
  assert.equal(toolName('newtool'), 'newtool')
})
