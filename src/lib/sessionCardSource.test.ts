// A Sessions card's markup, held as text like the other source tests: its buttons share the footer's wrapping row with the
// chips, so a wide button (Neon's tracking, a hosted card's Terminal, Interrupt and Stop) takes room from them, never covers them.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const page = readFileSync(new URL('../pages/Sessions.svelte', import.meta.url), 'utf8')

/** The card's markup, from the surface to the end of the list of cards */
const card = /class="surf sess brk"[\s\S]*?<\/section>/.exec(page)?.[0] ?? ''

/** The card's markup after its link: the footer of chips and buttons */
const footer = card.includes('</a>') ? card.slice(card.indexOf('</a>')) : ''

/** The opening tag of the card's link */
const link = /<a class="sess-link"[^>]*>/.exec(card)?.[0] ?? ''

/** The inline style of the footer's group of buttons */
const buttonGroupStyle = /<div style="(position: relative; margin-left: auto;[^"]*)"/.exec(footer)?.[1] ?? ''

test('the card, its link and its footer are found', () => {
  assert.ok(card, 'the card')
  assert.ok(link, 'the link')
  assert.ok(footer.includes('<StopSession '), 'the footer')
})

test('the card holds its link, then a footer of the chips and the buttons', () => {
  assert.match(card, /<a class="sess-link"[\s\S]*?<\/a>\s*<div style="display: flex; flex-wrap: wrap/)
  assert.match(footer, /~\{usd\(s\.costUsd\)\}[\s\S]*?<StopSession /)
})

test('the link opens the session from anywhere on the card, the chips included', () => {
  assert.match(page, /\.sess-link::after \{ content: ''; position: absolute; inset: 0; \}/)
  assert.match(footer, /<div id="sess-chips-\{s\.id\}" style="display: flex;/)
})

// The stretched link paints over whatever is not positioned, so each title and each control is raised above it.
test('what has a title or a click of its own is raised above the stretched link', () => {
  for (const [name, pattern] of [
    ['the teammate badge', /<span title="A teammate[^"]*" style="position: relative;/],
    ['the cost chip', /<span title=\{COST_NOTE\} style="position: relative;/],
    ['the buttons', /<div style="position: relative; margin-left: auto;/],
  ] as const) {
    assert.match(card, pattern, name)
  }
})

test('the link names the chips as its description', () => {
  assert.match(link, /aria-describedby="sess-chips-\{s\.id\}"/)
})

test('nothing in the card is laid over the footer', () => {
  assert.doesNotMatch(footer, /position: absolute/)
})

test('the button group sits on the card itself, with no fill that a glass look would frost into a box', () => {
  assert.doesNotMatch(buttonGroupStyle, /background|var\(--panel\)/)
})

test('the card shows the link\'s focus ring, which the link itself does not draw', () => {
  assert.match(page, /\.sess-link:focus-visible \{ outline: none; \}/)
  assert.match(page, /a:focus-visible, \.sess:has\(> \.sess-link:focus-visible\) \{ outline: 2px solid/)
})

test('the card places its focus ring by the look\'s focus offset, so a cut corner never clips it away', () => {
  assert.match(page, /\.sess:has\(> \.sess-link:focus-visible\) \{ outline-offset: var\(--look-focus, 3px\); \}/)
})
