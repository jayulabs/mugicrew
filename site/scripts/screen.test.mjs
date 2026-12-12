import { readFileSync } from 'node:fs';
import test from 'node:test';
import assert from 'node:assert/strict';
import { pickSession, claudePane, inputEmpty, crewmateTurn, turnRunning, turnEndedSince } from '../recording-kit/screen.mjs';

const frame = (n) => JSON.parse(readFileSync(new URL(`../recording-kit/stub-claude/fixtures/${n}.json`, import.meta.url), 'utf8')).join('\n');
const idle = frame('triage-idle');
const busy = frame('triage-busy');

test('the triage session is found by what it is, not by banner text or name', () => {
  const s = [{ name: 'tui-758', created: 2 }, { name: 'todo-bs2', created: 1 }];
  assert.equal(pickSession(s).name, 'todo-bs2');
  assert.equal(pickSession(s, 'bs2').name, 'todo-bs2');
  assert.equal(pickSession([{ name: 'tui-1', created: 1 }]), undefined);
  assert.equal(pickSession([{ name: 'a', created: 1 }, { name: 'b', created: 5 }]).name, 'b');
  assert.equal(pickSession([{ name: 'a', created: 1 }, { name: 'b', created: 5 }], 'a').name, 'a');
  assert.equal(pickSession([{ name: 'a', created: 1 }, { name: 'b', created: 5 }], undefined, ['b']).name, 'a');
});

test('the idle fixture is the crewmate\'s turn, with ghost text read as an empty input', () => {
  assert.equal(inputEmpty(idle), true);
  assert.equal(crewmateTurn(idle), true);
});

test('the same line without ESC[2m is typed text: not empty, not the crewmate\'s turn', () => {
  const typed = idle.replace('\u001b[2mAgree', 'Agree');
  assert.notEqual(typed, idle);
  assert.equal(inputEmpty(typed), false);
  assert.equal(crewmateTurn(typed), false);
});

test('the busy fixture, prompt above a spinner, is not the crewmate\'s turn', () => {
  assert.equal(inputEmpty(busy), true);
  assert.equal(crewmateTurn(busy), false);
});

// A mid-turn screen: a tool call in progress above an empty input, the previous turn's "done"
// line still higher up. Built from the idle fixture, whose last line above the input is a done line.
const midTurn = idle.replace(/(\n)([^\n]*❯)/, '$1⏺ Bash(bd update --body-file chart.md)\n  ⎿  Running…\n\n✻ Flummoxing… (3s · esc to interrupt)\n$2');
const toolOnly = idle.replace(/(\n)([^\n]*❯)/, '$1⏺ Bash(bd update --body-file chart.md)\n  ⎿  Running…\n$2');

test('a spinner plus a tool call above an empty input is mid-turn, not the crewmate\'s turn', () => {
  assert.notEqual(midTurn, idle);
  assert.equal(inputEmpty(midTurn), true);
  assert.equal(turnRunning(midTurn), true);
  assert.equal(crewmateTurn(midTurn), false);
});

test('a running tool call with no spinner line is still mid-turn', () => {
  assert.equal(turnRunning(toolOnly), true);
  assert.equal(crewmateTurn(toolOnly), false);
});

test('the idle fixture is not running', () => assert.equal(turnRunning(idle), false));

test('a turn has ended only when a NEW done line shows, not on the screen the answer was sent from', () => {
  assert.equal(turnEndedSince(idle, idle), false); // pre-reply: the old done line is still last
  const next = idle.replace(/for (\d+)s/, (m, n) => `for ${Number(n) + 7}s`);
  assert.notEqual(next, idle);
  assert.equal(turnEndedSince(idle, next), true);
  assert.equal(turnEndedSince(idle, midTurn), false);
});

// The update notice Claude Code prints, right-aligned, between the done line and the input box.
const notice = (cols = 120) => `${' '.repeat(cols - 38)}\u001b[32m✔ Update installed · /restart to apply\u001b[39m`;
const withNotice = idle.replace(/(done [^\n]*)\n\n/, `$1\n${notice()}\n`);

test('an update notice between the done line and the input box does not hide the crewmate\'s turn', () => {
  assert.notEqual(withNotice, idle);
  assert.equal(inputEmpty(withNotice), true);
  assert.equal(turnRunning(withNotice), false);
  assert.equal(crewmateTurn(withNotice), true);
  assert.equal(turnEndedSince(idle, withNotice.replace(/for (\d+)s/, (m, n) => `for ${Number(n) + 7}s`)), true);
});

test('the notice does not hide a running tool call or spinner', () => {
  assert.equal(crewmateTurn(toolOnly.replace(/(\n)([^\n]*❯)/, `$1${notice()}\n$2`)), false);
  assert.equal(crewmateTurn(midTurn.replace(/(\n)([^\n]*❯)/, `$1${notice()}\n$2`)), false);
});

test('a session with a second, active pane is read and typed at through Claude Code\'s pane id', () => {
  // tmux list-panes order and the active pane do not matter: the oldest pane id is Claude Code's
  assert.equal(claudePane(['%7', '%4', '']), '%4');
  assert.equal(claudePane(['%12', '%9']), '%9');
  assert.equal(claudePane(['']), undefined);
});

// Claude Code 2.1.345's multi-tab question form, as paid run 19's Prototype crewmate showed it (the
// tabs, the ❯ menu cursor and the navigate/select footer), scrubbed. No empty input box, no done line.
import { questionForm, formKeys } from '../recording-kit/screen.mjs';
const form = readFileSync(new URL('../recording-kit/stub-claude/fixtures/question-form-claude-2.1.345.ansi', import.meta.url), 'utf8');

test('a pending question form is the crewmate\'s turn, though no empty input shows', () => {
  assert.equal(inputEmpty(form), false);
  assert.equal(turnRunning(form), false);
  assert.deepEqual(questionForm(form), { options: ['1. Bottom (Recommended)', '2. Top', '3. Type something.'].map((o) => o.replace(/^\d+\. /, '')), cursor: 0 });
  assert.equal(crewmateTurn(form), true);
  assert.equal(questionForm(idle), undefined);
});

test('the form is answered with the recommended option, else the first, then Enter', () => {
  assert.deepEqual(formKeys(form), ['Enter']);
  const second = form.replace('❯', ' ').replace('  2. Top', '\u001b[38;5;153m❯\u001b[39m 2. Top');
  assert.equal(questionForm(second).cursor, 1);
  assert.deepEqual(formKeys(second), ['Up', 'Enter']);
  const noRec = form.replace(' (Recommended)', '');
  assert.deepEqual(formKeys(noRec), ['Enter']);
  const lowRec = form.replace(' (Recommended)', '').replace('2. Top', '2. Top (Recommended)');
  assert.deepEqual(formKeys(lowRec), ['Down', 'Enter']);
  assert.deepEqual(formKeys(idle), []);
});

test('a form scrolled up the screen is no longer pending, and a form shows as a new turn', () => {
  const later = `${form}\n${idle}`;
  assert.equal(questionForm(later), undefined);
  assert.equal(turnEndedSince(idle, form), true);
  assert.equal(turnEndedSince(form, form), false);
});

test('a second, different form after an answered form ends the wait', () => {
  // the baseline is the screen once the answered form is gone (no form up), not the answered form's
  const second = form.replace('Bottom', 'Arrows only');
  assert.notEqual(second, form);
  assert.equal(turnEndedSince(idle, second), true);
  assert.equal(turnEndedSince(form, second), false); // the old baseline: why the run hung
  const working = midTurn;
  assert.equal(questionForm(working), undefined);
  assert.equal(turnEndedSince(working, second), true);
  assert.equal(turnEndedSince(working, working), false);
});
