#!/usr/bin/env node
// The dry run's stand-in for `claude` (see ./claude). It is not a model: it draws Claude Code
// 2.1.345's screens from captured fixtures and makes the bd and git writes of a crewmate of the
// session's kind (behaviours.mjs). The session's bead comes from mugicrew's launch (`--name <id>`).
//   interactive (a HITL session in tmux): the folder-trust menu, a busy turn, then an idle turn with
//     dim ghost text, again after each answer the kit types; it ends as mugicrew's auto-exit does.
//   headless (-p, run by the loop): does the kind's writes and prints claude's JSON result.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { HEADLESS, TURNS, planFor, askFor, finishesAndWaits, CLOSING_BANNER, idleFoot } from './behaviours.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const fixture = (n) => fs.readFileSync(path.join(HERE, 'fixtures', n), 'utf8');
const argv = process.argv.slice(2);
const opt = (k) => (argv.includes(k) ? argv[argv.indexOf(k) + 1] : undefined);

if (argv.includes('--version') || argv.includes('-v')) { console.log('2.1.345 (Claude Code)'); process.exit(0); }

const id = opt('--name');
const cwd = process.cwd();
const x = (cmd, a) => execFileSync(cmd, a, { cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'] }).trim();
const io = {
  id, cwd,
  bd: (...a) => x('bd', a),
  mc: (...a) => x('mugicrew', a),
  git: (...a) => x('git', a),
  json: (...a) => JSON.parse(x('bd', [...a, '--json'])),
  bead: () => [].concat(JSON.parse(x('bd', ['show', id, '--json'])))[0],
};
const kindOf = () => (io.bead().labels ?? []).find((l) => l.startsWith('kind:'))?.slice(5);

if (argv.includes('-p') || argv.includes('--print')) {
  const kind = kindOf();
  const run = HEADLESS[kind];
  if (!run) { console.error(`stub claude: no headless behaviour for kind:${kind}`); process.exit(1); }
  const result = run(io);
  console.log(JSON.stringify({ type: 'result', subtype: 'success', is_error: false, result, session_id: opt('--session-id') ?? '', total_cost_usd: 0, duration_api_ms: 0 }));
  process.exit(0);
}

// ---- interactive ------------------------------------------------------------------------------
const cols = () => process.stdout.columns || 120;
const rows = () => process.stdout.rows || 30;
// A fixture line with its rule runs cut or padded to the pane's width.
const fit = (l) => l.replace(/─{20,}/, (m) => '─'.repeat(Math.max(20, m.length + cols() - 120)));
const tail = (name, n) => JSON.parse(fixture(name)).slice(-n).map(fit);
const idleTail = tail('triage-idle.json', 6); // done line, blank, rule, input, rule, status
const busyTail = tail('triage-busy.json', 6); // spinner, effort, rule, input, rule, status
const INPUT = /^(\x1b\[39m)❯.*$/;
// Claude Code's right-aligned update notice, which a real run shows between the done line and the input box.
const NOTICE = `${' '.repeat(Math.max(0, cols() - 38))}\x1b[32m✔ Update installed · /restart to apply\x1b[39m`;
const withInput = (lines, text) => lines.map((l) => (INPUT.test(l) ? l.replace(INPUT, `$1❯ ${text}`) : l));
const clock = () => new Date().toLocaleTimeString('en-US', { hour: 'numeric', minute: '2-digit' });

const transcript = [];
let turns = 0;
let typed = '';
let state = 'trust'; // trust | busy | idle | form
let cursor = 0; // trust menu: 0 = "No, exit", 1 = "Yes"
const out = process.stdout;

// A crewmate may ask a round through Claude Code's multi-tab question form, as the real Prototype one
// does (paid runs 19 and 21), or as a line of plain text at an empty input (paid run 22): the session's
// seeded plan (behaviours.mjs planFor) picks one per round. A form has one tab per question, then Submit.
const PROTOTYPE_FORMS = [
  [
    ['Input line', 'Where should the input line go?', ['Bottom (Recommended)', 'Top']],
    ['Done look', 'How should a done to-do look?', ['Struck through (Recommended)', 'Dimmed']],
    ['Delete', 'How is a to-do deleted?', ['Press d (Recommended)', 'Press x']],
    ['Blank/empty', 'What happens on a blank to-do?', ['Ignore it (Recommended)', 'Show a hint']],
  ],
  [
    ['Key aliases', 'Which keys also move the cursor?', ['j and k (Recommended)', 'Arrows only']],
    ['Scrolling', 'How does a long list scroll?', ['Follow the cursor (Recommended)', 'Page by page']],
  ],
];
const GENERIC_FORM = [['Choice', 'Which do you pick?', ['The usual way (Recommended)', 'Another way']]];
const formFor = (kind, i) => (kind === 'prototype' ? PROTOTYPE_FORMS[i % PROTOTYPE_FORMS.length] : GENERIC_FORM);
let QUESTIONS = GENERIC_FORM;
let asked = 0; // rounds asked so far
let answeredRounds = 0;
let plan = [];
let tab = 0; // the form's tab; QUESTIONS.length is Submit
let pick = 0; // the option under the ❯ cursor
const chosen = [];
function formLines() {
  const rule = `\x1b[38;5;246m${'─'.repeat(cols())}\x1b[39m`;
  const tabs = [...QUESTIONS.map(([n], i) => (i === tab ? `\x1b[7m ${i < chosen.length ? '☒' : '☐'} ${n} \x1b[27m` : ` ${i < chosen.length ? '☒' : '☐'} ${n} `)), tab === QUESTIONS.length ? '\x1b[7m ✔ Submit \x1b[27m' : ' ✔ Submit '];
  const [, q, opts] = tab < QUESTIONS.length ? QUESTIONS[tab] : [, 'Ready to submit your answers?', ['Submit answers', 'Cancel']];
  const list = opts.map((o, i) => (i === pick ? `\x1b[38;5;153m❯\x1b[39m \x1b[38;5;153m${i + 1}. ${o}\x1b[39m` : `  ${i + 1}. ${o}`));
  return [rule, ` ←  ${tabs.join(' ')} →`, '', `\x1b[1m${q}\x1b[22m`, '', ...list, rule, '  Chat about this', '', '\x1b[2menter to select · ↑/↓ to navigate · ←/→ to switch · esc to cancel\x1b[22m'];
}
// the form's keys (tmux sends Up/Down as ESC [ A/B); Enter on a tab picks and moves on, on Submit it submits
function onFormKey(s) {
  for (const k of s.match(/\x1b[\[O][ABCD]|[\s\S]/g) ?? []) {
    const n = tab < QUESTIONS.length ? QUESTIONS[tab][2].length : 2;
    if (/\x1b[\[O]B/.test(k)) pick = Math.min(n - 1, pick + 1);
    else if (/\x1b[\[O]A/.test(k)) pick = Math.max(0, pick - 1);
    else if (k === '\x03') process.exit(130);
    else if (k === '\r' || k === '\n') {
      if (tab < QUESTIONS.length) { chosen[tab] = QUESTIONS[tab][2][pick]; tab++; pick = 0; }
      else if (pick === 0) return onAnswer(`Form answers: ${QUESTIONS.map(([n], i) => `${n}: ${chosen[i]}`).join('; ')}`);
      else process.exit(1);
    }
  }
  draw();
}

function draw() {
  let lines;
  if (state === 'form') lines = [...transcript.slice(-Math.max(0, rows() - formLines().length)), ...formLines()];
  else if (state === 'trust') {
    lines = fixture('trust-prompt-claude-2.1.345.ansi').split('\n');
    // the menu as captured has the cursor on "No, exit"; moving it down swaps the two lines
    if (cursor === 1) lines = lines.map((l) => (l.includes('No,') ? '   No, exit' : /^\s*Yes, I trust/.test(l) ? ' \x1b[38;5;153m❯\x1b[39m Yes, I trust this folder' : l));
  } else {
    let foot = state === 'busy' ? withInput(busyTail, typed) : withInput(idleTail, typed).map((l, i) => (i === 0 ? l.replace(/Churned for \d+s/, `Churned for ${3 + turns}s`).replace(/done .*?(?=\x1b)/, `done ${clock()}`) : i === 1 ? NOTICE : l));
    if (state !== 'busy') foot = idleFoot(transcript, foot);
    const room = Math.max(0, rows() - foot.length);
    lines = [...transcript.slice(-room), ...foot];
    // the ghost text only shows over an empty input
    if (state === 'idle' && !typed) lines = lines.map((l) => (INPUT.test(l) ? `${l.replace(INPUT, '$1❯ ')}\x1b[2mAnswer the crewmate\x1b[0m` : l));
  }
  out.write(`\x1b[2J\x1b[H${lines.join('\n')}`);
}

const say = (...l) => transcript.push(...l.map((t) => `  ${t}`), '');
function finishTurn() { transcript.push(...idleTail.slice(0, 1).map((l) => l.replace(/Churned for \d+s/, `Churned for ${3 + turns}s`).replace(/done .*?(?=\x1b)/, `done ${clock()}`)), ''); }

// One round answered (a form submitted, or text typed): ask the next round, or after the last make the
// kind's writes and end as mugicrew's auto-exit does.
async function onAnswer(text) {
  state = 'busy'; typed = '';
  say(`❯ ${text}`);
  draw();
  await new Promise((r) => setTimeout(r, 1500));
  if (++answeredRounds < plan.length) return ask();
  const t = TURNS[kindOf()]?.final;
  let exit = false;
  try {
    if (t) {
      if (t.say) say(t.say);
      t.run?.(io);
      exit = t.exit ?? false;
      say(...CLOSING_BANNER);
      // finished without closing its bead: the banner, then it waits for the human's /exit (no auto-exit)
      if (finishesAndWaits(kindOf(), process.env.STUB_CLAUDE_SEED ?? '0', id)) exit = false;
    }
    else say('(dry-run stub: no scripted behaviour for this kind)');
  } catch (e) {
    say(`dry-run stub failed: ${e.message.split('\n')[0]}`);
    process.exitCode = 1;
  }
  turns++;
  finishTurn();
  state = 'idle'; draw();
  if (exit || process.exitCode) {
    // mugicrew's auto-exit: the session lingers on its idle screen, then ends cleanly
    // `exit: 'now'` is the Survey's: it ends before the kit's /exit step starts, as the real one does
    if (exit !== 'now') await new Promise((r) => setTimeout(r, 8000));
    process.exit(process.exitCode ?? 0);
  }
}

function onKey(buf) {
  const s = buf.toString();
  if (state === 'trust') {
    // tmux may deliver several keys in one chunk: Down, Enter
    for (const k of s.match(/\x1b\[[AB]|[\s\S]/g) ?? []) {
      if (k === '\x1b[B') cursor = 1;
      else if (k === '\x1b[A') cursor = 0;
      else if (k === '\r' || k === '\n') {
        if (cursor === 0) process.exit(1);
        start();
        return;
      }
    }
    return draw();
  }
  if (state === 'form') return onFormKey(s);
  if (state !== 'idle') return;
  for (const ch of s) {
    if (ch === '\r' || ch === '\n') {
      const text = typed.trim();
      if (!text) continue;
      if (text === '/exit') process.exit(0);
      onAnswer(text);
      return;
    } else if (ch === '\x7f') typed = typed.slice(0, -1);
    else if (ch === '\x03') process.exit(130);
    else if (ch >= ' ' || ch === '\t') typed += ch;
  }
  draw();
}

// A Prototype crewmate runs its program in a sibling pane (split-window, no -d, so the new pane
// becomes the session's active one), as luffy/prompts/pane.md tells it. Doing the same here lets
// the free dry run catch a kit that reads or types into the session's active pane.
function splitSidePane() {
  if (kindOf() !== 'prototype' || !process.env.TMUX_PANE) return;
  try { execFileSync('tmux', ['split-window', '-t', process.env.TMUX_PANE, '-h', 'echo prototype running; sleep 600'], { stdio: 'ignore' }); } catch {}
}

async function start() {
  state = 'busy'; draw();
  await new Promise((r) => setTimeout(r, 1500));
  say(`Working bead ${id} (dry-run stub).`);
  splitSidePane();
  // the seed is printed, so a failing dry run can be replayed: reference-run.mjs --dry-run --seed <n>
  const seed = process.env.STUB_CLAUDE_SEED ?? '0';
  plan = planFor(kindOf(), seed, id);
  say(`(stub seed ${seed}: ${plan.join(', ')})`);
  ask();
}

// Ask round `asked`: through a form, or as a line at an empty input, as the plan says.
function ask() {
  const kind = kindOf();
  const i = asked++;
  turns++;
  say(askFor(kind, i));
  if (plan[i] === 'form') { QUESTIONS = formFor(kind, i); tab = 0; pick = 0; chosen.length = 0; state = 'form'; return draw(); }
  finishTurn();
  state = 'idle'; draw();
}

process.stdin.setRawMode?.(true);
process.stdin.resume();
// bracketed paste, as the kit's `paste-buffer -p` sends: strip its markers
const strip = (b) => Buffer.from(b.toString().replace(/\x1b\[20[01]~/g, ''));
process.stdin.on('data', (b) => onKey(strip(b)));
// a dir already trusted by an earlier session of this run starts without the menu
const trusted = path.join(os.tmpdir(), 'stub-claude-trusted');
const seen = fs.existsSync(trusted) ? fs.readFileSync(trusted, 'utf8').split('\n') : [];
if (seen.includes(cwd)) start(); else { fs.appendFileSync(trusted, `${cwd}\n`); draw(); }
