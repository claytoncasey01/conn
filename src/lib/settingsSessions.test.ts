// The "Where sessions open" card's pure parts: the section as the server sends it, the body a save sends (held to the server's own
// answers in testdata/answers/settings.json) and the line a save leaves. No setting names a program.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { validateSection } from './serverAnswers.ts'
import {
  APP_CHOICES,
  WHERE_CHOICES,
  readSessions,
  rexSessionChoices,
  rexUnpicked,
  sameSessions,
  sessionsDiffer,
  sessionsSection,
  sessionsUntouched,
  whereHelp,
  wroteSessions,
  type SessionsSettings,
} from './settingsSessions.ts'

const REX_SESSION = 'session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d'

test('a section the page cannot read is the defaults: inside Conn, resume on launch, Claude Code’s advisor, cmux, the conn Rex session; a terminal command is not read', () => {
  const defaults = { where: 'inside', resumeOnLaunch: true, advisor: 'claude-code', terminalApp: 'cmux', rexPlacement: 'conn', rexSession: '' }
  for (const raw of [undefined, null, 5, 'inside', [], {}]) assert.deepEqual(readSessions(raw), defaults)
  assert.deepEqual(readSessions({ where: 'tmux', resumeOnLaunch: 'no', advisor: 'claude-opus-5-5', terminalApp: 'iterm', rexPlacement: 'current', rexSession: 'personal' }), defaults)
  assert.deepEqual(readSessions({ where: 'command', terminalCommand: ['/bin/sh', '-c', '{command}'], resumeOnLaunch: false, advisor: 'fable' }), {
    ...defaults,
    where: 'command',
    resumeOnLaunch: false,
    advisor: 'fable',
  })
  assert.deepEqual(readSessions({ terminalApp: 'rex', rexPlacement: 'session', rexSession: REX_SESSION }), {
    ...defaults,
    terminalApp: 'rex',
    rexPlacement: 'session',
    rexSession: REX_SESSION,
  })
  // The server reads a placement in a session with none picked as conn, and so does the page.
  assert.deepEqual(readSessions({ terminalApp: 'rex', rexPlacement: 'session', rexSession: '' }), { ...defaults, terminalApp: 'rex' })
})

test('each terminal app is one the server takes, with a label', () => {
  assert.deepEqual(
    APP_CHOICES.map((c) => c.value),
    ['cmux', 'rex'],
  )
  for (const c of APP_CHOICES) {
    assert.ok(c.label.length > 0)
    assert.equal(validateSection('sessions', { terminalApp: c.value }).ok, true, c.value)
  }
  assert.equal(validateSection('sessions', { terminalApp: 'iterm' }).ok, false)
})

test('each choice is one the server takes, with a line of help', () => {
  assert.deepEqual(
    WHERE_CHOICES.map((c) => c.value),
    ['inside', 'terminal', 'command'],
  )
  for (const c of WHERE_CHOICES) {
    assert.ok(c.label.length > 0)
    assert.ok(c.help.length > 0 && !c.help.includes('\n'), c.value)
    assert.equal(validateSection('sessions', { where: c.value }).ok, true, c.value)
  }
  assert.match(WHERE_CHOICES[0].help, /inside Conn/)
  assert.equal(WHERE_CHOICES[1].help, 'Each session opens in your terminal app, chosen below: cmux or Rex.')
})

test('the help under My terminal names the app chosen; the other choices keep their own', () => {
  assert.equal(whereHelp('terminal', 'cmux'), 'Each session opens in a new cmux workspace. Rex is the other terminal app, chosen below.')
  assert.equal(whereHelp('terminal', 'rex'), 'Each session opens in a new Rex window, in the Rex session chosen below. cmux is the other terminal app.')
  for (const c of WHERE_CHOICES.filter((c) => c.value !== 'terminal')) {
    for (const app of APP_CHOICES) assert.equal(whereHelp(c.value, app.value), c.help, `${c.value} in ${app.value}`)
  }
})

test('a Rex session id the page keeps is one the server keeps (the recorded validateSection cases)', () => {
  const ids = [
    REX_SESSION,
    'session:0B1F2C3D-4E5F-4A6B-8C7D-9E0F1A2B3C4D',
    'session:0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4',
    'session:0b1f2c3d4e5f4a6b8c7d9e0f1a2b3c4d',
    'block:00000000-0000-4000-8000-000000000011',
    '0b1f2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d',
    'personal',
  ]
  for (const id of ids) assert.equal(readSessions({ rexSession: id }).rexSession === id, validateSection('sessions', { rexSession: id }).ok, id)
})

test('a save sends the whole section, and the server takes it as sent; a terminal command sent by an older page is not kept', () => {
  const good = { where: 'terminal' as const, resumeOnLaunch: false, advisor: 'claude-code' as const, terminalApp: 'cmux' as const, rexPlacement: 'conn' as const, rexSession: '' }
  assert.deepEqual(sessionsSection(good), good)
  const answer = validateSection('sessions', sessionsSection(good))
  assert.equal(answer.ok, true)
  assert.deepEqual(answer.value, good)
  const rex = { where: 'terminal' as const, resumeOnLaunch: true, advisor: 'fable' as const, terminalApp: 'rex' as const, rexPlacement: 'session' as const, rexSession: REX_SESSION }
  assert.deepEqual(sessionsSection(rex), rex)
  assert.deepEqual(validateSection('sessions', sessionsSection(rex)).value, rex)
  // A Rex session placement with none picked is sent as conn, as the server reads it, so a save made once the placement is hidden (another
  // app, or inside Conn) is not refused over a control the person no longer sees.
  const unpicked = { ...good, where: 'inside' as const, resumeOnLaunch: true, terminalApp: 'rex' as const, rexPlacement: 'session' as const }
  const sent = { ...unpicked, rexPlacement: 'conn' as const }
  assert.deepEqual(sessionsSection(unpicked), sent)
  assert.deepEqual(validateSection('sessions', sessionsSection(unpicked)), { ok: true, value: sent })
  assert.deepEqual(sessionsSection({ ...unpicked, terminalApp: 'cmux' }), { ...sent, terminalApp: 'cmux' })
  const old = validateSection('sessions', { where: 'inside', terminalCommand: ['/bin/sh', '-c', '{command}'] })
  assert.deepEqual(old.value, { where: 'inside', resumeOnLaunch: true, advisor: 'claude-code', terminalApp: 'cmux', rexPlacement: 'conn', rexSession: '' })
})

test('two drafts are the same when every field is', () => {
  const a = { where: 'inside' as const, resumeOnLaunch: true, advisor: 'claude-code' as const, terminalApp: 'cmux' as const, rexPlacement: 'conn' as const, rexSession: '' }
  assert.equal(sameSessions(a, { ...a }), true)
  assert.equal(sameSessions(a, { ...a, where: 'command' }), false)
  assert.equal(sameSessions(a, { ...a, resumeOnLaunch: false }), false)
  assert.equal(sameSessions(a, { ...a, advisor: 'fable' }), false)
  assert.equal(sameSessions(a, { ...a, terminalApp: 'rex' }), false)
  assert.equal(sameSessions(a, { ...a, rexPlacement: 'session' }), false)
  assert.equal(sameSessions(a, { ...a, rexSession: REX_SESSION }), false)
})

test('a save says where sessions now open, and their advisor', () => {
  const own = 'claude-code' as const
  const apps = { terminalApp: 'cmux' as const, rexPlacement: 'conn' as const, rexSession: '' }
  assert.equal(wroteSessions({ where: 'inside', resumeOnLaunch: true, advisor: own, ...apps }), 'Saved: sessions open inside Conn, and resume when conn starts. Advisor: Claude Code’s setting')
  assert.equal(wroteSessions({ where: 'inside', resumeOnLaunch: false, advisor: 'fable', ...apps }), 'Saved: sessions open inside Conn, and do not resume when conn starts. Advisor: Fable')
  assert.equal(wroteSessions({ where: 'terminal', resumeOnLaunch: false, advisor: own, ...apps }), 'Saved: sessions open in cmux, and those that ran inside Conn do not resume. Advisor: Claude Code’s setting')
  assert.equal(
    wroteSessions({ where: 'terminal', resumeOnLaunch: true, advisor: 'opus', ...apps }),
    'Saved: sessions open in cmux, and those that ran inside Conn resume once sessions open inside Conn again. Advisor: Opus',
  )
  assert.equal(
    wroteSessions({ where: 'command', resumeOnLaunch: true, advisor: 'sonnet', ...apps }),
    'Saved: conn shows the command to paste, and those that ran inside Conn resume once sessions open inside Conn again. Advisor: Sonnet',
  )
})

test('a save says which terminal app sessions open in, and where in Rex', () => {
  const rex = { where: 'terminal' as const, resumeOnLaunch: false, advisor: 'claude-code' as const, terminalApp: 'rex' as const, rexPlacement: 'conn' as const, rexSession: '' }
  const tail = ', and those that ran inside Conn do not resume. Advisor: Claude Code’s setting'
  assert.equal(wroteSessions(rex), `Saved: sessions open in Rex, in the Rex session conn${tail}`)
  assert.equal(wroteSessions({ ...rex, rexPlacement: 'session', rexSession: REX_SESSION }), `Saved: sessions open in Rex, in the Rex session you picked${tail}`)
  // A Rex session of my own with none picked was saved as the conn session, and the line says why.
  assert.equal(wroteSessions(rex, true), `Saved: sessions open in Rex, in the Rex session conn, since no Rex session of your own is picked${tail}`)
  // The terminal app only matters when sessions open in a terminal.
  assert.equal(wroteSessions({ ...rex, where: 'command' }), `Saved: conn shows the command to paste${tail}`)
})

// The card's three decisions about its draft, over the case a reload used to undo: Rex, "A session of my own", none picked yet.
const SAVED: SessionsSettings = { where: 'terminal', resumeOnLaunch: true, advisor: 'claude-code', terminalApp: 'rex', rexPlacement: 'conn', rexSession: '' }
const CHOSEN: SessionsSettings = { ...SAVED, rexPlacement: 'session' }

test('a Rex session of my own with none picked is an edit a reload keeps, though a save would change nothing', () => {
  assert.equal(rexUnpicked(CHOSEN), true)
  assert.equal(sessionsUntouched(CHOSEN, SAVED), false, 'the draft is touched, so a newer save from elsewhere does not replace it')
  assert.equal(sessionsDiffer(CHOSEN, SAVED), false, 'a save of it sends conn, which is saved already')
  assert.equal(sessionsUntouched(SAVED, SAVED), true)
})

test('picking a Rex session makes the draft one to save; clearing a saved one saves the conn session', () => {
  const picked = { ...CHOSEN, rexSession: REX_SESSION }
  assert.equal(rexUnpicked(picked), false)
  assert.equal(sessionsDiffer(picked, SAVED), true)
  assert.equal(sessionsDiffer(picked, picked), false)
  const cleared = { ...picked, rexSession: '' }
  assert.equal(sessionsDiffer(cleared, picked), true)
  assert.deepEqual(sessionsSection(cleared), SAVED)
})

test('each advisor is one the server takes', () => {
  for (const advisor of ['claude-code', 'fable', 'opus', 'sonnet']) assert.equal(validateSection('sessions', { advisor }).ok, true, advisor)
  assert.equal(validateSection('sessions', { advisor: 'claude-opus-5-5' }).ok, false)
})

const OTHER_SESSION = 'session:11111111-2222-4333-8444-555555555555'
const LISTED = [
  { id: REX_SESSION, label: 'personal' },
  { id: OTHER_SESSION, label: 'work' },
]

test('a Rex session list is offered by label, in the order Rex gave it, with the saved one chosen when it is there', () => {
  assert.deepEqual(rexSessionChoices(LISTED, REX_SESSION), [
    { id: REX_SESSION, label: 'personal', gone: false },
    { id: OTHER_SESSION, label: 'work', gone: false },
  ])
})

test('a saved Rex session that is not in the list is kept, last, as a session that no longer exists', () => {
  assert.deepEqual(rexSessionChoices(LISTED, 'session:99999999-aaaa-4bbb-8ccc-dddddddddddd'), [
    { id: REX_SESSION, label: 'personal', gone: false },
    { id: OTHER_SESSION, label: 'work', gone: false },
    { id: 'session:99999999-aaaa-4bbb-8ccc-dddddddddddd', label: 'a session that no longer exists', gone: true },
  ])
})

test('with no saved Rex session the list is as it came, and an empty list is empty', () => {
  assert.deepEqual(
    rexSessionChoices(LISTED, '').map((c) => c.id),
    [REX_SESSION, OTHER_SESSION],
  )
  assert.deepEqual(rexSessionChoices([], ''), [])
  assert.deepEqual(rexSessionChoices([], REX_SESSION), [{ id: REX_SESSION, label: 'a session that no longer exists', gone: true }])
})

test('a Rex session without a label is offered by its id, and labels that repeat each show the start of their id', () => {
  const unlabelled = { id: OTHER_SESSION, label: '' }
  const twin = { id: 'session:33333333-4444-4555-8666-777777777777', label: 'personal' }
  const rows: { list: { id: string; label: string }[]; want: string[] }[] = [
    { list: [unlabelled], want: [OTHER_SESSION] },
    { list: [LISTED[0], twin], want: ['personal (0b1f2c3d)', 'personal (33333333)'] },
    { list: [LISTED[0], unlabelled, twin, LISTED[1]], want: ['personal (0b1f2c3d)', OTHER_SESSION, 'personal (33333333)', 'work'] },
    // The conn session left out does not make another session's label a repeat.
    { list: [{ id: twin.id, label: 'conn' }, { ...LISTED[0], label: 'conn' }], want: [] },
  ]
  for (const row of rows) {
    assert.deepEqual(
      rexSessionChoices(row.list, '').map((c) => c.label),
      row.want,
    )
  }
  // A saved conn session is offered; any other conn session is still left out, so its label is no repeat.
  assert.deepEqual(
    rexSessionChoices([{ id: twin.id, label: 'conn' }, { ...LISTED[0], label: 'conn' }], twin.id).map((c) => c.label),
    ['conn'],
  )
  assert.deepEqual(
    rexSessionChoices([{ id: twin.id, label: 'work' }, LISTED[1], { id: REX_SESSION, label: 'conn' }], REX_SESSION).map((c) => c.label),
    ['work (33333333)', 'work (11111111)', 'conn'],
  )
})

test('the Rex session conn made is not offered as a session of my own, since choosing conn is the other placement', () => {
  const connId = 'session:22222222-3333-4444-8555-666666666666'
  const withConn = [{ id: connId, label: 'conn' }, ...LISTED]
  assert.deepEqual(
    rexSessionChoices(withConn, '').map((c) => c.id),
    [REX_SESSION, OTHER_SESSION],
  )
  // A saved id that is that session still exists, so it stays on the list rather than being called gone.
  assert.deepEqual(rexSessionChoices(withConn, connId)[0], { id: connId, label: 'conn', gone: false })
})
