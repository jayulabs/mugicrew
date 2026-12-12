import { readFileSync, existsSync, statSync } from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import test from 'node:test';
import assert from 'node:assert/strict';
import { SESSION_KIND, TURNS, HEADLESS, planFor, askFor, EXTRA_ASK, finishesAndWaits, CLOSING_BANNER } from '../recording-kit/stub-claude/behaviours.mjs';

const kit = path.resolve(import.meta.dirname, '../recording-kit');
const answers = JSON.parse(readFileSync(path.join(kit, 'answers.json'), 'utf8'));

test('every session step in answers.json has a stub behaviour for its session kind', () => {
  const missing = [];
  for (const s of answers.steps.filter((x) => x.session)) {
    const kind = SESSION_KIND[s.session];
    if (!kind) missing.push(`${s.session}: no session kind in SESSION_KIND`);
    else if (s.send !== '/exit' && !TURNS[kind]?.final) missing.push(`${s.session} (${kind}): no final turn`);
  }
  assert.deepEqual(missing, []);
});

test('each kind asks its own rounds before it records, and only the last turn closes its bead', () => {
  for (const [kind, t] of Object.entries(TURNS)) {
    assert.ok(t.asks.length >= 1 && t.final.run, kind);
    for (let i = 0; i < t.asks.length; i++) assert.equal(askFor(kind, i), t.asks[i]);
    assert.equal(askFor(kind, t.asks.length), EXTRA_ASK, `${kind}: a round past its own is the extra ask`);
  }
  assert.equal(TURNS.survey.asks.length, 2, 'the Survey proposes, then asks to file');
  assert.equal(TURNS.grilling.asks.length, 2, 'the Grilling asks a second round before it records');
});

test('a dry run\'s plan is replayable from its seed, and the seeds cover forms, text and a second round', () => {
  assert.deepEqual(planFor('prototype', '42', 'todo-p1'), planFor('prototype', '42', 'todo-p1'));
  const plans = Array.from({ length: 200 }, (_, n) => planFor('prototype', String(n), 'todo-p1'));
  const shapes = new Set(plans.flat());
  assert.deepEqual([...shapes].sort(), ['form', 'text']);
  assert.ok(plans.some((p) => p.length === TURNS.prototype.asks.length), 'a seed with no extra round');
  assert.ok(plans.some((p) => p.length === TURNS.prototype.asks.length + 1), 'a seed with a second round');
  assert.ok(plans.some((p) => p.join() === 'form,text') && plans.some((p) => p.join() === 'text,form'), 'both mixes');
  assert.ok(plans.every((p) => p.length >= TURNS.prototype.asks.length));
});

test('every AFK stretch and kind the loop runs headless has a stub behaviour', () => {
  // the kinds whose sessions the loop runs between the human's steps in the reference run
  for (const kind of ['chart', 'research', 'spec', 'build', 'critique', 'review', 'approval']) assert.equal(typeof HEADLESS[kind], 'function', kind);
});

test('the stub claude reports the Claude Code version the fixtures were captured from', () => {
  const claude = path.join(kit, 'stub-claude/claude');
  // run through bash: the hermetic Nix sandbox has no /usr/bin/env for the shebang
  assert.ok(statSync(claude).mode & 0o100, 'stub-claude/claude is executable');
  assert.match(execFileSync('bash', [claude, '--version'], { encoding: 'utf8' }), /^2\.1\.345 /);
});

test('the recording image copies the stub and its fixtures, and the dry run is wired', () => {
  const containerfile = readFileSync(path.join(kit, 'Containerfile'), 'utf8');
  assert.match(containerfile, /^COPY .*\bstub-claude \/kit\/stub-claude$/m);
  for (const f of ['triage-idle.json', 'triage-busy.json', 'trust-prompt-claude-2.1.345.ansi']) assert.ok(existsSync(path.join(kit, 'stub-claude/fixtures', f)), f);
  assert.match(readFileSync(path.join(kit, 'inside.sh'), 'utf8'), /reference-run\.mjs --dry-run --out \/out\/dry-run\//);
  const ref = readFileSync(path.join(kit, 'reference.sh'), 'utf8');
  assert.match(ref, /--skip-dry-run/);
  assert.match(ref, /reference --dry-run/);
  assert.match(ref, /-v "\$KIT\/failed-run:\/out\/failed-run:Z"/, 'the paid run mounts failed-run beside capture and figures');
  assert.match(ref, /KIT_FAILED_HOST="\$KIT\/dry-run\/failed-run"/, 'the dry run keeps its failed-run in its scratch folder');
  assert.match(ref, /-e KIT_FAILED_HOST="\$KIT\/failed-run"/, 'the paid run names its failed-run host path');
  assert.match(readFileSync(path.join(kit, '.gitignore'), 'utf8'), /^failed-run\/$/m);
  assert.match(readFileSync(path.join(kit, 'inside.sh'), 'utf8'), /--failed \/out\/failed-run/);
});

test('the stub asks through a form and in plain text, and the dry run prints and replays its seed', () => {
  const stub = readFileSync(path.join(kit, 'stub-claude/stub.mjs'), 'utf8');
  assert.match(stub, /enter to select · ↑\/↓ to navigate/);
  assert.match(stub, /plan\[i\] === 'form'/);
  assert.match(stub, /stub seed/);
  const ref = readFileSync(path.join(kit, 'reference-run.mjs'), 'utf8');
  assert.match(ref, /--seed/);
  assert.match(ref, /STUB_CLAUDE_SEED/);
});

test('the stub Prototype files a follow-up Grilling, and the stub answers it to a close', () => {
  assert.match(TURNS.prototype.final.run.toString(), /grilling/, 'the Prototype final turn files a Grilling');
  const g = answers.steps.find((x) => x.stretch === 'research').followUpGrillings;
  assert.ok(g.reply && g.maxRounds > 0);
  assert.equal(TURNS.grilling.final.exit, true, 'the last answer closes a follow-up Grilling');
});

test('by seed the stub triage finishes without closing its bead, printing the banner and waiting for /exit', () => {
  const ids = Array.from({ length: 200 }, (_, n) => finishesAndWaits('signal', String(n), 'todo-s1'));
  assert.ok(ids.includes(true) && ids.includes(false), 'both paths are drawn by seed');
  assert.equal(finishesAndWaits('signal', '7', 'todo-s1'), finishesAndWaits('signal', '7', 'todo-s1'), 'replayable from the seed');
  assert.equal(finishesAndWaits('grilling', '7', 'todo-g1'), false, 'only the Signal session is drawn');
  assert.match(CLOSING_BANNER.join('\n'), /The work for this session is finished\./);
  const stub = readFileSync(path.join(kit, 'stub-claude/stub.mjs'), 'utf8');
  assert.match(stub, /finishesAndWaits\(/);
});
