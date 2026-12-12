import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const sidebars = createRequire(import.meta.url)('../learn-sidebars.js');
const top = sidebars.learn;
const ids = (c) => c.items.map((i) => (typeof i === 'string' ? i : i.id ?? i.label));
const category = (label) => top.find((i) => i.type === 'category' && i.label === label);

test('the Learn sidebar is the index, then Tutorial, Going further and Reference, all expanded', () => {
  assert.equal(top[0], 'index');
  assert.deepEqual(top.slice(1).map((i) => i.label), ['Tutorial', 'Going further', 'Reference']);
  for (const c of top.slice(1)) assert.equal(c.collapsed, false);
});

test('Tutorial lists sections 0 to 10 with numbered labels', () => {
  const t = category('Tutorial');
  assert.deepEqual(ids(t), [
    'tutorial/set-up-to-follow-along',
    'tutorial/meet-the-tui',
    'tutorial/triage',
    'tutorial/survey-the-fog',
    'tutorial/start-the-loop',
    'tutorial/approve-and-land-the-chart',
    'tutorial/the-spec-and-the-checkpoint',
    'tutorial/review-and-critiques',
    'tutorial/approve-the-checkpoint',
    'tutorial/track-your-checkpoint-to-its-land',
    'tutorial/run-what-you-built',
  ]);
  t.items.forEach((i, n) => assert.match(i.label, new RegExp(`^${n}\\. `)));
});

test('Going further lists G1 to G3 in order', () => {
  const g = category('Going further');
  assert.deepEqual(ids(g), [
    'going-further/retrospective-and-discussions',
    'going-further/initiatives',
    'going-further/third-party-support',
  ]);
  g.items.forEach((i, n) => assert.match(i.label, new RegExp(`^G${n + 1}\\. `)));
});

test('Reference lists the glossary, verbs, Troubleshooting, Customization, then Third-party support', () => {
  const r = category('Reference');
  assert.deepEqual(ids(r), ['bead-glossary', 'cli-verbs', 'troubleshooting', 'customization/configuration', 'Third-party support']);
  assert.equal(r.items[3].label, 'Customization');
  const tps = r.items[4];
  assert.equal(tps.type, 'category');
  assert.deepEqual(tps.items.map((i) => [i.id, i.label]), [
    ['third-party-support/gitlab', 'GitLab'],
    ['third-party-support/jira', 'Jira'],
  ]);
});
