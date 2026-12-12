// What the dry run's stub claude does for each session kind: the bd, mugicrew and git writes the
// kind's real crewmate makes once the kit has answered its questions. Each kind asks some rounds,
// each as a form or as plain text (seeded), then runs a function of `io` (stub.mjs). Whether the
// to-do app is any good does not matter: every `when`, `then` and `until` predicate and every
// `select:` in answers.json only has to come true, in the order the tutorial walks them.
import fs from 'node:fs';
import path from 'node:path';
import { stripAnsi } from '../../src/figures/ansi.mjs';
import { DONE } from '../screen.mjs';

// answers.json's `session` names, as the kind of bead each one drives.
export const SESSION_KIND = { triage: 'signal', survey: 'survey', grilling: 'grilling', prototype: 'prototype', approval: 'approval' };

const CHART_BODY = (t) => `## Destination

${t}: add, tick off and delete to-dos, kept between runs.

## Notes

Go with Bubble Tea.

## Decisions-so-far

## Not-yet-specified

## Out-of-scope
`;

const SPEC_BODY = (t) => `## Problem Statement

${t}.

## Solution

A small Bubble Tea app that keeps its to-dos in one todos.json.

## Functional Requirements

1. As a user, I want to add, tick off and delete to-dos, so that I can keep a list.

## Build-sliceable Implementation Decisions

- One package main with a trivial entry point.

## Testing Decisions

- None needed for a dry run.

## Out of Scope

Anything else.

## Further Notes

None.
`;

// A session that works in an effort worktree: commit a doc, integrate, then close with `reason`.
function recordAndClose(io, file, text, reason) {
  fs.mkdirSync(path.dirname(path.join(io.cwd, file)), { recursive: true });
  fs.writeFileSync(path.join(io.cwd, file), text);
  io.git('add', file);
  io.git('commit', '-q', '-m', `docs(${io.id}): ${reason}`);
  io.mc('integrate');
  io.bd('close', io.id, '--reason', reason);
}

const parentOf = (io) => io.bead().parent ?? io.json('dep', 'list', io.id, '--direction=down', '-t', 'parent-child')[0]?.id;

// kind -> what the interactive crewmate does. It asks `asks.length` rounds (the opening one first),
// and a seeded coin may add one more; each round is asked through a question form or as plain text
// (planFor), whichever the seed picks, and any answer moves it on. After the last answer it makes
// the writes of `final` (`exit: true` ends the session as mugicrew's auto-exit does, once the turn's
// writes are recorded; mugicrew publishes the Drafts then). So the stub never reads WHAT the kit
// answers, only that it answers each round, as the real crewmate would take either shape.
export const TURNS = {
  signal: {
    asks: ['I can accept this Signal and chart it. Which priority do you want?'],
    final: { say: 'Accepting it as a Chart at P2.', exit: true, run(io) {
      io.mc('reconcile', io.id);
      const chart = io.json('dep', 'list', io.id, '--direction=up', '-t', 'caused-by')[0].id;
      const survey = io.json('list', '--parent', chart, '-l', 'kind:survey', '--all')[0].id;
      const title = io.bead().title;
      io.bd('update', chart, '--title', title, '--priority', '2', '--description', CHART_BODY(title));
      io.bd('update', survey, '--title', title);
    } },
  },
  survey: {
    asks: ['I would file a Grilling, a Research and a Prototype. How should each question be taken?', 'Shall I file them?'],
    final: { say: 'Filing them.', exit: 'now', run(io) {
      const chart = parentOf(io);
      const made = {};
      for (const [kind, title] of [['grilling', 'How and where are the to-dos saved?'], ['research', "Does Bubble Tea's list component fit a to-do list?"], ['prototype', 'How should the to-do screen be laid out?']]) {
        io.bd('create', '--type', 'task', '-s', 'deferred', '-l', `kind:${kind},drafted-by:${io.id}`, '--no-inherit-labels',
          '--parent', chart, '--deps', `discovered-from:${io.id}`, '--title', title, '--description', `${title} (dry run)`);
        made[kind] = io.json('list', '--parent', chart, '-l', `kind:${kind}`, '--all')[0]?.id;
      }
      // like paid run 18's Survey: the Research is a blocker of the Prototype (a blocks edge)
      if (made.research && made.prototype) io.bd('dep', 'add', made.prototype, made.research, '-t', 'blocks');
    } },
  },
  // like the real Grilling crewmate, it asks a second round of follow-ups before it records
  grilling: {
    asks: ['Q1 File format? Q2 When to write? Q3 Startup? Recommended: JSON, write on change, start empty.', 'Rest as recommended?'],
    final: { say: 'Recording the decision.', exit: true, run(io) {
      // the follow-up Grilling (filed by the Prototype below) is told apart by its title
      const followUp = /tested/.test(io.bead().title ?? '');
      io.mc('chart', 'append', parentOf(io), 'Decisions-so-far', followUp ? `Test with go test, one package. (${io.id})` : `One todos.json in the user data dir. (${io.id})`);
      if (followUp) recordAndClose(io, 'docs/testing.md', '# Test with go test\n', 'decided: go test in one package');
      else recordAndClose(io, 'docs/adr/0001-store-the-to-dos-in-one-todos-json.md', '# Store the to-dos in one todos.json\n', 'decided: one todos.json in the user data directory');
    } },
  },
  prototype: {
    asks: ['I built the throwaway screen. Which layout choices do you pick?'],
    final: { say: 'Recording the verdict.', exit: true, run(io) {
      io.mc('chart', 'append', parentOf(io), 'Decisions-so-far', `Input at the bottom. (${io.id})`);
      // like paid run 20: once storage and layout are settled the crew files a second Grilling, which
      // only a human launches (a Draft; mugicrew publishes it when this session auto-exits)
      const chart = parentOf(io);
      io.bd('create', '--type', 'task', '-s', 'deferred', '-l', `kind:grilling,drafted-by:${io.id}`, '--no-inherit-labels',
        '--parent', chart, '--deps', `discovered-from:${io.id}`, '--title', 'How the to-do app is tested and how its code is laid out', '--description', 'Follow-up Grilling (dry run)');
      recordAndClose(io, 'docs/prototype-layout.md', '# The input goes at the bottom\n', 'prototyped: the second layout, the input at the bottom');
    } },
  },
  approval: {
    asks: ['The Packet is ready. Do you approve?'],
    final: { say: 'Approved.', exit: true, run(io) { io.bd('close', io.id, '--reason=approved'); } },
  },
};

// The one more round a crewmate may ask after its usual ones.
export const EXTRA_ASK = 'One more thing before I record this: anything else I should know?';

// A small seeded random generator (mulberry32), so a dry run's shapes can be replayed from its seed.
export function rng(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
const hash = (str) => [...str].reduce((h, c) => Math.imul(h ^ c.charCodeAt(0), 16777619) >>> 0, 2166136261);

// How a session's crewmate asks: one 'form' or 'text' per round. At least the kind's own rounds, and
// a coin may add one. The same seed and bead id always give the same plan.
export function planFor(kind, seed, id) {
  const r = rng(Number(seed) ^ hash(id ?? ''));
  const rounds = (TURNS[kind]?.asks.length ?? 1) + (r() < 0.5 ? 1 : 0);
  return Array.from({ length: rounds }, () => (r() < 0.5 ? 'form' : 'text'));
}

// What the crewmate says to open round `i` of a kind's session.
export const askFor = (kind, i) => TURNS[kind]?.asks[i] ?? EXTRA_ASK;

// What a headless (loop-run, `claude -p`) crewmate of each kind writes. Returns its final line.
export const HEADLESS = {
  // Nami's judgment of a drained Chart: nothing left to promote, so STAMP it defogged
  chart(io) {
    io.bd('update', io.id, '--add-label', 'chart:defogged');
    io.mc('integrate');
    return 'STAMP: every defog bead is answered.';
  },
  research(io) {
    recordAndClose(io, 'docs/research/bubbles-list.md', '# Does the bubbles list fit?\n\nYes.\n', 'researched: the bubbles list fits a to-do list');
    return 'researched: the bubbles list fits a to-do list';
  },
  spec(io) {
    const b = io.bead();
    if (!/^## Problem Statement/m.test(b.description ?? '')) { io.bd('update', io.id, '--title', 'A terminal to-do list', '--description', SPEC_BODY(b.title)); return 'Spec written.'; }
    const cp = io.json('dep', 'list', io.id, '--direction=up', '-t', 'caused-by')[0].id;
    io.bd('create', '--type', 'task', '-l', 'kind:build', '--parent', cp, '--title', 'A to-do app that starts', '--description', 'Add a main package with a trivial entry point.');
    return 'Sliced.';
  },
  build(io) {
    fs.writeFileSync(path.join(io.cwd, 'main.go'), 'package main\n\nfunc main() {}\n');
    io.git('add', 'main.go');
    io.git('commit', '-q', '-m', `feat(${io.id}): a main package`);
    io.mc('integrate');
    return 'Built.';
  },
  critique(io) { return HEADLESS.build(io); },
  review() { return 'Clean: nothing to change.'; },
  approval(io) {
    const pin = (io.bead().description ?? '').split('\n').find((l) => /^Commit: /.test(l)) ?? '';
    fs.writeFileSync(path.join(io.cwd, '.stub-packet.md'), `${pin}\n\n## Background\n\nA to-do list.\n\n## Summary\n\nA main package.\n\n## Evidence\n\nA clean Review.\n\n## Merge Danger\n\nNone.\n\n## Execution Notes\n\nNone.\n\n## Approval History\n\nFirst Approval.\n`);
    io.bd('update', io.id, '--body-file', '.stub-packet.md');
    fs.rmSync(path.join(io.cwd, '.stub-packet.md'));
    return 'Packet written.';
  },
};

// The four lines the crew prompt tells a crewmate to print once its work is done.
export const CLOSING_BANNER = [
  '━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━',
  '✅ **The work for this session is finished.** You may close this chat.',
  '`/exit` or hit Ctrl+C twice to close.',
  '━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━',
];

// Whether a session's crewmate finishes its outcome and leaves the close to mugicrew (paid run 23's
// triage): it prints the banner and waits at its idle screen for the human's /exit, which is what
// publishes its Drafts and closes its bead, with no auto-exit of its own. A seeded coin, for the Signal
// session only (the others close their own bead); the same seed and bead id always give the same answer.
export function finishesAndWaits(kind, seed, id) {
  return kind === 'signal' && rng(Number(seed) ^ hash(`${id ?? ''}:finish`))() < 0.5;
}

// Claude Code draws a finished turn's done line once, under the turn. The stub's transcript already
// holds it (finishTurn), so the idle foot drops its own done line (its first line) when the transcript
// ends on one, and keeps it when the transcript has none yet (a fresh session).
export function idleFoot(transcript, foot) {
  const last = transcript.findLast((l) => stripAnsi(l).trim());
  return last && DONE.test(stripAnsi(last)) ? foot.slice(1) : foot;
}
