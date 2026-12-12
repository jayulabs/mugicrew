import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { stripAnsi } from '../src/figures/ansi.mjs';
import { noiseErrors, scrubFrame, dedupeFrames, openingPrompt, promptGone, loadSession, writeFailedRun, waitedLastFrame } from '../recording-kit/session.mjs';
import { scan } from './denylist.mjs';

const site = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const kit = path.join(site, 'recording-kit');
const stills = JSON.parse(fs.readFileSync(path.join(kit, 'stills.json'), 'utf8'));

test('every session still names a committed frame that lies after its session\'s opening prompt', () => {
  assert.ok(stills.stills.length > 0);
  for (const s of stills.stills) {
    const frames = loadSession(path.join(kit, 'capture', s.session));
    assert.ok(s.frame >= 0 && s.frame < frames.length, `${s.name}: frame ${s.frame} exists in ${s.session}`);
    const opening = openingPrompt(frames[0]);
    assert.ok(opening, `${s.session} opens with a prompt`);
    assert.ok(promptGone(frames[s.frame], opening), `${s.name}: frame ${s.frame} still shows the opening prompt`);
  }
});

test('promptGone is false while the opening prompt is on screen and true once it has scrolled off', () => {
  const open = '\x1b[1m ▐▛███▛█   Claude Code v1\x1b[0m\n\n❯ You are Nami, a crewmate.\n  Ask one question.\n';
  const later = '● Where does it live?\n\n❯ Option 1\n';
  const opening = openingPrompt(open);
  assert.deepEqual(opening, ['You are Nami, a crewmate.', 'Ask one question.']);
  assert.equal(promptGone(open, opening), false);
  assert.equal(promptGone(later, opening), true);
});

test('a session whose first frame starts mid-prompt is judged by the prose still on screen', () => {
  const first = [
    '  the human, then record the decision on the Chart and stop.',
    '  Print the finished banner when your work is done.',
    '',
    '✻ Churning…',
    '────────────────────────────────────────',
    '❯ ',
    '────────────────────────────────────────',
    '  ⏵⏵ auto mode on (shift+tab to cycle)',
  ].join('\n');
  const opening = openingPrompt(first);
  assert.equal(opening.length, 2);
  assert.equal(promptGone(first, opening), false);
  assert.equal(promptGone('  Print the finished banner when your work is done.\n❯ ', opening), false);
  assert.equal(promptGone('● Where does it live?\n────\n❯ ', opening), true);
});

test('the shell status line under the input box is chrome, so only the prompt prose must scroll off', () => {
  const box = ['────────────────────────────────────────', '❯ ', '────────────────────────────────────────', '  wt git:(effort/mc-x.1)'];
  const first = ['  Record the decision on the Chart and stop.', '', ...box].join('\n');
  const opening = openingPrompt(first);
  assert.deepEqual(opening, ['Record the decision on the Chart and stop.']);
  assert.equal(promptGone(first, opening), false);
  assert.equal(promptGone(['● Where does it live?', ...box].join('\n'), opening), true);
});

test('scrub removes the plan name, host paths and the personal status line, and nothing else', () => {
  const HOME = '/home/' + 'sleepy' + 'sort';
  const raw = [
    ' ▐▛███▛█   Claude Code v2.1.341',
    '▝▜██████▀  Opus 5.5 · Claude Ultra',
    ' ▝▝   ▝▝   ' + HOME + '/src/x',
    '❯ keep this line, it mentions /tmp/demo',
    '  demo git:(master) [ctx:9%]',
    '  ⏵⏵ auto mode on (shift+tab to cycle)',
    '/tmp/nix-shell.q3L1cH/mugicrew-wt-1/wt/demo',
  ].join('\n');
  const out = scrubFrame(raw, { home: HOME });
  assert.doesNotMatch(out, /Ultra|sleepy|nix-shell|ctx:|auto mode/);
  assert.match(out, /Opus 5\.5$/m);
  assert.match(out, /keep this line, it mentions \/tmp\/demo/);
  assert.equal(out.split('\n').length, raw.split('\n').length, 'line count is kept');
});

test('scrub blanks a Tip line and drops the header Release notice, keeping the shape', () => {
  const tip = '\x1b[38;2;153;153;153m  ⎿ \u00a0Tip: Share Claude Code and earn \x1b[38;2;215;119;87m$10\x1b[39m';
  const hdr = ' \x1b[1mmugicrew\x1b[0m' + ' '.repeat(40) + '\x1b[38;5;114m1 HITL\x1b[38;5;240m · 0 AFK · \x1b[38;5;203m↑ v0.9.0\x1b[38;5;240m · \x1b[38;5;114mloop on\x1b[39m';
  const raw = ['● done', tip, hdr].join('\n');
  const out = scrubFrame(raw).split('\n');
  assert.equal(out.length, 3);
  assert.equal(out[1], '');
  assert.equal(out[0], '● done');
  assert.doesNotMatch(out[2], /↑|v0\.9/);
  assert.equal(stripAnsi(out[2]).length, stripAnsi(hdr).length, 'columns kept');
  assert.match(stripAnsi(out[2]), /0 AFK · loop on$/);
  assert.equal(noiseErrors(kit + '/capture').length, 0);
});

test('dedupeFrames keeps only frames that differ from the one before', () => {
  assert.deepEqual(dedupeFrames(['a', 'a', 'b', 'b', 'a']), ['a', 'b', 'a']);
});

const HOME = '/home/' + 'sleepy' + 'sort';
test('committed frames hold no plan name or host path, and the denylist scan reaches them', () => {
  const sessions = fs.readdirSync(path.join(kit, 'capture'), { withFileTypes: true }).filter((d) => d.isDirectory());
  assert.ok(sessions.length > 0, 'a capture is committed');
  for (const d of sessions) {
    for (const f of loadSession(path.join(kit, 'capture', d.name))) {
      const t = stripAnsi(f);
      assert.doesNotMatch(t, /Claude (Ultra|Max|Pro|Team|Enterprise)/, 'plan name');
      assert.doesNotMatch(t, /\/home\/(?!tester)|\/nix\/store|\/tmp\/nix-shell|ctx:\d+%/, 'host detail');
    }
  }
  // the scan walks the capture directory: a planted frame there is a hit
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'deny-'));
  fs.mkdirSync(path.join(tmp, 'recording-kit', 'capture', 's'), { recursive: true });
  fs.writeFileSync(path.join(tmp, 'recording-kit', 'capture', 's', '0000.ansi'), 'ctx ' + HOME + '/x');
  assert.ok(scan(tmp).length > 0);
  assert.deepEqual(scan(path.join(kit, 'capture')), []);
  // a clean tree that lives under a denylisted directory name is clean: only the relative path counts
  const dirty = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'deny-')), 'sleepy' + 'sort', 'checkout');
  fs.mkdirSync(dirty, { recursive: true });
  fs.writeFileSync(path.join(dirty, 'a.ansi'), 'clean frame');
  assert.deepEqual(scan(dirty), []);
});

test('the answers file and the stills manifest are well formed', () => {
  const answers = JSON.parse(fs.readFileSync(path.join(kit, 'answers.json'), 'utf8'));
  for (const s of answers.steps) {
    const kinds = ['keys', 'session', 'stretch'].filter((k) => k in s);
    assert.ok(kinds.length >= 1, `a step does something: ${JSON.stringify(s).slice(0, 60)}`);
    if (s.session) assert.ok(s.send === '/exit' ? s.when : s.maxRounds > 0, `session step ${s.session} is a /exit after bead state, or one the responder answers up to a round cap`);
    if (s.stretch) assert.ok(s.until && s.timeoutMin, `stretch ${s.stretch} has an end and a timeout`);
  }
  assert.equal(new Set(stills.stills.map((s) => s.file)).size, stills.stills.length, 'still files are unique');
});

test('a failed run writes every session\'s scrubbed distinct frames, the last frames, the figures and the error', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'failed-'));
  const scrub = (t) => scrubFrame(t, { home: '/home/maint', work: '/tmp/todo-work' });
  const frames = new Map([
    ['kit', ['a Opus 5.5 · Claude Max', 'a Opus 5.5 · Claude Max', 'b /home/maint/x']],
    ['triage', ['t1', 't2 /tmp/todo-work/f']],
  ]);
  const args = { frames, tui: 'last /home/maint', waited: 'stuck · Claude Pro', figures: { go: '1.25' }, message: 'timed out /home/maint', beads: '[{"t":"/home/maint"}]' };
  writeFailedRun(dir, args, scrub);
  assert.deepEqual(loadSession(path.join(dir, 'kit')), ['a Opus 5.5', 'b /home/tester/x']);
  assert.deepEqual(loadSession(path.join(dir, 'triage')), ['t1', 't2 /home/tester/todo/f']);
  assert.equal(fs.readFileSync(path.join(dir, 'tui-last.ansi'), 'utf8'), 'last /home/tester');
  assert.equal(fs.readFileSync(path.join(dir, 'waited-last.ansi'), 'utf8'), 'stuck');
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(dir, 'figures.partial.json'), 'utf8')), { go: '1.25' });
  assert.equal(fs.readFileSync(path.join(dir, 'error.txt'), 'utf8').trim(), 'timed out /home/tester');
  assert.equal(fs.readFileSync(path.join(dir, 'beads.json'), 'utf8'), '[{"t":"/home/tester"}]');
  // a second failure replaces the first; no waited session, no waited-last.ansi
  writeFailedRun(dir, { frames: new Map([['other', ['z']]]), tui: 't', figures: {}, message: 'm' }, scrub);
  assert.deepEqual(fs.readdirSync(dir).sort(), ['beads.json', 'error.txt', 'figures.partial.json', 'other', 'tui-last.ansi']);
});

test('writeFailedRun empties the folder without removing it, as a bind-mounted folder cannot be rmdir-ed', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'failed-run-mount-'));
  fs.writeFileSync(path.join(dir, 'old.txt'), 'old');
  fs.mkdirSync(path.join(dir, 'oldsession'));
  fs.writeFileSync(path.join(dir, 'oldsession', '0001.ansi'), 'old');
  const inode = fs.statSync(dir).ino;
  const rm = fs.rmSync;
  const refuse = (p, ...rest) => {
    if (path.resolve(String(p)) === path.resolve(dir)) throw Object.assign(new Error('EBUSY: resource busy or locked'), { code: 'EBUSY' });
    return rm(p, ...rest);
  };
  fs.rmSync = refuse;
  try {
    writeFailedRun(dir, { frames: new Map(), tui: 't', figures: {}, message: 'm' }, (s) => s);
  } finally {
    fs.rmSync = rm;
  }
  assert.equal(fs.statSync(dir).ino, inode);
  assert.deepEqual(fs.readdirSync(dir).sort(), ['beads.json', 'error.txt', 'figures.partial.json', 'tui-last.ansi']);
});

test('waitedLastFrame prefers a live capture, falls back to the last sampled frame, else undefined', () => {
  const frames = new Map([['triage', ['t1', 't2']]]);
  assert.equal(waitedLastFrame('triage', true, () => 'live', frames), 'live');
  assert.equal(waitedLastFrame('triage', false, () => { throw new Error('no capture of an ended session'); }, frames), 't2');
  assert.equal(waitedLastFrame('gone', false, () => 'x', frames), undefined);
  assert.equal(waitedLastFrame(undefined, false, () => 'x', frames), undefined);
});
