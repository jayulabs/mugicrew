import test from 'node:test';
import assert from 'node:assert/strict';
import { calloutsFor, figureByName, stepperSteps, titleFor } from './manifest.mjs';

const manifest = {
  figures: [
    { name: 'a', file: 'a.ansi' },
    { name: 'r3', file: 'r3.ansi', stepper: 'row', step: 3, label: 'Closed', caption: 'gone' },
    { name: 'r1', file: 'r1.ansi', stepper: 'row', step: 1, label: 'Actionable', caption: 'waits' },
  ],
};

test('a figure is found by its manifest name, and an unknown name names the known ones', () => {
  assert.equal(figureByName(manifest, 'a').file, 'a.ansi');
  assert.throws(() => figureByName(manifest, 'zz'), /unknown figure "zz"; known: a, r1, r3/);
});

test('a stepper collects its steps in step order', () => {
  assert.deepEqual(stepperSteps(manifest, 'row').map((s) => s.label), ['Actionable', 'Closed']);
  assert.throws(() => stepperSteps(manifest, 'nope'), /unknown stepper "nope"; known: row/);
});

test('the title bar reads mugicrew <version> from the kit, never a default', () => {
  assert.equal(titleFor({ mugicrew: '0.8.0' }), 'mugicrew 0.8.0');
  assert.throws(() => titleFor({}), /no mugicrew version/);
});

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { sessionTitleFor } from './manifest.mjs';
import { readFigure } from './measured.mjs';

test('a session still titles itself with both versions the kit measured', () => {
  assert.equal(sessionTitleFor({ mugicrew: '0.9.0', sessionMugicrew: '0.8.0', claudeCode: '2.1.345' }), 'mugicrew 0.8.0 · Claude Code 2.1.345');
  assert.throws(() => sessionTitleFor({ sessionMugicrew: '0.8.0' }), /no Claude Code version/);
});

const SITE = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const stills = JSON.parse(fs.readFileSync(path.join(SITE, 'recording-kit', 'stills.json'), 'utf8')).stills;

test('every session still has a committed file and a caption, and its stepper runs 1..n', () => {
  const steppers = new Map();
  for (const s of stills) {
    assert.ok(fs.existsSync(path.join(SITE, 'static', 'snapshots', s.file)), `${s.name}: no ${s.file}`);
    assert.ok(s.caption, `${s.name}: no caption`);
    if (s.stepper) steppers.set(s.stepper, [...(steppers.get(s.stepper) ?? []), s.step].sort());
  }
  for (const [name, steps] of steppers) assert.deepEqual(steps, steps.map((_, i) => i + 1), `${name}: steps ${steps}`);
});

test('the elapsed time is derived from the reference run, never hard-coded', () => {
  assert.equal(readFigure({ afkSeconds: { a: 600, b: 330 } }, 'elapsed'), 'about 16 minutes');
  assert.equal(readFigure({ afkSeconds: { a: 4000 } }, 'elapsed'), 'about 1 hour 7 minutes');
});

test('a figure\'s callouts come from its manifest entry, by row, and a bad row fails loudly', () => {
  const m = { figures: [{ name: 'a', file: 'a.ansi', callouts: [{ row: 4, label: 'Actionable' }] }, { name: 'b', file: 'b.ansi' }] };
  assert.deepEqual(calloutsFor(m, 'a'), [{ row: 4, label: 'Actionable' }]);
  assert.deepEqual(calloutsFor(m, 'b'), []);
  const bad = { figures: [{ name: 'c', file: 'c.ansi', callouts: [{ row: 30, label: 'X' }] }] };
  assert.throws(() => calloutsFor(bad, 'c'), /callout row 30/);
});
