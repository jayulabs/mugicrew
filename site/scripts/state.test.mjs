import { readFileSync } from 'node:fs';
import test from 'node:test';
import { spawnSync } from 'node:child_process';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { beadMatches, pickBead, rowHasId, beadsHold, tuiOnScreen, loopState, selectedRow, exitSession, sessionBead, sessionBeadClosed, stretchAction } from '../recording-kit/state.mjs';

const b = (kind, status, extra = {}) => ({ labels: [`kind:${kind}`], status, title: 'T', ...extra });

test('a bead predicate checks kind, status, close reason and title', () => {
  assert.equal(beadMatches(b('landing', 'closed', { close_reason: 'landed: abc' }), { kind: 'landing', closeReason: 'landed' }), true);
  assert.equal(beadMatches(b('landing', 'closed', { close_reason: 'rolled back' }), { kind: 'landing', closeReason: 'landed' }), false);
  assert.equal(beadMatches(b('approval', 'open'), { kind: 'approval', notStatus: 'open' }), false);
});

test('a list of predicates needs every one to hold', () => {
  const all = [b('survey', 'closed'), b('grilling', 'open')];
  assert.equal(beadsHold(all, [{ kind: 'survey', status: 'closed' }, { kind: 'grilling', status: 'open' }]), true);
  assert.equal(beadsHold([all[0]], [{ kind: 'survey', status: 'closed' }, { kind: 'grilling', status: 'open' }]), false);
});

const tui = `${' mugicrew  1 Defog  2 Execute'.padEnd(100)}loop off\n❯ A terminal to-do list\n`;
const pane = 'Resume this session with:\n  claude --resume abc\n';

test('the TUI is on screen only when its loop segment is, never on an exited session pane', () => {
  assert.equal(tuiOnScreen(tui), true);
  assert.equal(tuiOnScreen(pane), false);
  assert.equal(tuiOnScreen(`${pane}\nloop off`), false);
  assert.equal(loopState(tui), 'off');
  assert.equal(loopState(tui.replace('loop off', 'loop on')), 'on');
  assert.equal(loopState(pane), undefined);
});

test('the selected row is the one under the cursor', () => {
  assert.match(selectedRow(tui), /A terminal to-do list/);
  assert.equal(selectedRow('no cursor here'), undefined);
});

test('the answers file waits on state: the loop step waits for the TUI and loop on, no prose-word waits', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  const loop = steps.find((s) => s.say === 'start the loop');
  assert.equal(loop.expectLoop, 'on');
  for (const s of steps) {
    // a session step is the responder's: an opening reply and a cap, no per-step form or follow-up switches
    if (s.session && s.send !== '/exit') {
      assert.ok(s.maxRounds > 0, `${s.session}: a round cap`);
      assert.deepEqual(Object.keys(s).filter((k) => !['session', 'reply', 'maxRounds'].includes(k)), [], `${s.session}: only reply and maxRounds`);
    }
    if (s.stretch) assert.ok(Array.isArray(s.until), `${s.stretch}: wait on bead state`);
    if (s.send === '/exit') assert.ok(s.when, '/exit goes only after bead state says the work is done');
  }
});

// The kit's tmux server runs in a recorder image with no locale: without -u it draws ❯ as _.
const kitFile = (f) => readFileSync(new URL(`../recording-kit/${f}`, import.meta.url), 'utf8');

test('the kit starts its own tmux servers UTF-8 and the recorder image sets a UTF-8 locale', () => {
  assert.match(kitFile('Containerfile'), /^ENV LANG=C\.UTF-8\b/m);
  for (const f of ['reference-run.mjs', 'todo-snap.mjs']) {
    const src = kitFile(f);
    assert.match(src, /spawnSync\('tmux', \['-u', '-L', SOCK, \.\.\.a\]/, `${f}: tmux helper runs -u`);
    assert.doesNotMatch(src, /spawnSync\('tmux', \['-L'/, `${f}: no tmux call without -u`);
  }
});

test('a frame captured from a locale-less kit tmux server still has the cursor row', { skip: spawnSync('tmux', ['-V']).status !== 0 }, () => {
  const sock = `kittest${process.pid}`;
  const env = { ...process.env, LANG: '', LC_ALL: '', LC_CTYPE: '', TERM: 'tmux-256color' };
  for (const k of Object.keys(env)) if (/^TMUX/.test(k)) delete env[k];
  const tmux = (...a) => spawnSync('tmux', ['-u', '-L', sock, ...a], { encoding: 'utf8', env });
  try {
    tmux('new-session', '-d', '-s', 'kit', '-x', '60', '-y', '5', "printf '│ ❯ A terminal to-do list\\n'; sleep 30");
    let frame = '';
    for (let i = 0; i < 30 && !frame.includes('to-do'); i++) {
      spawnSync('sleep', ['0.1']);
      frame = tmux('capture-pane', '-e', '-p', '-t', 'kit').stdout;
    }
    assert.match(selectedRow(frame) ?? '', /A terminal to-do list/);
  } finally {
    tmux('kill-server');
  }
});

const exitGuard = () => JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'))
  .steps.find((s) => s.session === 'triage' && s.send === '/exit').then;

test('the triage /exit `then` holds only once the Signal is accepted and the Chart and Survey are published', () => {
  const done = [b('signal', 'closed', { close_reason: 'charted: todo-abc' }), b('chart', 'open'), b('survey', 'open')];
  assert.equal(beadsHold(done, exitGuard()), true);
  // Chart bead made, Signal still in progress, Chart a Draft
  assert.equal(beadsHold([b('signal', 'in_progress'), b('chart', 'deferred')], exitGuard()), false);
  // Chart open but Signal still in progress
  assert.equal(beadsHold([b('signal', 'in_progress'), b('chart', 'open'), b('survey', 'open')], exitGuard()), false);
  // Signal closed, Chart published, Survey still a Draft
  assert.equal(beadsHold([done[0], done[1], b('survey', 'deferred')], exitGuard()), false);
  assert.equal(beadsHold([done[0], b('chart', 'deferred'), done[2]], exitGuard()), false);
});

// Close reasons mugicrew really writes (bd/succession.go ChartedReason "charted: <id>";
// the Landing's "landed: <sha>" in tui/exectab.go). Every closeReason in answers.json must
// match one of these as a prefix, so a mismatch fails here, not in a paid run.
const WRITTEN = { signal: 'charted: todo-abc', landing: 'landed: 0123abcd', checkpoint: 'landed: 0123abcd' };

test('every closeReason the answers file waits on matches what mugicrew writes', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  const preds = steps.flatMap((s) => [...(s.when ?? []), ...(s.until ?? []), ...(s.then ?? [])]).filter((p) => p.closeReason);
  assert.ok(preds.length >= 2);
  for (const p of preds) {
    assert.ok(WRITTEN[p.kind], `${p.kind}: no known written close reason; add one to WRITTEN`);
    assert.equal(beadMatches(b(p.kind, 'closed', { close_reason: WRITTEN[p.kind] }), p), true, `${p.kind} closed "${WRITTEN[p.kind]}" must satisfy ${JSON.stringify(p)}`);
  }
});

test('the triage /exit waits only on what holds before the exit; the closed, published state is its `then`', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  const exit = steps.find((s) => s.session === 'triage' && s.send === '/exit');
  // a crewmate that finished without closing its bead: the Signal is still in progress, the Chart and Survey are Drafts
  const waiting = [b('signal', 'in_progress'), b('chart', 'deferred'), b('survey', 'deferred')];
  assert.equal(beadsHold(waiting, exit.when), true);
  assert.equal(beadsHold(waiting, exit.then), false);
  const after = [b('signal', 'closed', { close_reason: 'charted: todo-abc' }), b('chart', 'open'), b('survey', 'open')];
  assert.equal(beadsHold(after, exit.then), true);
});

// The 11th reference run's order: the crewmate's turn ended, mugicrew's auto-exit typed /exit and
// the session went, and only then did the bead state in `when` come true.
const exitIo = (o = {}) => {
  const log = [];
  return {
    log,
    io: {
      whenHolds: async () => { log.push('when'); },
      alive: () => true,
      turn: () => true,
      waitTurnOrGone: async () => { log.push('wait'); return 'turn'; },
      send: () => { log.push('send'); },
      ...o,
    },
  };
};

test('an /exit step whose session auto-exited before when held completes without a turn or a send', async () => {
  const { io, log } = exitIo({ alive: () => false, turn: () => { throw new Error('no turn read of a gone session'); } });
  assert.equal(await exitSession(io), 'gone');
  assert.deepEqual(log, ['when']);
});

test('an /exit step on a live session at its turn sends /exit', async () => {
  const { io, log } = exitIo();
  assert.equal(await exitSession(io), 'sent');
  assert.deepEqual(log, ['when', 'send']);
});

test('an /exit step on a live session mid-turn waits for the turn, then sends', async () => {
  const { io, log } = exitIo({ turn: () => false });
  assert.equal(await exitSession(io), 'sent');
  assert.deepEqual(log, ['when', 'wait', 'send']);
});

test('an /exit step whose session auto-exits while it waits for the turn sends nothing', async () => {
  const { io, log } = exitIo({ turn: () => false, waitTurnOrGone: async () => { log.push('wait'); return 'gone'; } });
  assert.equal(await exitSession(io), 'gone');
  assert.deepEqual(log, ['when', 'wait']);
});

test('an /exit step whose session auto-exits between the turn check and the send is done', async () => {
  let reads = 0;
  const { io, log } = exitIo({ alive: () => ++reads === 1 });
  assert.equal(await exitSession(io), 'gone');
  assert.deepEqual(log, ['when']);
});

test('an /exit step for an already-ended session does not wait on that session\'s screen', () => {
  const src = readFileSync(new URL('../recording-kit/reference-run.mjs', import.meta.url), 'utf8');
  assert.match(src, /step\.session && step\.send === '\/exit'\) \{\s*\/\/ a \/exit step never waits for the screen first/);
});

test('a session step ends with its own bead closed, found by the tmux name mugicrew gives it', () => {
  const beads = [b('grilling', 'closed', { id: 'todo-a.1' }), b('grilling', 'open', { id: 'todo-b:2' })];
  assert.equal(sessionBead(beads, 'todo-a_1').id, 'todo-a.1');
  assert.equal(sessionBeadClosed(beads, 'todo-a_1'), true);
  assert.equal(sessionBeadClosed(beads, 'todo-b_2'), false);
  assert.equal(sessionBeadClosed(beads, 'nobody'), false);
});

// A HITL bead (signal, survey, grilling, prototype, approval) only closes when a human launches
// its session. A stretch that waits for one to close needs an earlier session step for it, and
// that step needs a TUI step before it to launch it. The loop never runs a HITL bead.
const HITL_SESSION = { signal: 'triage', survey: 'survey', grilling: 'grilling', prototype: 'prototype', approval: 'approval' };

export function unlaunchedHitl(steps) {
  const problems = [];
  steps.forEach((s, i) => {
    if (!s.stretch) return;
    for (const p of s.until) {
      const need = HITL_SESSION[p.kind];
      const closes = need && (p.status === 'closed' || p.closeReason);
      if (!closes) continue;
      const at = steps.findIndex((x, k) => k < i && x.session === need);
      if (at < 0) problems.push(`${s.stretch}: waits for a ${p.kind} to close with no earlier ${need} session step`);
      else if (!steps.slice(0, at).some((x) => x.keys && !x.measure && x.keys.some((k) => k === 'Enter'))) problems.push(`${s.stretch}: no step launches the ${need} session`);
    }
  });
  return problems;
}

test('no stretch waits for a HITL bead to close without an earlier session step that launches it', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  assert.deepEqual(unlaunchedHitl(steps), []);
  // the 12th run's answers: the loop was expected to run the Survey
  const bad = steps.filter((s) => s.session !== 'survey' && s.say !== 'open the Survey')
    .map((s) => (s.stretch === 'research' ? { stretch: 'survey', until: [{ kind: 'survey', status: 'closed' }] } : s));
  assert.equal(unlaunchedHitl(bad).length, 1);
});

test('the answers file launches the Survey, answers it, and starts the loop only after it', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  const at = (f) => steps.findIndex(f);
  const survey = at((s) => s.session === 'survey');
  assert.ok(at((s) => s.say === 'open the Survey') < survey);
  assert.ok(survey < at((s) => s.say === 'start the loop'));
  assert.ok(at((s) => s.say === 'start the loop') < at((s) => s.session === 'grilling'));
  assert.ok(at((s) => s.session === 'grilling') < at((s) => s.session === 'prototype'));
  assert.ok(at((s) => s.session === 'prototype') < at((s) => s.stretch === 'research'));
  assert.ok(steps.some((s) => s.measure === 'chartCountsSurveyed'));
});

test('a Chart and its same-titled Survey each select only their own row, by bead id', () => {
  const beads = [
    { id: 'todo-7pz', labels: ['kind:chart'], status: 'open', title: 'A terminal to-do list in Go' },
    { id: 'todo-7pz.1', labels: ['kind:survey'], status: 'open', title: 'A terminal to-do list in Go' },
  ];
  const chartRow = '❯ todo-7pz    A terminal to-do list in Go';
  const surveyRow = '❯ todo-7pz.1  A terminal to-do list in Go';
  const chart = pickBead(beads, { kind: 'chart' });
  const survey = pickBead(beads, { kind: 'survey', status: 'open' });
  assert.equal(rowHasId(chartRow, chart.id), true);
  assert.equal(rowHasId(surveyRow, chart.id), false);
  assert.equal(rowHasId(surveyRow, survey.id), true);
  assert.equal(rowHasId(chartRow, survey.id), false);
});

test('selecting fails when several beads match the predicate', () => {
  const two = [b('chart', 'open', { id: 'a' }), b('chart', 'open', { id: 'b' })];
  assert.throws(() => pickBead(two, { kind: 'chart' }), /2 beads match/);
  assert.throws(() => pickBead(two, { kind: 'survey' }), /no bead matches/);
});

test('a ready predicate holds only once no blocks dependency is on a bead that is not closed', () => {
  const research = b('research', 'open', { id: 'r' });
  const proto = b('prototype', 'open', { id: 'p', dependencies: [{ issue_id: 'p', depends_on_id: 'r', type: 'blocks' }] });
  const q = { kind: 'prototype', status: 'open', ready: true };
  assert.equal(beadsHold([research, proto], q), false);
  assert.equal(beadsHold([{ ...research, status: 'closed' }, proto], q), true);
  // a parent-child edge does not block, and a Prototype nothing blocks is ready at once
  assert.equal(beadsHold([research, { ...proto, dependencies: [{ depends_on_id: 'r', type: 'parent-child' }] }], q), true);
  assert.equal(beadsHold([b('prototype', 'open', { id: 'p' })], q), true);
});

test('the answers file selects the Prototype only once it is ready, keeping the wait as Research AFK time', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  const step = steps.find((s) => s.say === 'try the Prototype');
  assert.equal(step.awaitReady.ready, true);
  assert.equal(step.afkStretch, 'research');
  assert.match(step.keys.join(' '), /"ready":true/);
});

test('a bead predicate can name one bead by its id', () => {
  assert.equal(beadMatches(b('grilling', 'open', { id: 'x-1' }), { id: 'x-1', kind: 'grilling' }), true);
  assert.equal(beadMatches(b('grilling', 'open', { id: 'x-1.2' }), { id: 'x-1' }), false);
});

const until = [{ kind: 'approval', status: 'open' }];
const dep = (id, on) => ({ issue_id: id, depends_on_id: on, type: 'blocks' });

test('a stretch is done once its until holds, and waits while nothing needs a human', () => {
  assert.deepEqual(stretchAction([b('research', 'open', { id: 'r' })], { until }), { action: 'wait' });
  assert.deepEqual(stretchAction([b('approval', 'open', { id: 'a' })], { until }), { action: 'done' });
});

test('a follow-up Grilling that appears during a stretch is answered, a handled one is not again', () => {
  const g = b('grilling', 'open', { id: 'g2', title: 'How the to-do app is tested' });
  assert.deepEqual(stretchAction([g], { until, grillings: { max: 2 } }), { action: 'grilling', bead: g });
  assert.deepEqual(stretchAction([g], { until, grillings: { max: 2 }, handled: ['g2'] }), { action: 'wait' });
  // a blocked Grilling is in no TUI list yet: wait for it
  const blocker = b('research', 'open', { id: 'r' });
  assert.deepEqual(stretchAction([blocker, { ...g, dependencies: [dep('g2', 'r')] }], { until, grillings: { max: 2 } }), { action: 'wait' });
});

test('past the follow-up Grilling cap the stretch fails naming the bead', () => {
  const g = b('grilling', 'open', { id: 'g4', title: 'Another one' });
  const r = stretchAction([g], { until, grillings: { max: 1 }, handled: ['g3'] });
  assert.equal(r.action, 'fail');
  assert.match(r.message, /g4/);
  assert.match(r.message, /1/);
  // a stretch with no Grilling config answers none
  assert.equal(stretchAction([g], { until }).action, 'fail');
});

test('an open, ready HITL bead the stretch has no step for fails at once with its id and kind', () => {
  const r = stretchAction([b('survey', 'open', { id: 's9' })], { until, grillings: { max: 2 } });
  assert.equal(r.action, 'fail');
  assert.match(r.message, /s9/);
  assert.match(r.message, /survey/);
  // the same bead blocked, or already in progress, is not for the kit yet
  assert.equal(stretchAction([b('survey', 'in_progress', { id: 's9' })], { until }).action, 'wait');
});

test('the answers file lets the research and builds stretches answer a follow-up Grilling', () => {
  const { steps } = JSON.parse(readFileSync(new URL('../recording-kit/answers.json', import.meta.url), 'utf8'));
  for (const name of ['research', 'builds']) {
    const s = steps.find((x) => x.stretch === name);
    assert.ok(s.followUpGrillings.max > 0 && s.followUpGrillings.reply && s.followUpGrillings.maxRounds > 0, name);
  }
});

import { mergeSnapshotFigures } from '../recording-kit/figures-merge.mjs';

test("remaking the snapshots leaves the reference run's figures unchanged", () => {
  const ref = { sessionMugicrew: '0.8.0', chartCountsSurveyed: 'fog 1 · HITL 2 · AFK 1', claudeCode: '2.1.345', go: '1.26', afkSeconds: { builds: 897 }, chartCounts: 'fog 0 · HITL 1 · AFK 0', planUsage: '6' };
  const merged = mergeSnapshotFigures({ mugicrew: '0.7.0', ...ref }, { version: '0.9.0', measured: {} });
  assert.deepEqual({ ...merged, mugicrew: undefined }, { ...ref, mugicrew: undefined });
  assert.equal(merged.mugicrew, '0.9.0');
  assert.equal(merged.sessionMugicrew, '0.8.0');
});

test("a seeded measure may not take a key the reference run wrote", () => {
  assert.throws(() => mergeSnapshotFigures({ chartCountsSurveyed: 'fog 1' }, { version: '1', measured: { chartCountsSurveyed: 'fog 0' } }), /already in figures\.json/);
  assert.equal(mergeSnapshotFigures({}, { version: '1', measured: { x: 'y' } }).x, 'y');
});

test('no write to the capture folder happens inside the reference run\'s try block', () => {
  const src = readFileSync(new URL('../recording-kit/reference-run.mjs', import.meta.url), 'utf8');
  const start = src.indexOf('\nlet failure;');
  const end = src.indexOf('\nif (failure) throw failure;');
  const inside = src.slice(start, end);
  assert.doesNotMatch(inside, /\bOUT\b/);
  const after = src.slice(end);
  assert.match(after, /todo-app\.ansi/);
  assert.match(after, /critique\.txt/);
});
