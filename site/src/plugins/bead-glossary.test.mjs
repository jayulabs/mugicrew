import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { beadKinds } from './bead-glossary.mjs';

const wrap = (body) => `# G\n\n## Other\n\n- **Nope** — x.\n  - _Owner:_ nobody\n\n## Bead kinds\n\n${body}\n\n## Next\n\n- **After** — y.\n  - _Owner:_ nobody\n`;

test('ADR parentheticals are removed with their leading space', () => {
  const [e] = beadKinds(wrap('- **A** — alpha (ADR 0001, ADR 0002).\n  - _Owner:_ Luffy (steward) (ADR 0003)\n  - _Structure:_ leaf'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy (steward)\n  - _Structure:_ leaf');
});

test('History bullets go with their continuation lines', () => {
  const [e] = beadKinds(wrap('- **A** — alpha.\n  - _Owner:_ Luffy\n  - _History:_ was B until ADR 0354,\n    then renamed.\n  - _Structure:_ leaf'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Structure:_ leaf');
});

test('See ADR sentences are dropped, and a bullet left empty goes too', () => {
  const [e] = beadKinds(wrap('- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ See ADR 0004, ADR 0010.\n  - _Operations:_ does x. See ADR 0005, 0006. Then y.'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Operations:_ does x. Then y.');
});

test('a capitalised See ADR clause after a separator leaves no dangling separator', () => {
  const [e] = beadKinds(wrap('- **A** — alpha; See ADR 0102.\n  - _Owner:_ Luffy'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy');
});

test('a residual citation is rejected, naming its entry', () => {
  assert.throws(
    () => beadKinds(wrap('- **Fine** — ok.\n  - _Owner:_ Luffy\n- **Leaky** — cites ADR 0102 here.\n  - _Owner:_ Luffy')),
    /^Error: Leaky:.*ADR/,
  );
});

test('settings, preamble and trailing prose are excluded; file order kept', () => {
  const got = beadKinds(
    wrap(
      'Preamble mentions **kind** (ADR 0002).\n\n- **Zed** — z.\n  - _Owner:_ A\n- **Setting** — a Workspace setting.\n  Plain prose only.\n- **Alpha** — a.\n  - *Owner:* B\n\nTrailing prose with ADR 0010.',
    ),
  );
  assert.deepEqual(got.map((e) => e.term), ['Zed', 'Alpha']);
});

test('the real GLOSSARY.md yields every bead kind, clean', () => {
  const md = fs.readFileSync(new URL('../../../GLOSSARY.md', import.meta.url), 'utf8');
  const terms = beadKinds(md).map((e) => e.term);
  for (const k of ['Signal', 'Chart', 'Spec', 'Checkpoint', 'Build', 'Review', 'Critique', 'Pivot', 'Landing', 'Approval', 'Initiative']) {
    assert.ok(terms.includes(k), k);
  }
  assert.ok(terms.indexOf('Signal') < terms.indexOf('Landing'));
  assert.ok(!terms.includes('Require Initiatives') && !terms.includes('Enforce external ID'));
  for (const e of beadKinds(md)) assert.doesNotMatch(e.markdown, /ADR\s+\d{4}/, e.term);
});

test('the page anchors each kind by its term and keeps order', async () => {
  const { beadGlossaryPage, kindSlug } = await import('./bead-glossary.mjs');
  const page = beadGlossaryPage(wrap('- **Two Words** — beta.\n  - _Owner:_ Luffy\n  - _Structure:_ leaf\n- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Structure:_ leaf'));
  assert.equal(kindSlug('Two Words'), 'two-words');
  assert.ok(page.includes('### Two Words {#two-words}\n\nbeta.\n\n- _Owner:_ Luffy\n- _Structure:_ leaf'));
  assert.ok(page.indexOf('{#two-words}') < page.indexOf('{#a}'));
  assert.ok(!page.includes('Nope'));
});

test('a slugged, section-marked citation strips whole, leaving a clean sentence end', () => {
  const [e] = beadKinds(wrap('- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent (ADR 0401 (some-slug) §1).'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent.');
});

test('a multi-item parenthetical strips whole, whatever each item carries', () => {
  const [e] = beadKinds(wrap('- **A** — alpha (ADR 0326 (a-slug…), ADR 0416 (b-slug) §2) and more (ADR 0001 and ADR 0002 §1.2, and ADR 0003).\n  - _Owner:_ Luffy'));
  assert.equal(e.markdown, '- **A** — alpha and more.\n  - _Owner:_ Luffy');
});

test('the old (ADR NNNN, ADR NNNN) form still strips', () => {
  const [e] = beadKinds(wrap('- **A** — alpha (ADR 0102, ADR 0147).\n  - _Owner:_ Luffy'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy');
});

test('a lowercase "; see ADR" clause spanning lines goes, keeping the period', () => {
  const [e] = beadKinds(wrap('- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent; see ADR 0401\n    (slug) §1.\n  - _Structure:_ leaf'));
  assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent.\n  - _Structure:_ leaf');
});

for (const sep of [';', ',']) {
  test(`a "see ADR" clause wrapped right after its "${sep}" leaves a clean period`, () => {
    const [e] = beadKinds(wrap(`- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent${sep}\n    see ADR 0401 (slug) §1.\n  - _Structure:_ leaf`));
    assert.equal(e.markdown, '- **A** — alpha.\n  - _Owner:_ Luffy\n  - _Notes:_ Born of its parent.\n  - _Structure:_ leaf');
  });
}

test('a "(see ADR …)" parenthetical is not mangled: it throws, naming the term', () => {
  for (const body of ['alpha (see ADR 0102).', 'the frame (see ADR 0001 and the map): a leaf is born open. It closes once.']) {
    assert.throws(() => beadKinds(wrap(`- **A** — ${body}\n  - _Owner:_ Luffy`)), /^Error: A:.*ADR 000?[12]|^Error: A:.*ADR 0102/);
  }
});

test('a bare ADR in running text still throws, naming the term', () => {
  assert.throws(
    () => beadKinds(wrap('- **Bare** — cites ADR 0102 in prose.\n  - _Owner:_ Luffy')),
    /^Error: Bare:.*ADR 0102/,
  );
});

test('the real GLOSSARY.md strips clean, naming any entry an edit would break', () => {
  const md = fs.readFileSync(new URL('../../../GLOSSARY.md', import.meta.url), 'utf8');
  const kinds = beadKinds(md);
  for (const e of kinds) assert.doesNotMatch(e.markdown, /ADR \d{4}/, e.term);
  const terms = kinds.map((e) => e.term);
  for (const k of ['Grilling', 'Research', 'Prototype', 'Critique']) assert.ok(terms.includes(k), k);
});
