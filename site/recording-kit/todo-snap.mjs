#!/usr/bin/env node
// Remakes the tutorial's TUI snapshots: for each stage in snapshots.json it seeds the to-do
// Workspace (todo-seed.sh), drives the real mugicrew binary in tmux at 120x30 and writes
// `tmux capture-pane -e -p` to static/snapshots/<file>. Also records `mugicrew --version`
// in src/figures/figures.json, which drives every title bar.
// Usage: todo-snap.mjs [--only <name>[,<name>…]] [--out <dir>] [--figures <file>]   (mugicrew, bd, dolt, tmux on PATH)
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { mergeSnapshotFigures } from './figures-merge.mjs';
import { scrubHostPaths } from './session.mjs';
import { stripAnsi } from '../src/figures/ansi.mjs';

const KIT = path.dirname(fileURLToPath(import.meta.url));
const SITE = path.join(KIT, '..');
const args = process.argv.slice(2);
const opt = (k) => (args.includes(k) ? args[args.indexOf(k) + 1] : undefined);
const only = opt('--only')?.split(',');
const OUT = opt('--out') ?? path.join(SITE, 'static', 'snapshots');
const FIGURES = opt('--figures') ?? path.join(SITE, 'src', 'figures', 'figures.json');
const WORK = process.env.KIT_WORKDIR ?? path.join(os.tmpdir(), 'todo');
const SOCK = 'kitcap';
const PUBLIC_HOME = '/home/tester'; // what a visitor's paths read as, whoever ran the kit
// The kit's Workspace is its own world: nothing of the maintainer's Bead Graph, actor or tmux leaks in.
for (const k of Object.keys(process.env)) {
  if (/^(BEADS_|MUGICREW_|TMUX|CLAUDE_|DOLT_REMOTE|OE_ROOT|DIRENV_)/.test(k)) delete process.env[k];
}
process.env.BEADS_ACTOR = 'tester@laptop';
process.env.TERM = 'tmux-256color';
const BIN_DIR = path.dirname(execFileSync('which', ['mugicrew'], { encoding: 'utf8' }).trim());
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const tmux = (...a) => spawnSync('tmux', ['-u', '-L', SOCK, ...a], { encoding: 'utf8' });

const manifest = JSON.parse(fs.readFileSync(path.join(KIT, 'snapshots.json'), 'utf8'));
const figures = manifest.figures.filter((f) => !only || only.includes(f.name));

// Host paths never ship: the home directory and the work directory read as a visitor's.
export function scrub(text, { home = os.homedir(), work = WORK, bin = BIN_DIR } = {}) {
  return scrubHostPaths(text.split(bin).join(`${PUBLIC_HOME}/.npm-global/bin`), { home, work, publicHome: PUBLIC_HOME });
}

const capture = () => tmux('capture-pane', '-e', '-p', '-t', 'kit').stdout;

// The pane's text once it stops changing (and has had a moment to draw).
async function settled(minMs = 800) {
  await sleep(minMs);
  let prev = capture();
  for (let i = 0; i < 40; i++) {
    await sleep(250);
    const cur = capture();
    if (cur === prev) return cur;
    prev = cur;
  }
  return prev;
}

function stopFakes() {
  const f = path.join(WORK, '.kit-pids');
  if (!fs.existsSync(f)) return;
  for (const line of fs.readFileSync(f, 'utf8').split('\n').filter(Boolean)) {
    if (line.startsWith('tmux:')) spawnSync('tmux', ['-S', line.slice(5), 'kill-server']);
    else try { process.kill(-Number(line)); } catch {} // its whole process group
  }
}

async function shoot(fig) {
  if (fig.run) {
    tmux('new-session', '-d', '-s', 'kit', '-x', '120', '-y', '30', '-c', WORK, 'bash --norc --noprofile');
    tmux('send-keys', '-t', 'kit', "PS1='$ '", 'Enter', 'clear', 'Enter');
    await sleep(500);
    tmux('send-keys', '-t', 'kit', fig.run, 'Enter');
    return settled(2500);
  }
  tmux('new-session', '-d', '-s', 'kit', '-x', '120', '-y', '30', '-c', WORK, 'mugicrew');
  await settled(1500);
  for (const k of fig.keys ?? []) {
    if (k.startsWith('type:')) {
      // one bracketed paste, as a real terminal delivers pasted text: typed key by key, the form drops keys
      spawnSync('tmux', ['-u', '-L', SOCK, 'load-buffer', '-b', 'kit', '-'], { input: k.slice(5) });
      tmux('paste-buffer', '-p', '-d', '-b', 'kit', '-t', 'kit');
    } else if (k.startsWith('wait:')) await sleep(Number(k.slice(5)));
    else tmux('send-keys', '-t', 'kit', k);
    await sleep(500);
  }
  return settled();
}

fs.mkdirSync(OUT, { recursive: true });
const version = execFileSync('mugicrew', ['--version'], { encoding: 'utf8' }).trim();
const byStage = Map.groupBy(figures, (f) => f.stage);
for (const stage of manifest.stages) {
  for (const fig of byStage.get(stage) ?? []) {
    fs.rmSync(WORK, { recursive: true, force: true, maxRetries: 5, retryDelay: 500 });
    execFileSync('bash', [path.join(KIT, 'todo-seed.sh'), WORK, stage], { stdio: ['ignore', 'ignore', 'inherit'] });
    try {
      const raw = await shoot(fig);
      fs.writeFileSync(path.join(OUT, fig.file), scrub(raw));
      console.log(`shot ${fig.name} (${stage})`);
    } finally {
      tmux('kill-server');
      stopFakes();
      spawnSync('tmux', ['-S', path.join(WORK, '.git', 'mugicrew', 'tmux.sock'), 'kill-server']);
    }
  }
}
// Measured figures: a value read off a screen (the Chart's counts line), kept in figures.json for the pages to cite.
const measured = {};
for (const m of manifest.measures ?? []) {
  if (only && !only.includes(m.name)) continue;
  fs.rmSync(WORK, { recursive: true, force: true, maxRetries: 5, retryDelay: 500 });
  execFileSync('bash', [path.join(KIT, 'todo-seed.sh'), WORK, m.stage], { stdio: ['ignore', 'ignore', 'inherit'] });
  try {
    const text = stripAnsi(await shoot(m));
    const hit = text.match(new RegExp(m.pattern));
    if (!hit) throw new Error(`measure ${m.name}: /${m.pattern}/ matched nothing on the screen`);
    measured[m.name] = hit[1];
    console.log(`measured ${m.name} = ${hit[1]}`);
  } finally {
    tmux('kill-server');
    stopFakes();
  }
}
fs.rmSync(WORK, { recursive: true, force: true, maxRetries: 5, retryDelay: 500 });
const known = fs.existsSync(FIGURES) ? JSON.parse(fs.readFileSync(FIGURES, 'utf8')) : {};
fs.writeFileSync(FIGURES, `${JSON.stringify(mergeSnapshotFigures(known, { version, measured }), null, 2)}\n`);
