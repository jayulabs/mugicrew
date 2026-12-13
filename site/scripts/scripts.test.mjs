import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { check, LEARN_ROUTES } from './check-build.mjs';
import { scan } from './denylist.mjs';
import { checkStyle } from './check-style.mjs';
import { calloutErrors, checkLearn, landingErrors, stepperErrors, CALLOUT_FIGS, STEPPERS, STILL_STEPPERS, DIAGRAMS } from './check-learn.mjs';

const manifest = JSON.parse(fs.readFileSync(path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'recording-kit', 'snapshots.json'), 'utf8'));
// The built file of a route: the landing page is index.html, every other page <route>/index.html.
const pageFile = (route) => (route === 'index' ? 'index.html' : route + '/index.html');
const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'site-'));
const put = (d, f, s = '') => {
  fs.mkdirSync(path.dirname(path.join(d, f)), { recursive: true });
  fs.writeFileSync(path.join(d, f), s);
};

test('check flags a missing route and an extra page', () => {
  const d = tmp();
  for (const f of ['index.html', ...LEARN_ROUTES, '404.html']) put(d, f);
  put(d, 'README.html');
  const errs = check(d);
  assert.deepEqual(errs.sort(), ['missing route page try/install/index.html', 'unexpected page README.html']);
});

test('check flags a page built as <route>.html instead of <route>/index.html', () => {
  const d = tmp();
  for (const f of ['index.html', 'try/install/index.html', ...LEARN_ROUTES.filter((r) => r !== 'learn/troubleshooting/index.html'), '404.html', 'learn/troubleshooting.html']) put(d, f);
  assert.deepEqual(check(d).sort(), ['missing route page learn/troubleshooting/index.html', 'unexpected page learn/troubleshooting.html']);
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
  const page = (extra = '', left = ['Learn', 'Install']) => `<html><head><link rel="icon" href="/mugicrew/img/compass-rose.svg">${extra}</head><body>${nav(left)}<footer class="footer"><a href="https://github.com/jayulabs/mugicrew">GitHub</a><a href="${NPM}">npm</a></footer></body></html>`;
  for (const f of ['index', 'try/install', 'learn', 'learn/tutorial/triage', 'learn/troubleshooting', 'learn/bead-glossary', 'learn/cli-verbs']) put(d, pageFile(f), page());
  assert.deepEqual(checkStyle(d), []);
  put(d, 'try/install/index.html', page('<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Fraunces">'));
  put(d, 'assets/a.css', '@font-face{src:url(https://cdn.example.com/f.woff2)}');
  put(d, 'learn/index.html', '<html><head></head><body></body></html>');
  const errs = checkStyle(d);
  assert.ok(errs.some((e) => e.startsWith('try/install/index.html: third-party load')));
  assert.ok(errs.some((e) => e.startsWith('assets/a.css: third-party load')));
  assert.ok(errs.includes('learn/index.html: no header'));
  put(d, 'index.html', page().replaceAll(NPM, 'https://www.npmjs.com/package/mugicrew'));
  const wrong = checkStyle(d);
  assert.ok(wrong.some((e) => e.startsWith('index.html: header has no link')));
  assert.ok(wrong.some((e) => e.startsWith('index.html: footer has no link')));
  assert.ok(errs.includes('learn/index.html: no footer'));
  assert.ok(errs.includes('learn/index.html: favicon is not the compass rose'));
});

test('checkStyle wants the left header items to be exactly Learn then Install', () => {
  const d = tmp();
  const NPM = 'https://www.npmjs.com/package/@jayulabs/mugicrew';
  const nav = (left) => `<nav class="navbar"><div class="navbar__items">${left.map((l) => `<a class="navbar__item navbar__link" href="/x">${l}</a>`).join('')}</div><div class="navbar__items navbar__items--right"><a class="navbar__item navbar__link" href="${NPM}">npm</a></div></nav>`;
  const page = (left) => `<html><head><link rel="icon" href="/mugicrew/img/compass-rose.svg"></head><body>${nav(left)}<footer class="footer"><a href="https://github.com/jayulabs/mugicrew">GitHub</a><a href="${NPM}">npm</a></footer></body></html>`;
  put(d, 'try/install/index.html', page(['Learn', 'Install']));
  assert.deepEqual(checkStyle(d), []);
  put(d, 'try/install/index.html', page(['Workspace', 'Learn', 'Install']));
  assert.ok(checkStyle(d).some((e) => e.startsWith('try/install/index.html: header left items')));
  put(d, 'try/install/index.html', page(['Install', 'Learn']));
  assert.ok(checkStyle(d).some((e) => e.startsWith('try/install/index.html: header left items')));
  put(d, 'try/install/index.html', page(['Learn', 'Try it']));
  assert.ok(checkStyle(d).some((e) => e.startsWith('try/install/index.html: header left items')));
});

const landingHtml = ({ doors = true, cols = true } = {}) => {
  const a = (to, c = '') => `<a ${c ? `class="${c}" ` : ''}href="/mugicrew${to}">x</a>`;
  const route = (r) => '/' + r.replace(/index\.html$/, '');
  const group = (name, rs) => `<section class="learn-columns__col"><h3>${name}</h3><ul>${rs.map((r) => `<li>${a(route(r))}</li>`).join('')}</ul></section>`;
  const learn = LEARN_ROUTES.filter((r) => r !== 'learn/index.html');
  return (doors ? a('/learn/tutorial/set-up-to-follow-along/', 'learn-door') + a('/learn/tutorial/meet-the-tui/', 'learn-door') : '') +
    (cols ? group('Tutorial', learn.filter((r) => r.startsWith('learn/tutorial/'))) + group('Going further', learn.filter((r) => r.startsWith('learn/going-further/'))) + group('Reference', learn.filter((r) => !/^learn\/(tutorial|going-further)\//.test(r))) : '');
};

test('checkLearn wants a sidebar on Learn, none on explainers, a Learn item everywhere and no ADR links', () => {
  const d = tmp();
  const nav = '<a class="navbar__item navbar__link" href="/mugicrew/learn/">Learn</a>';
  const side = '<div class="theme-doc-sidebar-container x"></div>';
  const next = '<a class="pagination-nav__link pagination-nav__link--next" href="/mugicrew/learn/tutorial/set-up-to-follow-along/">x</a>';
  const page = (extra = '') => `<html><body>${nav}${extra}</body></html>`;
  for (const f of ['index', 'try/install']) put(d, pageFile(f), page());
  put(d, 'learn/index.html', page(side + next + landingHtml()));
  assert.deepEqual(checkLearn(d), []);
  put(d, 'learn/index.html', page(next + landingHtml()));
  assert.deepEqual(checkLearn(d), ['learn/index.html: no sidebar']);
  put(d, 'learn/index.html', page(side + next + landingHtml() + '<a href="/mugicrew/adr/0001-x">adr</a>'));
  assert.ok(checkLearn(d).some((e) => e.startsWith('learn/index.html: links to an ADR')));
  put(d, 'learn/index.html', page(side + next + landingHtml()));
  put(d, 'try/install/index.html', page(side));
  assert.deepEqual(checkLearn(d), ['try/install/index.html: explainer page carries the Learn sidebar']);
  put(d, 'try/install/index.html', '<html></html>');
  assert.deepEqual(checkLearn(d), ['try/install/index.html: header has no Learn item']);
});

test('checkGlossary wants an anchored entry per kind, no ADR citation, and a built anchor', async () => {
  const { checkGlossary } = await import('./check-glossary.mjs');
  const md = '## Bead kinds\n\n- **Signal** — s.\n  - _Owner:_ Luffy\n  - _Structure:_ leaf\n';
  assert.deepEqual(checkGlossary('### Signal {#signal}\n', md, '<h3 id="signal">'), []);
  assert.deepEqual(checkGlossary(null, md, null), ['learn/bead-glossary.md is missing']);
  assert.deepEqual(checkGlossary('x ADR 0001', md, null), ['bead glossary has no entry for Signal', 'bead glossary cites an ADR']);
  assert.deepEqual(checkGlossary('### Signal {#signal}\n', md, '<h3>'), ['built bead glossary has no anchor #signal']);
});

test('checkLearn flags SurfaceTabs markup, a TUTORIAL- link and pagination out of order', () => {
  const d = tmp();
  const nav = '<a class="navbar__item navbar__link" href="/mugicrew/learn/">Learn</a>';
  const side = '<div class="theme-doc-sidebar-container x"></div>';
  const link = (kind, to) => `<a class="pagination-nav__link pagination-nav__link--${kind}" href="/mugicrew${to}">x</a>`;
  const order = LEARN_ROUTES.filter((r) => r === 'learn/index.html' || /^learn\/(tutorial|going-further)\//.test(r)).map((r) => '/' + r.replace(/index\.html$/, ''));
  const stillList = JSON.parse(fs.readFileSync(new URL('../recording-kit/stills.json', import.meta.url), 'utf8')).stills;
  const build = ({ extra = {}, pag = {}, noCallouts = false } = {}) => {
    for (const f of ['index', 'try/install']) put(d, pageFile(f), `<html><body>${nav}</body></html>`);
    for (const r of LEARN_ROUTES) {
      if (r === 'learn/index.html') extra[r] = (extra[r] ?? '') + landingHtml();
      for (const x of DIAGRAMS) if (r === x.page) extra[r] = (extra[r] ?? '') + `<h2>${x.heading}</h2><figure><svg aria-labelledby="a"><title id="a">${x.title}</title></svg><figcaption>c</figcaption></figure>`;
      for (const x of STEPPERS) {
        if (r !== x.page) continue;
        const n = manifest.figures.filter((f) => f.stepper === x.stepper).length;
        extra[r] = (extra[r] ?? '') + `<div class="stp-stacked" data-stepper="${x.stepper}">${Array.from({ length: n }, (_, i) => `<figure class="snap"><div class="snap-frame"><div>x</div></div><figcaption><span class="stp-num">${i + 1}/${n}</span> c</figcaption></figure>`).join('')}</div>`;
      }
      for (const x of CALLOUT_FIGS) {
        if (r === x.page && !noCallouts) extra[r] = (extra[r] ?? '') + manifest.figures.find((f) => f.name === x.figure).callouts.map((c) => `<span data-callout="${c.label}">c</span>`).join('');
      }
      for (const x of STILL_STEPPERS) {
        if (r !== x.page) continue;
        const n = stillList.filter((f) => f.stepper === x.stepper).length;
        extra[r] = (extra[r] ?? '') + `<div class="stp-stacked" data-stepper="${x.stepper}">${Array.from({ length: n }, (_, i) => `<figure class="snap"><div class="snap-frame"><div>x</div></div><figcaption><span class="stp-num">${i + 1}/${n}</span> c</figcaption></figure>`).join('')}</div>`;
      }
      const at = order.indexOf('/' + r.replace(/index\.html$/, ''));
      const links = r in pag ? pag[r] : at < 0 ? '' : (at > 0 ? link('prev', order[at - 1]) : '') + (at < order.length - 1 ? link('next', order[at + 1]) : '');
      put(d, r, `<html><body>${nav}${side}${extra[r] ?? ''}<nav class="pagination-nav">${links}</nav></body></html>`);
    }
    put(d, '404.html', '<html></html>');
  };
  build();
  assert.deepEqual(checkLearn(d), []);
  build({ noCallouts: true });
  assert.deepEqual(checkLearn(d), ['learn/tutorial/track-your-checkpoint-to-its-land/index.html: figure exec-landing lacks callouts Actionable, Live, Specs, Checkpoints, Initiatives, No Initiative']);
  build({ extra: { 'learn/tutorial/triage/index.html': '<div role="tablist"></div>' } });
  assert.deepEqual(checkLearn(d), ['learn/tutorial/triage/index.html: carries SurfaceTabs markup']);
  build({ extra: { 'learn/cli-verbs/index.html': '<a href="/mugicrew/learn/tutorial/TUTORIAL-6/">x</a>' } });
  assert.deepEqual(checkLearn(d), ['learn/cli-verbs/index.html: links to a TUTORIAL- placeholder']);
  build({ extra: { 'learn/tutorial/triage/index.html': '<p>Usopp reads what he found.</p><pre>he</pre>' } });
  assert.deepEqual(checkLearn(d), ['learn/tutorial/triage/index.html: refers to a crewmate with the pronoun "he"']);
  build({ extra: { 'learn/tutorial/triage/index.html': '<p>[snapshot: the Graph tab]</p>' } });
  assert.ok(checkLearn(d).some((e) => e.startsWith('learn/tutorial/triage/index.html: carries an unfilled placeholder')));
  for (const bad of ['[recording: Robin]', '[diagram: x]', '[measured time]', '[session stepper: x]']) {
    build({ extra: { 'learn/going-further/initiatives/index.html': `<p>${bad}</p>` } });
    assert.ok(checkLearn(d).some((e) => e.startsWith('learn/going-further/initiatives/index.html: carries an unfilled placeholder')), bad);
  }
  build({ extra: { 'learn/tutorial/triage/index.html': '<div class="stp-stacked"><figure><figcaption><span class="stp-num">1/1</span> c</figcaption></figure></div>' } });
  assert.ok(checkLearn(d).some((e) => e.includes('learn/tutorial/triage/index.html: stepper')));
  build({ extra: { 'learn/tutorial/the-spec-and-the-checkpoint/index.html': '<p>[snapshot: later section]</p>' } });
  assert.equal(checkLearn(d).length, 1);
  build({ extra: { 'learn/tutorial/run-what-you-built/index.html': '<p>[snapshot: the finished app]</p>' } });
  assert.equal(checkLearn(d).length, 1); // section 10 is filled by the reference run too
  build({ pag: { 'learn/troubleshooting/index.html': link('next', '/learn/tutorial/triage/') } });
  assert.equal(checkLearn(d).length, 1);
  assert.match(checkLearn(d)[0], /^learn\/troubleshooting\/index\.html: pagination is /);
  build({ pag: { 'learn/going-further/third-party-support/index.html': link('prev', order.at(-2)) + link('next', '/learn/troubleshooting/') } });
  assert.equal(checkLearn(d).length, 1);
  build({ pag: { 'learn/index.html': '' } });
  assert.match(checkLearn(d)[0], /^learn\/index\.html: pagination is /);
});

test('landingErrors wants both doors and the three page columns', () => {
  assert.deepEqual(landingErrors(landingHtml()), []);
  assert.deepEqual(landingErrors(landingHtml({ doors: false })), ['learn/index.html: no Follow along door to section 0', 'learn/index.html: no Just read door to section 1']);
  assert.ok(landingErrors(landingHtml({ cols: false })).includes('learn/index.html: 0 page columns, want 3'));
  assert.ok(landingErrors(landingHtml().replace('<li><a href="/mugicrew/learn/troubleshooting/">x</a></li>', '')).includes('learn/index.html: Reference column does not list /learn/troubleshooting/'));
});

test('checkLearn wants each to-do diagram under its heading with title, aria-label and caption, and no [diagram: placeholder', () => {
  const d = tmp();
  const nav = '<a class="navbar__item navbar__link" href="/mugicrew/learn/">Learn</a>';
  const side = '<div class="theme-doc-sidebar-container x"></div>';
  const fig = (t, cap = '<figcaption>c</figcaption>', aria = ' aria-labelledby="a"') => `<figure><svg${aria}><title id="a">${t} x</title></svg>${cap}</figure>`;
  const put1 = (x, figure) => put(d, x.page, `<html><body>${nav}${side}<h2>${x.heading}</h2>${figure}<h2>Next</h2></body></html>`);
  for (const x of DIAGRAMS) put1(x, fig(x.title));
  const diag = (errs) => errs.filter((e) => /diagram|heading/.test(e));
  assert.deepEqual(diag(checkLearn(d)), []);
  put1(DIAGRAMS[0], fig(DIAGRAMS[0].title, ''));
  assert.deepEqual(diag(checkLearn(d)), [`${DIAGRAMS[0].page}: ${DIAGRAMS[0].title} diagram without caption`]);
  put1(DIAGRAMS[0], fig(DIAGRAMS[0].title, undefined, ''));
  assert.deepEqual(diag(checkLearn(d)), [`${DIAGRAMS[0].page}: ${DIAGRAMS[0].title} diagram without title/aria-label`]);
  put1(DIAGRAMS[0], '<p>[diagram: the spine]</p>');
  assert.ok(checkLearn(d).some((e) => /unfilled placeholder/.test(e)));
});

test('stepperErrors wants every step as a numbered figure with a caption', () => {
  const fig = (k, n, cap) => `<figure class="snap"><div class="snap-frame"><div>x</div></div><figcaption><span class="stp-num">${k}<!-- -->/<!-- -->${n}</span> <!-- -->${cap}</figcaption></figure>`;
  const ok = `<div class="stp-stacked">${fig(1, 2, 'a')}${fig(2, 2, 'b')}</div>`;
  assert.deepEqual(stepperErrors(ok, 'p.html'), []);
  assert.deepEqual(stepperErrors(`<div class="stp-stacked">${fig(1, 2, 'a')}${fig(1, 2, 'b')}</div>`, 'p.html'), ['p.html: stepper step 2 is not numbered 2/2']);
  assert.deepEqual(stepperErrors(`<div class="stp-stacked">${fig(1, 2, 'a')}${fig(2, 2, '').replace('</span> ', '</span>')}</div>`, 'p.html'), ['p.html: stepper step 2 has no caption']);
});

test('calloutErrors wants every callout of an annotated figure in the built page', () => {
  const co = [{ row: 4, label: 'Actionable' }, { row: 7, label: 'Live' }];
  const html = '<span data-callout="Actionable">a</span><span data-callout="Live">b</span>';
  assert.deepEqual(calloutErrors(html, 'p.html', 'f', co), []);
  assert.deepEqual(calloutErrors('<span data-callout="Live">', 'p.html', 'f', co), ['p.html: figure f lacks callouts Actionable']);
});

test('check flags an internal page link without its trailing slash, naming page and link', () => {
  const a = (h) => `<a href="${h}">x</a>`;
  const d = tmp();
  for (const f of ['index.html', 'try/install/index.html', ...LEARN_ROUTES, '404.html']) put(d, f);
  put(d, 'try/install/index.html', a('/mugicrew/learn/tutorial/triage'));
  assert.deepEqual(check(d), ['try/install/index.html: internal link without trailing slash /mugicrew/learn/tutorial/triage']);
  put(d, 'try/install/index.html', a('/mugicrew/learn#x'));
  assert.deepEqual(check(d), ['try/install/index.html: internal link without trailing slash /mugicrew/learn#x']);
});

test('check passes slashed page, asset, external and bare-fragment links, and a slashed link with a fragment', () => {
  const d = tmp();
  for (const f of ['index.html', 'try/install/index.html', ...LEARN_ROUTES, '404.html']) put(d, f);
  put(
    d,
    'index.html',
    ['/mugicrew/learn/', '/mugicrew/learn/#x', '/mugicrew/', '/mugicrew/img/logo.svg', '/mugicrew/assets/js/main.abc.js', 'https://example.com/learn', '//cdn.example.com/x', '#top', 'mailto:a@b.c']
      .map((h) => `<a href='${h}'>x</a><link href="${h}">`)
      .join(''),
  );
  assert.deepEqual(check(d), []);
});
