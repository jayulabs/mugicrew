import { readFileSync } from 'node:fs';
import test from 'node:test';
import assert from 'node:assert/strict';
import { isTrustPrompt, trustYesKey, trustYesKeys } from '../recording-kit/trust.mjs';

const v2 = ' Quick safety check: Is this a project you trust?\n\n \u001b[36m❯ 1. No, exit\u001b[0m\n   2. Yes, I trust this folder\n';
const v1 = ' Do you trust the files in this folder?\n\n ❯ 1. Yes, proceed\n   2. No, exit\n';

test('answers by label, not position', () => {
  assert.equal(trustYesKey(v2), '2');
  assert.equal(trustYesKey('  1. Yes, I trust this folder\n  2. No, exit'), '1');
});
test('no key when the menu is absent', () => {
  assert.equal(trustYesKey('Claude Code\n> triage'), undefined);
  assert.equal(isTrustPrompt(v2), true);
  assert.equal(isTrustPrompt('hello'), false);
  assert.equal(isTrustPrompt(v1), true);
});

test('the real Claude Code 2.1.345 screen (no numbers) is answered with Down, Enter', () => {
  const screen = readFileSync(new URL('../recording-kit/stub-claude/fixtures/trust-prompt-claude-2.1.345.ansi', import.meta.url), 'utf8');
  assert.equal(isTrustPrompt(screen), true);
  assert.deepEqual(trustYesKeys(screen), ['Down', 'Enter']);
});
test('numbered menus give the number; no menu gives nothing', () => {
  assert.deepEqual(trustYesKeys(v2), ['2']);
  assert.equal(trustYesKeys('Claude Code\n> triage'), undefined);
  assert.deepEqual(trustYesKeys(' ❯ Yes, I trust this folder\n   No, exit\n'), ['Enter']);
});
