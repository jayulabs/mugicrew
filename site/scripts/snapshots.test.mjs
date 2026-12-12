import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { stripAnsi } from '../src/figures/ansi.mjs';

const site = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const manifest = JSON.parse(fs.readFileSync(path.join(site, 'recording-kit', 'snapshots.json'), 'utf8'));
const out = (f) => path.join(site, 'static', 'snapshots', f.file);

test('every manifest figure has its committed ANSI output', () => {
  assert.ok(manifest.figures.length > 0);
  for (const f of manifest.figures) assert.ok(fs.existsSync(out(f)), `${f.name}: ${f.file} is committed`);
});

test('each output is 30 lines of at most 120 visible columns', () => {
  for (const f of manifest.figures) {
    const lines = stripAnsi(fs.readFileSync(out(f), 'utf8').replace(/\n$/, '')).split('\n');
    assert.equal(lines.length, 30, `${f.name} has 30 lines`);
    for (const l of lines) assert.ok([...l].length <= 120, `${f.name}: a line is wider than 120 columns`);
  }
});

test('the finished app\'s figure, named in the stills manifest, is 30 lines of at most 120 columns', () => {
  const { app } = JSON.parse(fs.readFileSync(path.join(site, 'recording-kit', 'stills.json'), 'utf8'));
  assert.ok(app?.file, 'stills.json names the app figure');
  const lines = stripAnsi(fs.readFileSync(path.join(site, 'static', 'snapshots', app.file), 'utf8').replace(/\n$/, '')).split('\n');
  assert.equal(lines.length, 30);
  for (const l of lines) assert.ok([...l].length <= 120, 'a line is wider than 120 columns');
});

test('the manifest is well formed: unique names and files, known stages, steppers numbered from 1', () => {
  const names = manifest.figures.map((f) => f.name);
  assert.equal(new Set(names).size, names.length, 'names are unique');
  assert.equal(new Set(manifest.figures.map((f) => f.file)).size, names.length, 'files are unique');
  for (const f of manifest.figures) assert.ok(manifest.stages.includes(f.stage), `${f.name}: stage ${f.stage} is known`);
  const steppers = Map.groupBy(manifest.figures.filter((f) => f.stepper), (f) => f.stepper);
  for (const [name, steps] of steppers) {
    assert.deepEqual(steps.map((s) => s.step).sort((a, b) => a - b), steps.map((_, i) => i + 1), `${name}: steps run 1..N`);
    for (const s of steps) assert.ok(s.label && s.caption, `${name} step ${s.step} has a label and a caption`);
  }
});

test('no figure carries a host path', () => {
  for (const f of manifest.figures) {
    const t = stripAnsi(fs.readFileSync(out(f), 'utf8'));
    assert.doesNotMatch(t, /\/home\/(?!tester)|\/nix\/store|\/tmp\/nix-shell/, `${f.name} leaks a host detail`);
  }
});

test('the Checkpoint rollup stepper walks the ten words from cut to landed, each its own stage', () => {
  const steps = manifest.figures.filter((f) => f.stepper === 'checkpoint-word').sort((a, b) => a.step - b.step);
  assert.deepEqual(steps.map((s) => s.label), ['cut', 'in build', 'review due', 'in review', 'fixing', 'in review · round 2', 'awaiting approval', 'approved', 'landing', 'landed']);
  assert.equal(new Set(steps.map((s) => s.stage)).size, 10);
});

test('each later-stage figure shows the word or section it teaches', () => {
  const text = (name) => stripAnsi(fs.readFileSync(out(manifest.figures.find((f) => f.name === name)), 'utf8'));
  assert.match(text('exec-in-build'), /BUILD/);
  assert.match(text('exec-fixing'), /CRITIQUE/);
  assert.match(text('exec-awaiting-approval-view'), /awaiting approval/);
  assert.match(text('exec-landing'), /LANDING/);
  assert.match(text('history-cp-land'), /CHECKPOINT/);
  assert.match(text('new-menu-retro'), /retrospective/i);
  assert.match(text('new-menu-jira'), /Jira/);
  assert.match(text('exec-merge-requests'), /Merge Requests \(1\)/);
});

test('every figure a Learn page cites is in the manifest, and sections 6–10 and G1–G3 cite no [snapshot: placeholder', () => {
  const learn = path.join(site, 'learn');
  const names = new Set(manifest.figures.map((f) => f.name));
  const steppers = new Set(manifest.figures.map((f) => f.stepper).filter(Boolean));
  const walk = (d) => fs.readdirSync(d, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(path.join(d, e.name)) : [path.join(d, e.name)]));
  for (const f of walk(learn).filter((p) => p.endsWith('.mdx'))) {
    const src = fs.readFileSync(f, 'utf8');
    for (const [, n] of src.matchAll(/<Fig name="([^"]+)"/g)) assert.ok(names.has(n), `${f}: unknown figure ${n}`);
    for (const [, n] of src.matchAll(/<StepperFig name="([^"]+)"/g)) assert.ok(steppers.has(n), `${f}: unknown stepper ${n}`);
    if (/tutorial\/(the-spec|review-and|approve-the-checkpoint|track-your)|going-further\//.test(f)) assert.doesNotMatch(src, /\[snapshot\b/, f);
  }
});

test('exec-landing annotates the section headings the tutorial names, each callout on its own heading row', () => {
  const fig = manifest.figures.find((f) => f.name === 'exec-landing');
  const lines = stripAnsi(fs.readFileSync(out(fig), 'utf8').replace(/\n$/, '')).split('\n');
  assert.deepEqual(fig.callouts.map((c) => c.label), ['Actionable', 'Live', 'Specs', 'Checkpoints', 'Initiatives', 'No Initiative']);
  for (const c of fig.callouts) assert.match(lines[c.row], new RegExp(`[▾▸] ${c.label} \\(`), `${c.label}: row ${c.row} is its heading`);
});
