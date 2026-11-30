import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { check, LEARN_ROUTES } from './check-build.mjs';
import { scan } from './denylist.mjs';
import { checkStyle } from './check-style.mjs';
import { checkLearn, DIAGRAMS } from './check-learn.mjs';
import { checkTry } from './check-try.mjs';

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'site-'));
const put = (d, f, s = '') => {
  fs.mkdirSync(path.dirname(path.join(d, f)), { recursive: true });
  fs.writeFileSync(path.join(d, f), s);
};

test('check flags a missing route and an extra page', () => {
  const d = tmp();
  const learn = LEARN_ROUTES.map((r) => r.replace(/\.html$/, ''));
  for (const f of ['index', 'try', ...learn, '404']) put(d, f + '.html');
  put(d, 'README.html');
  const errs = check(d);
  assert.deepEqual(errs.sort(), ['missing route page try/install.html', 'unexpected page README.html']);
});

test('denylist scan flags content and ignores node_modules', () => {
  const d = tmp();
  put(d, 'a.txt', 'hello world');
  put(d, 'node_modules/x.txt', 'nen' + 'oe');
  assert.deepEqual(scan(d), []);
  put(d, 'b.txt', 'see /home/sleepy' + 'sort/x');
  assert.equal(scan(d).length, 1);
});

test('checkStyle wants header, footer and favicon on every route and no third-party load', () => {
  const d = tmp();
  const NPM = 'https://www.npmjs.com/package/@jayulabs/mugicrew';
  const link = (l) => `<a class="navbar__item navbar__link" href="/mugicrew/x">${l}</a>`;
  const nav = (left) => `<nav class="navbar"><div class="navbar__items">${left.map(link).join('')}</div><div class="navbar__items navbar__items--right"><a class="navbar__item navbar__link" href="${NPM}">npm</a></div></nav>`;
  const page = (extra = '', left = ['Learn', 'Try it']) => `<html><head><link rel="icon" href="/mugicrew/img/compass-rose.svg">${extra}</head><body>${nav(left)}<footer class="footer"><a href="https://github.com/jayulabs/mugicrew">GitHub</a><a href="${NPM}">npm</a></footer></body></html>`;
  for (const f of ['index', 'try', 'try/install', 'learn', 'learn/working-the-spine', 'learn/failure-modes', 'learn/bead-glossary', 'learn/cli-verbs']) put(d, f + '.html', page());
  assert.deepEqual(checkStyle(d), []);
  put(d, 'try/install.html', page('<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Fraunces">'));
  put(d, 'assets/a.css', '@font-face{src:url(https://cdn.example.com/f.woff2)}');
  put(d, 'try.html', '<html><head></head><body></body></html>');
  const errs = checkStyle(d);
  assert.ok(errs.some((e) => e.startsWith('try/install.html: third-party load')));
  assert.ok(errs.some((e) => e.startsWith('assets/a.css: third-party load')));
  assert.ok(errs.includes('try.html: no header'));
  put(d, 'index.html', page().replaceAll(NPM, 'https://www.npmjs.com/package/mugicrew'));
  const wrong = checkStyle(d);
  assert.ok(wrong.some((e) => e.startsWith('index.html: header has no link')));
  assert.ok(wrong.some((e) => e.startsWith('index.html: footer has no link')));
  assert.ok(errs.includes('try.html: no footer'));
  assert.ok(errs.includes('try.html: favicon is not the compass rose'));
});

test('checkStyle wants the left header items to be exactly Learn then Try it', () => {
  const d = tmp();
  const NPM = 'https://www.npmjs.com/package/@jayulabs/mugicrew';
  const nav = (left) => `<nav class="navbar"><div class="navbar__items">${left.map((l) => `<a class="navbar__item navbar__link" href="/x">${l}</a>`).join('')}</div><div class="navbar__items navbar__items--right"><a class="navbar__item navbar__link" href="${NPM}">npm</a></div></nav>`;
  const page = (left) => `<html><head><link rel="icon" href="/mugicrew/img/compass-rose.svg"></head><body>${nav(left)}<footer class="footer"><a href="https://github.com/jayulabs/mugicrew">GitHub</a><a href="${NPM}">npm</a></footer></body></html>`;
  put(d, 'try.html', page(['Learn', 'Try it']));
  assert.deepEqual(checkStyle(d), []);
  put(d, 'try.html', page(['Workspace', 'Learn', 'Try it']));
  assert.ok(checkStyle(d).some((e) => e.startsWith('try.html: header left items')));
  put(d, 'try.html', page(['Try it', 'Learn']));
  assert.ok(checkStyle(d).some((e) => e.startsWith('try.html: header left items')));
});

test('checkTry wants the commands, recording spots and Where next links in order', () => {
  const d = tmp();
  const gh = 'https://github.com/jayulabs/mugicrew/blob/main/';
  const page = (links) =>
    '<code>npm i -g @jayulabs/mugicrew</code><code>mugicrew init</code><code>mugicrew doctor</code><code>mugicrew doctor fix</code>' +
    '<aside data-recording="install"></aside><code>mugicrew init workspace</code><aside data-recording="first-signal"></aside>' +
    `<h2 id="where-next"></h2>${links}`;
  const all =
    '<a href="/mugicrew/try/install">i</a>' +
    `<a href="${gh}README.md">r</a><a href="${gh}GLOSSARY.md">g</a>` +
    '<a href="https://www.npmjs.com/package/@jayulabs/mugicrew">n</a>';
  put(d, 'try.html', page(all));
  assert.deepEqual(checkTry(d), []);
  put(d, 'try.html', page(all.replace(/<a href="https:\/\/www[^>]*>n<\/a>/, '')));
  assert.deepEqual(checkTry(d), ['try.html: Where next has no npm package link']);
  put(d, 'try.html', '<code>mugicrew init</code>');
  assert.ok(checkTry(d).includes('try.html: no install command'));
});

test('checkLearn wants a sidebar on Learn, none on explainers, a Learn item everywhere and no ADR links', () => {
  const d = tmp();
  const nav = '<a class="navbar__item navbar__link" href="/mugicrew/learn">Learn</a>';
  const side = '<div class="theme-doc-sidebar-container x"></div>';
  const page = (extra = '') => `<html><body>${nav}${extra}</body></html>`;
  for (const f of ['index', 'try', 'try/install']) put(d, f + '.html', page());
  put(d, 'learn.html', page(side));
  assert.deepEqual(checkLearn(d), []);
  put(d, 'learn.html', page());
  assert.deepEqual(checkLearn(d), ['learn.html: no sidebar']);
  put(d, 'learn.html', page(side + '<a href="/mugicrew/adr/0001-x">adr</a>'));
  assert.ok(checkLearn(d).some((e) => e.startsWith('learn.html: links to an ADR')));
  put(d, 'learn.html', page(side));
  put(d, 'try/install.html', page(side));
  assert.deepEqual(checkLearn(d), ['try/install.html: explainer page carries the Learn sidebar']);
  put(d, 'try/install.html', '<html></html>');
  assert.deepEqual(checkLearn(d), ['try/install.html: header has no Learn item']);
});

test('checkGlossary wants an anchored entry per kind, no ADR citation, and a built anchor', async () => {
  const { checkGlossary } = await import('./check-glossary.mjs');
  const md = '## Bead kinds\n\n- **Signal** — s.\n  - _Owner:_ Luffy\n  - _Structure:_ leaf\n';
  assert.deepEqual(checkGlossary('### Signal {#signal}\n', md, '<h3 id="signal">'), []);
  assert.deepEqual(checkGlossary(null, md, null), ['learn/bead-glossary.md is missing']);
  assert.deepEqual(checkGlossary('x ADR 0001', md, null), ['bead glossary has no entry for Signal', 'bead glossary cites an ADR']);
  assert.deepEqual(checkGlossary('### Signal {#signal}\n', md, '<h3>'), ['built bead glossary has no anchor #signal']);
});

test('checkLearn wants each diagram under its heading with a name and caption, no lens links, and the spine link', () => {
  const d = tmp();
  const nav = '<a class="navbar__item navbar__link" href="/mugicrew/learn">Learn</a>';
  const side = '<div class="theme-doc-sidebar-container x"></div>';
  const fig = (t, cap = '<figcaption>c</figcaption>', svg = '<svg aria-labelledby="t">') => `<figure>${svg}<title id="t">${t}: x</title></svg>${cap}</figure>`;
  const headings = {
    'learn/basic-concepts.html': ['The spine', 'Beads, kinds and crewmates', 'Land'],
    'learn/working-the-spine.html': ['3. Defog the Chart', '6. The Checkpoint and its Builds'],
  };
  const build = ({ skip, extra = {}, link = '<a href="/mugicrew/learn/basic-concepts#the-spine">Basic concepts</a>', cap, svg } = {}) => {
    for (const [page, hs] of Object.entries(headings)) {
      const body = hs.map((h) => {
        const dg = DIAGRAMS.find((x) => x.page === page && x.heading === h);
        return `<h2 class="anchor" id="x">${h}<a href="#x">#</a></h2><p>prose</p>` + (dg === skip ? '' : fig(dg.title, cap, svg));
      }).join('');
      put(d, page, `<html><body>${nav}${side}${body}${page.includes('spine') ? link : ''}${extra[page] ?? ''}</body></html>`);
    }
  };
  build();
  assert.deepEqual(checkLearn(d), []);
  for (const dg of DIAGRAMS) {
    build({ skip: dg });
    assert.deepEqual(checkLearn(d), [`${dg.page}: no ${dg.title} diagram under ${dg.heading}`]);
  }
  build({ cap: '' });
  assert.equal(checkLearn(d).length, 5);
  assert.ok(checkLearn(d).every((e) => e.endsWith('diagram without caption')));
  build({ svg: '<svg>' });
  assert.ok(checkLearn(d).every((e) => e.endsWith('diagram without title/aria-label')));
  build();
  // a figure under the wrong heading does not count
  put(d, 'learn/basic-concepts.html', `<html><body>${nav}${side}<h2>The spine</h2>${fig('Chain of succession')}<h2>Beads, kinds and crewmates</h2><h2>Land</h2></body></html>`);
  assert.ok(checkLearn(d).includes('learn/basic-concepts.html: no Membership versus ordering diagram under Beads, kinds and crewmates'));
  for (const l of ['workspace', 'framework', 'game']) {
    build({ extra: { 'learn/basic-concepts.html': `<a href="/mugicrew/${l}">x</a>` } });
    assert.deepEqual(checkLearn(d), ['learn/basic-concepts.html: links to a lens page']);
  }
  build({ link: '<a href="/mugicrew/framework">x</a>' });
  assert.deepEqual(checkLearn(d), ['learn/working-the-spine.html: links to a lens page', 'learn/working-the-spine.html: no link to learn/basic-concepts#the-spine']);
});
