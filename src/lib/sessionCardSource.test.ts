// A Sessions card's markup, held as text like the other source tests: its buttons share the footer's wrapping row with the
// chips, so a wide button (Neon's tracking, a hosted card's Terminal, Interrupt and Stop) takes room from them, never covers them.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const page = readFileSync(new URL('../pages/Sessions.svelte', import.meta.url), 'utf8')

/** The card's markup, from the surface to the end of the list of cards */
const card = /class="surf sess brk"[\s\S]*?<\/section>/.exec(page)?.[0] ?? ''

test('the card holds its link, then a footer of the chips and the buttons', () => {
  assert.match(card, /<a class="sess-link"[\s\S]*?<\/a>\s*<div style="display: flex; flex-wrap: wrap/)
  assert.match(card, /<\/a>[\s\S]*?~\{usd\(s\.costUsd\)\}[\s\S]*?<StopSession /)
})

test('the link opens the session from anywhere on the card the chips and buttons leave free', () => {
  assert.match(page, /\.sess-link::after \{ content: ''; position: absolute; inset: 0; \}/)
  const footer = card.slice(card.indexOf('</a>'))
  assert.equal(footer.match(/<div style="position: relative;/g)?.length, 2, 'the chips and the buttons are raised above it')
})

test('nothing in the card is laid over the footer', () => {
  const footer = card.slice(card.indexOf('</a>'))
  assert.doesNotMatch(footer, /position: absolute/)
})

test('the buttons sit on the card itself, with no fill of their own that a glass look would frost into a box', () => {
  const buttons = /<div style="(position: relative; margin-left: auto;[^"]*)"/.exec(card)?.[1] ?? ''
  assert.ok(buttons, 'the button group is in the footer')
  assert.doesNotMatch(buttons, /background|var\(--panel\)/)
})

test('the card shows the link\'s focus ring, which the link itself does not draw', () => {
  assert.match(page, /\.sess-link:focus-visible \{ outline: none; \}/)
  assert.match(page, /\.sess:has\(> \.sess-link:focus-visible\) \{ outline: 2px solid/)
})
