import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const limit = (source: string, pattern: RegExp) => source.match(pattern)?.[1]

test('a reply box takes no more than the server accepts', () => {
  const server = limit(read('../../internal/sessions/actions.go'), /maxReplyUnits\s*=\s*(\d+)/)
  const page = limit(read('./live.svelte.ts'), /export const maxReplyUnits = (\d+)/)
  assert.ok(server)
  assert.equal(page, server)
})
