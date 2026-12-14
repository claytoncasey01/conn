import assert from 'node:assert/strict'
import { test } from 'node:test'
import { statusDot, statusLabel, toolDot, toolLabel } from './sessionStatus.ts'

test('each status has its label', () => {
  assert.equal(statusLabel('waiting'), 'Needs input')
  assert.equal(statusLabel('busy'), 'Live')
  assert.equal(statusLabel('idle'), 'Idle')
})

test('each status has its colour', () => {
  assert.equal(statusDot('waiting'), 'var(--warn)')
  assert.equal(statusDot('busy'), 'var(--role-lead)')
  assert.match(statusDot('idle'), /var\(--mu\)/)
})

test('a tool whose last turn failed says so', () => {
  assert.equal(toolLabel({ status: 'idle', failed: true }), 'Error')
  assert.equal(toolDot({ status: 'idle', failed: true }), 'var(--bad)')
})

test('a tool that did not fail shows its status', () => {
  assert.equal(toolLabel({ status: 'busy', failed: false }), 'Live')
  assert.equal(toolDot({ status: 'busy', failed: false }), 'var(--role-lead)')
})
