import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import recorded from '../../testdata/answers/sessions/servers.json'
import { serverLinks } from './servers.ts'

const link = (port: number) => ({ port, url: `http://localhost:${port}` })

test('a session links to its first servers and counts the rest', () => {
  for (const [name, ports, want] of [
    ['no list', undefined, { links: [], more: 0 }],
    ['one', [5173], { links: [link(5173)], more: 0 }],
    ['as many as fit', [1, 2, 3], { links: [link(1), link(2), link(3)], more: 0 }],
    ['more than fit', [1, 2, 3, 4, 5], { links: [link(1), link(2), link(3)], more: 2 }],
  ] as const) {
    assert.deepEqual(serverLinks(ports), want, name)
  }
})

test('a row from the server gives its links', () => {
  assert.deepEqual(serverLinks(recorded.servers), { links: [link(5173), link(5174), link(5175)], more: 1 })
})

test('Chat and the Fleet card both show them', () => {
  for (const [file, row] of [['./SessionWorkspace.svelte', 'current'], ['../pages/Sessions.svelte', 's']] as const) {
    const source = readFileSync(new URL(file, import.meta.url), 'utf8')
    assert.ok(source.includes(`<ServerLinks ports={${row}.servers} />`), file)
  }
})
