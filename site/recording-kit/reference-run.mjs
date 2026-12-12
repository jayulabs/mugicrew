#!/usr/bin/env node
// The reference run (ADR 0490, Spec decision 7): one real, signed-in walk through the tutorial,
// from the empty to-do repo to the land, with real agents. Run by hand in the kit's fresh-install
// container (reference.sh); it spends plan usage, so re-record only when Claude Code's screen has
// changed noticeably. It drives each session's input with tmux send-keys from answers.json, and
// never scripts Claude's replies.
//
// While it runs, every 0.2 s it samples every pane of the Workspace's private tmux server with
// `tmux capture-pane -e -p`, keeps only the distinct frames, scrubs them (session.mjs) and writes
// them as capture/<session>/NNNN.ansi. It also writes:
//   - src/figures/figures.json: sessionMugicrew, Claude Code and Go versions, elapsed seconds per AFK
//     stretch, plan usage, and the Chart's counts line;
//   - capture/critique.txt: section 7's Critique text, from the Review's filed Critique;
//   - capture/todo-app.ansi: the finished to-do app running.
// A failed run (a step throws) writes what it saw to --failed (default: failed-run/ beside --out), never
// to the capture or the figures file: scrubbed frames, tui-last.ansi, waited-last.ansi, figures.partial.json, error.txt.
// Afterwards pick the frames to show in stills.json (an index per session) and run cut-stills.mjs.
// Usage: reference-run.mjs [--dry-run [--seed <n>]] [--out <capture dir>] [--figures <file>] [--failed <dir>] [--answers <file>]   (mugicrew, bd, dolt, tmux, claude, go on PATH)
//
// --dry-run walks the same steps with the stub claude (stub-claude/) first on PATH: no sign-in,
// no plan usage. It must write to a scratch --out and --figures, never to capture/ or
// src/figures/figures.json, and it skips /usage. reference.sh runs it before any paid run.
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { scrubFrame, saveFrames, writeFailedRun, waitedLastFrame } from './session.mjs';
import { stripAnsi } from '../src/figures/ansi.mjs';
import { isTrustPrompt, trustYesKeys } from './trust.mjs';
import { pickSession, claudePane, crewmateTurn, turnEndedSince, questionForm, formKeys } from './screen.mjs';
import { respond } from './responder.mjs';
import { pickCritique } from './critique.mjs';
import { beadsHold, sessionBead, sessionBeadClosed, pickBead, rowHasId, tuiOnScreen, loopState, selectedRow, exitSession, stretchAction } from './state.mjs';

const KIT = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const opt = (k, d) => (args.includes(k) ? args[args.indexOf(k) + 1] : d);
const DRY = args.includes('--dry-run');
const OUT = opt('--out', path.join(KIT, 'capture'));
const FIGURES = opt('--figures', path.join(KIT, '..', 'src', 'figures', 'figures.json'));
// A failed run's evidence goes here, beside the capture folder, never inside it.
const FAILED = opt('--failed', path.join(path.dirname(path.resolve(OUT)), 'failed-run'));
if (DRY) {
  // a dry run never touches the committed capture or the measured figures
  if (!args.includes('--out') || !args.includes('--figures')) throw new Error('--dry-run needs a scratch --out and --figures');
  const within = (p, dir) => !path.relative(dir, path.resolve(p)).startsWith('..');
  if (within(OUT, path.join(KIT, 'capture')) || within(FAILED, path.join(KIT, 'capture')) || path.resolve(FIGURES) === path.resolve(KIT, '..', 'src', 'figures', 'figures.json')) throw new Error('--dry-run must not point --out or --failed into capture/, nor --figures at src/figures/figures.json');
  process.env.PATH = `${path.join(KIT, 'stub-claude')}${path.delimiter}${process.env.PATH}`;
  // each stub crewmate asks through a form or in plain text by a seeded coin: the seed is printed, and
  // `--seed <n>` replays a failing dry run
  const seed = opt('--seed', String(Math.floor(Math.random() * 2 ** 31)));
  process.env.STUB_CLAUDE_SEED = seed;
  console.log(`stub seed ${seed}`);
}
const answers = JSON.parse(fs.readFileSync(opt('--answers', path.join(KIT, 'answers.json')), 'utf8'));
const WORK = process.env.KIT_WORKDIR ?? path.join(os.tmpdir(), 'todo');
const SOCK = 'kitref';
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const run = (cmd, a, o = {}) => execFileSync(cmd, a, { encoding: 'utf8', cwd: WORK, ...o }).trim();
const tmux = (...a) => spawnSync('tmux', ['-u', '-L', SOCK, ...a], { encoding: 'utf8' });
const agents = (...a) => spawnSync('tmux', ['-S', path.join(WORK, '.git', 'mugicrew', 'tmux.sock'), ...a], { encoding: 'utf8' });
// The names of the Workspace tmux server's sessions (blank lines dropped unless `all`).
const liveSessions = () => agents('list-sessions', '-F', '#{session_name}').stdout.split('\n').filter(Boolean);
// Types a line into an agent pane and presses Enter.
const sendLine = (pane, text) => {
  agents('send-keys', '-t', pane, '-l', text);
  agents('send-keys', '-t', pane, 'Enter');
};
const scrub = (t) => scrubFrame(t, { home: os.homedir(), work: WORK });

for (const k of Object.keys(process.env)) if (/^(BEADS_|MUGICREW_|TMUX|DOLT_REMOTE|OE_ROOT|DIRENV_)/.test(k)) delete process.env[k];
process.env.BEADS_ACTOR = 'tester@laptop';
// The TUI never draws its Release notice (the build recorded is the Checkpoint's own, not the published one).
process.env.MUGICREW_RELEASE_NOTICE = 'off';
process.env.TERM = 'tmux-256color';
// Every git process (a crewmate's commit, mugicrew integrate's commit-tree) needs an identity from
// the environment: fail here, before any session, rather than at the first integrate.
try { execFileSync('git', ['var', 'GIT_COMMITTER_IDENT'], { stdio: 'pipe' }); }
catch (e) { throw new Error(`git has no identity (GIT_COMMITTER_IDENT): ${e.stderr?.toString().trim() || e.message}`); }

// Frames: the TUI is pane "kit" on our server; the agents' sessions live on the Workspace's own.
let waitedName; // the session the current step waits on, once it has matched one
const frames = new Map();
let sampling = true; // cleared to stop the sampler
// Claude Code asks "trust this folder?" in each new directory it starts in (the triage session in
// the Workspace, the HITL sessions in mugicrew worktrees), defaulting to "No, exit". Answer yes
// per session, so the host's .claude.json is never edited: send the keys (trust.mjs trustYesKeys) that pick the "Yes, I
// trust this folder" label (the menu order varies by version), then Enter while it is still up.
const trustAsked = new Map();
function acceptTrust(name, text) {
  if (!isTrustPrompt(text)) return trustAsked.delete(name);
  const n = trustAsked.get(name) ?? 0;
  trustAsked.set(name, n + 1);
  const keys = trustYesKeys(text);
  if (!keys) return;
  if (n === 0) agents('send-keys', '-t', paneOf(name), ...keys);
  else if (n % 5 === 0) agents('send-keys', '-t', paneOf(name), ...keys, ...(keys.at(-1) === 'Enter' ? [] : ['Enter']));
}
async function sampler() {
  while (sampling) {
    for (const n of liveSessions()) {
      const text = agents('capture-pane', '-e', '-p', '-t', paneOf(n)).stdout;
      if (!text.trim()) continue;
      acceptTrust(n, text);
      const list = frames.get(n) ?? [];
      if (list.at(-1) !== text) list.push(text);
      frames.set(n, list);
    }
    await sleep(200);
  }
}
const tui = () => tmux('capture-pane', '-e', '-p', '-t', 'kit').stdout;
// The agent session a step drives: found by what it is (not the TUI's), never by banner text.
// The raw screen is kept with its escapes: the idle check reads ghost text off them.
const answered = new Set();
const sessionNames = new Map(); // session step's name -> the tmux session it drove
const panes = new Map(); // tmux session -> the pane id Claude Code runs in, pinned on first sight
const paneOf = (name) => {
  if (!panes.has(name)) {
    const p = claudePane(agents('list-panes', '-t', name, '-F', '#{pane_id}').stdout.split('\n'));
    if (p) panes.set(name, p);
  }
  return panes.get(name) ?? name;
};
const agentScreen = (hint) => {
  const sessions = agents('list-sessions', '-F', '#{session_created} #{session_name}').stdout
    .split('\n').filter(Boolean).map((l) => ({ created: Number(l.split(' ')[0]), name: l.slice(l.indexOf(' ') + 1) }));
  const s = pickSession(sessions, hint, [...answered]);
  if (s) { const pane = paneOf(s.name); return { n: s.name, pane, raw: agents('capture-pane', '-e', '-p', '-t', pane).stdout }; }
};
// A crewmate may ask through Claude Code's multi-tab question form instead of in the input box. Answer
// it with the recommended option (else the first) on each tab, Enter moving on, until the last tab's
// Submit is confirmed and the form is gone. Returns the screen it last read, with no form up: the
// baseline for the wait on the turn after, so a second form that follows counts as that turn.
async function answerForm(pane) {
  for (let i = 0; i < 20; i++) {
    const raw = agents('capture-pane', '-e', '-p', '-t', pane).stdout;
    if (!questionForm(raw)) return raw;
    for (const k of formKeys(raw)) { agents('send-keys', '-t', pane, k); await sleep(300); }
    await sleep(1000);
  }
  throw new Error(`the question form on ${pane} is still up after 20 answers`);
}

async function waitFor(read, needle, timeoutMs, what, label) {
  const t0 = Date.now();
  while (Date.now() - t0 < timeoutMs) {
    const r = read();
    const hit = typeof needle === 'function' ? needle(r) : typeof r === 'string' && stripAnsi(r).includes(needle);
    if (hit) return { r, ms: Date.now() - t0 };
    await sleep(500);
  }
  throw new Error(`timed out waiting for ${label ?? (typeof needle === 'function' ? 'the crewmate\'s turn' : `"${needle}"`)} (${what})`);
}

// The bead graph, read through bd; a failed read is "no beads yet", the wait tries again.
const beads = () => {
  try { return JSON.parse(run('bd', ['list', '--all', '--json', '-n', '0'])); } catch { return []; }
};
const waitBeads = (preds, timeoutMs, what) => waitFor(beads, (b) => beadsHold(b, preds), timeoutMs, what, `beads ${JSON.stringify(preds)}`);

// True once the screen has not changed for 3 s (reads every 0.5 s through waitFor).
const settled = () => {
  let last, since = Date.now();
  return (t) => {
    if (t !== last) { last = t; since = Date.now(); }
    return Date.now() - since >= 3000;
  };
};

// Presses keys on the TUI only once the TUI, not a session pane, is on screen. A key list may
// hold `select:<title text>` or `select:<bead predicate JSON>`: press j until the cursor row holds that text, so a row is chosen
// by its bead, not by position. `step.expect` is the screen the TUI must show after the keys.
async function pressTui(step) {
  // `awaitReady`: the bead the keys select may still be blocked (the Survey may order the Research
  // before the Prototype), and a blocked row is in no TUI list the cursor walks. The wait is AFK
  // time, added to the `afkStretch` it belongs to.
  if (step.awaitReady) {
    const { ms } = await waitBeads(step.awaitReady, 60 * 60_000, `${step.say ?? 'a bead'} to be ready`);
    if (step.afkStretch) figures.afkSeconds[step.afkStretch] = (figures.afkSeconds[step.afkStretch] ?? 0) + Math.round(ms / 1000);
  }
  await waitFor(tui, tuiOnScreen, 60_000, 'the TUI on screen', 'the TUI (its loop segment)');
  // right after an AFK stretch the Chart and its beads are still changing state under the cursor:
  // `settle` waits for a screen that holds still, so a row chosen now is still there when a key lands
  if (step.settle) await waitFor(tui, settled(), 120_000, 'the TUI to hold still', 'the TUI screen to settle');
  for (const k of step.keys) {
    if (k.startsWith('select:')) {
      const want = k.slice(7);
      // `select:{"kind":"grilling","status":"open"}` names the row by its bead; the row is found by the
      // bead's id (a Survey and its Chart share a title), and several matching beads is an error
      let has = (row) => row?.includes(want);
      if (want.startsWith('{')) {
        const id = pickBead(beads(), JSON.parse(want)).id;
        has = (row) => rowHasId(row, id);
      }
      // down first, then up: the row may lie above the cursor, and the list does not wrap
      for (const dir of ['j', 'k']) for (let n = 0; n < 40 && !has(selectedRow(tui())); n++) await press('kit', [dir]);
      if (!has(selectedRow(tui()))) throw new Error(`the TUI's cursor never reached the row for ${want}`);
    } else await press('kit', [k]);
  }
  if (step.expectLoop) await waitFor(tui, (t) => loopState(t) === step.expectLoop, 30_000, `the header reads loop ${step.expectLoop}`, `loop ${step.expectLoop}`);
}

function press(target, keys) {
  return (async () => {
    for (const k of keys) {
      if (k.startsWith('type:')) {
        spawnSync('tmux', ['-u', '-L', SOCK, 'load-buffer', '-b', 'kit', '-'], { input: k.slice(5) });
        tmux('paste-buffer', '-p', '-d', '-b', 'kit', '-t', target);
      } else if (k.startsWith('wait:')) await sleep(Number(k.slice(5)));
      else tmux('send-keys', '-t', target, k);
      await sleep(500);
    }
  })();
}

// Until the failed-run writer below exists there is nothing to write: an early Ctrl+C or SIGTERM only kills
// the kit's tmux server, which would otherwise outlive the run. The full handlers replace these.
const earlyStop = (code) => () => { tmux('kill-server'); process.exit(code); };
const earlyHandlers = [['SIGINT', earlyStop(130)], ['SIGTERM', earlyStop(143)]];
for (const [sig, h] of earlyHandlers) process.on(sig, h);

fs.rmSync(WORK, { recursive: true, force: true });
execFileSync('bash', [path.join(KIT, 'todo-seed.sh'), WORK, 'empty'], { stdio: ['ignore', 'ignore', 'inherit'] });
const figures = { sessionMugicrew: run('mugicrew', ['--version']), claudeCode: run('claude', ['--version']).split(' ')[0], go: run('go', ['version']).split(' ')[2].replace(/^go/, '').replace(/-.*/, ''), afkSeconds: {} };
tmux('new-session', '-d', '-s', 'kit', '-x', '120', '-y', '30', '-c', WORK, 'mugicrew');
// Claude Code's /usage screen: the absolute '% used' (null if unreadable). planUsage is the delta between
// a reading before the run and one after, so it is what the run spent, not the account's running total.
async function readUsage() {
  tmux('new-session', '-d', '-s', 'usage', '-x', '120', '-y', '30', '-c', WORK, 'claude');
  // Claude Code asks "trust this folder?" in a directory it has not seen: answer it, as acceptTrust does for the agents' sessions
  for (let i = 0; i < 20; i++) {
    await sleep(500);
    const screen = tmux('capture-pane', '-p', '-t', 'usage').stdout;
    if (isTrustPrompt(screen)) { const keys = trustYesKeys(screen); if (keys) tmux('send-keys', '-t', 'usage', ...keys); }
    else if (i >= 10) break;
  }
  tmux('send-keys', '-t', 'usage', '/usage', 'Enter');
  await sleep(3000);
  const usage = stripAnsi(tmux('capture-pane', '-p', '-t', 'usage').stdout);
  tmux('kill-session', '-t', 'usage');
  const n = usage.match(/(\d+)% used/)?.[1] ?? usage.match(/(\d+)%/)?.[1];
  return n === undefined ? null : Number(n);
}
// The failed-run output, written once however many paths reach it (a thrown step, SIGINT, SIGTERM): a second
// caller gets the first call's result and writes nothing. Written before either tmux server is killed, so the
// last frames are read live. Returns the text naming where the evidence went.
let samplerDone;
let evidence;
const hostPath = process.env.KIT_FAILED_HOST ?? path.resolve(FAILED);
const stopSampler = async () => { sampling = false; await samplerDone; };
const writeEvidence = (message) => (evidence ??= (async () => {
  await stopSampler();
  try {
    let beadsText;
    try { beadsText = run('bd', ['list', '--all', '--json', '-n', '0']); } catch { beadsText = '[]'; }
    const waited = waitedLastFrame(waitedName, waitedName && liveSessions().includes(waitedName), () => agents('capture-pane', '-e', '-p', '-t', paneOf(waitedName)).stdout, frames);
    writeFailedRun(FAILED, { frames, tui: tui(), waited, figures, message, beads: beadsText }, scrub, console.log);
    return ` — the failed run's scrubbed frames, last frames, partial figures and error are in ${hostPath}`;
  } catch (w) {
    return ` — and writing the failed run to ${hostPath} failed: ${w.message}`;
  }
})());
const killServers = () => { tmux('kill-server'); agents('kill-server'); };
// Ctrl+C or a stopped container: write the same output, kill both servers, exit non-zero. A signal that
// arrives while the output is being written waits for that write, and a repeated signal is ignored.
let stopping = false;
for (const [sig, h] of earlyHandlers) process.off(sig, h);
for (const [sig, code] of [['SIGINT', 130], ['SIGTERM', 143]]) {
  process.on(sig, async () => {
    if (stopping) return;
    stopping = true;
    let note;
    try { note = await writeEvidence(`the run was interrupted by ${sig}`); } catch (w) { note = ` — writing the failed run failed: ${w.message}`; }
    killServers();
    console.error(`interrupted by ${sig}${note}`);
    process.exit(code);
  });
}
const usageBefore = DRY ? null : await readUsage();
samplerDone = sampler();
let failure;
let appFrame;
let critiqueText;
try {
  await sleep(2000);
  const runStep = async (step) => {
    console.log(step.say ?? step.session ?? step.stretch ?? step.measure);
    waitedName = undefined;
    if (step.keys && !step.measure) await pressTui(step);
    else if (step.measure) {
      await pressTui({ keys: step.keys ?? [], settle: step.settle });
      await sleep(1500);
      const hit = stripAnsi(tui()).match(new RegExp(step.pattern));
      if (!hit) throw new Error(`measure ${step.measure}: /${step.pattern}/ matched nothing on the screen`);
      figures[step.measure] = hit[1];
    } else if (step.stretch) {
      // The wait also looks for a bead only a human can launch: a follow-up Grilling is answered (like the
      // scripted one) and the wait resumes, any other HITL bead fails the stretch at once. The time spent
      // answering is human time, so it is left out of the AFK seconds.
      const t0 = Date.now();
      let humanMs = 0;
      const handled = [];
      for (;;) {
        const act = stretchAction(beads(), { until: step.until, grillings: step.followUpGrillings, handled });
        if (act.action === 'done') break;
        if (act.action === 'fail') throw new Error(`stretch ${step.stretch}: ${act.message}`);
        if (act.action === 'grilling') {
          const h0 = Date.now();
          handled.push(act.bead.id);
          const g = step.followUpGrillings;
          const closed = [{ id: act.bead.id, kind: 'grilling', status: 'closed' }];
          await runStep({ say: `answer the follow-up Grilling ${act.bead.id}`, settle: true, keys: ['2', `select:${JSON.stringify({ id: act.bead.id, kind: 'grilling', status: 'open' })}`, 'Enter'] });
          await runStep({ session: 'grilling', reply: g.reply, until: closed, maxRounds: g.maxRounds });
          await runStep({ session: 'grilling', when: closed, send: '/exit' });
          waitedName = undefined; // the stretch itself waits on no session
          humanMs += Date.now() - h0;
        } else await sleep(500);
        if (Date.now() - t0 - humanMs > step.timeoutMin * 60_000) throw new Error(`timed out waiting for beads ${JSON.stringify(step.until)} (stretch ${step.stretch})`);
      }
      figures.afkSeconds[step.stretch] = (figures.afkSeconds[step.stretch] ?? 0) + Math.round((Date.now() - t0 - humanMs) / 1000);
    } else if (step.session && step.send === '/exit') {
      // a /exit step never waits for the screen first: mugicrew's auto-exit may have ended the session
      // already, and exitSession treats a gone session as the /exit done
      const n = sessionNames.get(step.session) ?? agentScreen(step.session)?.n;
      const pane = n && paneOf(n);
      waitedName = n;
      const alive = () => !!n && liveSessions().includes(n);
      // a /exit goes only once the bead state says the crewmate's work is done, never mid-turn; but
      // mugicrew's auto-exit may have ended the session by then, which is the /exit done
      await exitSession({
        whenHolds: () => (step.when ? waitBeads(step.when, 10 * 60_000, `session ${step.session} before ${step.send}`) : undefined),
        alive,
        turn: () => { const x = agentScreen(step.session); return !!x && crewmateTurn(x.raw); },
        waitTurnOrGone: async () => {
          const { r: x } = await waitFor(() => (alive() ? agentScreen(step.session) : 'gone'), (x) => x === 'gone' || (!!x && crewmateTurn(x.raw)), 10 * 60_000, `session ${step.session} ends its turn`);
          return x === 'gone' ? 'gone' : 'turn';
        },
        send: () => sendLine(pane ?? n, step.send),
      });
      if (n) answered.add(n);
      // the next TUI step goes only once this session has ended and the TUI is back, never while it counts down to auto-exit
      await waitFor(liveSessions, (names) => !n || !names.includes(n), 5 * 60_000, `session ${step.session} ends`, `session ${n} gone`);
      await waitFor(tui, tuiOnScreen, 5 * 60_000, `the TUI after session ${step.session}`, 'the TUI on screen');
      // the state the exit brings (Drafts published, the bead closed) holds only once the session is gone
      if (step.then) await waitBeads(step.then, 10 * 60_000, `session ${step.session} after ${step.send}`);
    } else if (step.session) {
      // Every other session step is the one responder (responder.mjs): until the session's bead is closed, or the
      // session is gone after auto-exit, it answers whatever the crewmate left pending, a question form or
      // plain text, in any order. The step names only its opening `reply` and its `maxRounds`; its bead is the one the session is named for.
      let name; // the tmux session driven: found when first on screen, and named after its bead
      const alive = () => liveSessions().includes(name);
      const screen = () => {
        if (name) return alive() ? { n: name, pane: paneOf(name), raw: agents('capture-pane', '-e', '-p', '-t', paneOf(name)).stdout } : 'gone';
        const x = agentScreen(step.session);
        if (x) { name = waitedName = x.n; sessionNames.set(step.session, name); }
        return x;
      };
      const done = () => !!name && sessionBeadClosed(beads(), name);
      const pane = () => paneOf(name);
      await respond({
        session: step.session,
        get bead() { return (name && sessionBead(beads(), name)?.id) ?? name ?? step.session; },
        reply: step.reply,
        maxRounds: step.maxRounds ?? 8,
        done,
        waitTurn: async (last) => {
          const { r: x } = await waitFor(screen, (x) => x === 'gone' || done() || (!!x && (last === undefined ? crewmateTurn(x.raw) : turnEndedSince(last, x.raw))), 10 * 60_000, `session ${step.session}'s turn`);
          return x === 'gone' || !x ? 'gone' : x.raw;
        },
        send: (t) => sendLine(pane(), t),
        answerForm: () => answerForm(pane()),
      });
    }
  };
  for (const step of answers.steps) await runStep(step);
  waitedName = undefined; // the steps after the loop wait on no session
  // the finished to-do app, running (on main, after the land)
  run('git', ['checkout', '-q', 'main']);
  run('go', ['build', '-o', 'todo', '.']);
  tmux('new-session', '-d', '-s', 'app', '-x', '120', '-y', '30', '-c', WORK, `${WORK}/todo`);
  await sleep(1000);
  await press('app', ['type:Buy milk', 'Enter']);
  await sleep(500);
  // held in memory: nothing reaches the capture folder until the run is known to have succeeded (after the block)
  appFrame = scrub(tmux('capture-pane', '-e', '-p', '-t', 'app').stdout);
  // section 7's Critique text
  try {
    const crit = pickCritique(JSON.parse(run('bd', ['list', '--label', 'kind:critique', '--all', '--json'])));
    if (crit) critiqueText = scrub(`${crit.title}\n\n${crit.description ?? ''}\n`);
    else console.warn('no Critique was filed in this run: section 7 needs its text by hand');
  } catch (e) {
    console.warn(`could not read the Critique: ${e.message}`);
  }
  // plan usage: the /usage reading at the end, less the one at the start (a dry run has none)
  if (!DRY) {
  const after = await readUsage();
  // a reading that fell means the usage window reset mid-run: no delta, rather than a false 0
  const spent = after !== null && usageBefore !== null && after >= usageBefore ? after - usageBefore : null;
  figures.planUsage = spent === null ? null : String(spent);
  if (spent === null) console.warn(`plan usage is unknown (before ${usageBefore}, after ${after}; a fall means the usage window reset mid-run): set planUsage by hand`);
  }
} catch (e) {
  failure = e;
  e.message += await writeEvidence(e.message);
} finally {
  await stopSampler();
  killServers();
}
if (failure) throw failure;
fs.mkdirSync(OUT, { recursive: true });
saveFrames(OUT, frames, scrub, console.log);
if (appFrame !== undefined) fs.writeFileSync(path.join(OUT, 'todo-app.ansi'), appFrame);
if (critiqueText !== undefined) fs.writeFileSync(path.join(OUT, 'critique.txt'), critiqueText);
const known = fs.existsSync(FIGURES) ? JSON.parse(fs.readFileSync(FIGURES, 'utf8')) : {};
fs.writeFileSync(FIGURES, `${JSON.stringify({ ...known, ...figures }, null, 2)}\n`);
console.log(DRY ? 'dry run reached the land with no signed-in session' : 'reference run captured; now pick stills in stills.json and run cut-stills.mjs');
