import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { test } from 'node:test'

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8')
const switcher = read('./AgentSwitcher.svelte')
const agent = read('../pages/AgentPage.svelte')

test('the agent dots scale their glow by --glow: the switcher tab and the agent page status dot', () => {
  assert.ok(/box-shadow: 0 0 8px color-mix\(in oklch, \{w \? WAIT : agentDot\([^)]*\)\} calc\(100% \* var\(--glow\)\), transparent\)/.test(switcher), 'AgentSwitcher tab dot')
  assert.ok(/box-shadow: 0 0 10px color-mix\(in oklch, \{statusDot\(agent\)\} calc\(100% \* var\(--glow\)\), transparent\)/.test(agent), 'AgentPage status dot')
})

test('no page or row builds a zero-offset glow straight from a code colour', () => {
  const files = [...readdirSync(new URL('../pages/', import.meta.url)).filter((f) => f.endsWith('.svelte')).map((f) => `../pages/${f}`), './MyPrRow.svelte']
  const scaled = (code: string) => {
    const branches = code.match(/'[^']*'/g)
    return !!branches && branches.every((b) => b.includes('var(--glow)'))
  }
  const bare = files.flatMap((f) =>
    read(f).split('\n').flatMap((l, i) => {
      const hits = [...l.matchAll(/\b0 0 \d+px (?:\{([^{}]*)\}|' \+)/g)].filter((m) => !(m[1] !== undefined && scaled(m[1])))
      return hits.length ? [`${f}:${i + 1}`] : []
    }),
  )
  assert.deepEqual(bare, [])
})
