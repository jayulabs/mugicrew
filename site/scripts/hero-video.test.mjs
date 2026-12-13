import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { checkHero, ONE_LINER_HEADINGS, VERB_HEADINGS, DISCLOSURE } from './check-hero.mjs';

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'site-'));
const put = (d, f, s = '') => {
  fs.mkdirSync(path.dirname(path.join(d, f)), { recursive: true });
  fs.writeFileSync(path.join(d, f), s);
};

const GOOD_VIDEO_ATTRS = 'autoplay loop muted playsinline poster="/mugicrew/recordings/hero-loop.jpg"';
const MP4 = '/mugicrew/recordings/hero-loop.mp4';
const video = (attrs = GOOD_VIDEO_ATTRS, src = MP4) =>
  `<div data-recording="hero-loop"><video ${attrs}><source src="${src}" type="video/mp4"></video></div>`;
const DESCRIPTION = '<p>mugicrew helps you build in your repository with a well-defined process.</p>';
const OPEN_SOURCE = '<p>Free and open-source forever.</p>';
const LEARN = '<a href="/mugicrew/learn/">Start learning &rarr;</a>';
const INSTALL_LINK = '<a href="/mugicrew/try/install/">or install it now &rarr;</a>';
const CTAS = `<div>${LEARN}${INSTALL_LINK}</div>`;
const strip = (headings = ONE_LINER_HEADINGS) =>
  `<ul>${headings.map((h) => `<li><strong>${h}</strong><span>x</span></li>`).join('')}</ul>`;
const DISCLOSURE_LINE = `<p>${DISCLOSURE}</p>`;

// One hero page; each part can be swapped to build a broken variant.
const page = ({
  description = DESCRIPTION,
  openSource = OPEN_SOURCE,
  ctas = CTAS,
  recording = video(),
  oneLiners = strip(),
  extra = '',
} = {}) =>
  `<nav><a href="/mugicrew/workspace/">Workspace</a><a href="/mugicrew/try/install/">Install</a></nav><div class="main-wrapper"><main><h1>mugicrew</h1><p id="what-it-is">Build</p>${description}${openSource}${ctas}${recording}${oneLiners}${extra}</main></div><footer><a href="/mugicrew/game/">Game</a></footer>`;

function site(html, { built = true } = {}) {
  const d = tmp();
  if (built) {
    put(d, 'recordings/hero-loop.mp4');
    put(d, 'recordings/hero-loop.jpg');
  }
  put(d, 'index.html', html);
  return d;
}

test('checkHero accepts the composition in order', () => {
  assert.deepEqual(checkHero(site(page())), []);
});

test('checkHero wants the hero loop playing as a muted looping MP4 with a poster, files built', () => {
  const still = page({ recording: '<div data-recording="hero-loop"><span>soon</span></div>' });
  assert.ok(checkHero(site(still)).includes('index.html: hero loop is not a video'));
  const noAutoplay = page({ recording: video('loop muted playsinline poster="/mugicrew/recordings/hero-loop.jpg"') });
  assert.ok(checkHero(site(noAutoplay)).includes('index.html: hero video lacks autoplay'));
  const unbuilt = checkHero(site(page(), { built: false }));
  assert.ok(unbuilt.includes('index.html: built file recordings/hero-loop.mp4 is missing'));
  assert.ok(unbuilt.includes('index.html: built file recordings/hero-loop.jpg is missing'));
});

test('checkHero fails on retired doors and spine', () => {
  assert.ok(checkHero(site(page({ extra: '<a href="/mugicrew/workspace/">Course 01</a>' }))).includes('index.html: link to /workspace is back'));
  assert.ok(checkHero(site(page({ extra: '<div id="doors"></div>' }))).includes('index.html: lens doors are back'));
  assert.ok(checkHero(site(page({ extra: '<svg class="chart-figure"></svg>' }))).includes('index.html: spine figure is back'));
});

test('checkHero wants a main landmark around the page body', () => {
  const noMain = page().replace('<main>', '<div>').replace('</main>', '</div>');
  assert.ok(checkHero(site(noMain)).includes('index.html: no main landmark'));
});

test('checkHero fails on a missing or misplaced Learn link', () => {
  assert.ok(checkHero(site(page({ ctas: INSTALL_LINK }))).includes('index.html: no link to Start learning'));
  const afterRecording = page({ ctas: '', recording: video() + CTAS });
  assert.ok(checkHero(site(afterRecording)).includes('index.html: recording spot is out of order'));
});

test('checkHero wants the hero parts and the five one-liners in order', () => {
  assert.ok(checkHero(site(page({ ctas: INSTALL_LINK + LEARN }))).some((e) => e.includes('out of order')));
  assert.ok(checkHero(site(page({ description: '' }))).includes('index.html: no short description'));
  assert.ok(checkHero(site(page({ openSource: '' }))).includes('index.html: no open-source line'));
  assert.ok(checkHero(site(page({ ctas: LEARN }))).includes('index.html: no link to the full install guide'));
  assert.ok(checkHero(site(page({ oneLiners: strip(ONE_LINER_HEADINGS.slice(1)) }))).some((e) => e.startsWith('index.html: no one-liner')));
  const reversed = page({ oneLiners: strip([...ONE_LINER_HEADINGS].reverse()) });
  assert.ok(checkHero(site(reversed)).some((e) => e.includes('is out of order')));
  assert.ok(checkHero(site('<p id="what-it-is"></p>')).includes('index.html: no short description'));
});

test('checkHero fails when a retired element comes back', () => {
  const install = checkHero(site(page({ extra: '<code>npm i -g @jayulabs/mugicrew</code>' })));
  assert.ok(install.includes('index.html: install line is back'));
  const tryLink = checkHero(site(page({ extra: '<a href="/mugicrew/try">Try it &rarr;</a>' })));
  assert.ok(tryLink.includes('index.html: link to /try is back'));
  assert.ok(checkHero(site(page({ extra: DISCLOSURE_LINE }))).includes('index.html: AI content disclosure line is back'));
  for (const h of VERB_HEADINGS) {
    assert.ok(checkHero(site(page({ extra: `<h2>${h}</h2>` }))).includes(`index.html: verb heading "${h}" is back`));
  }
  assert.deepEqual(checkHero(site(page())), []); // /try/install alone is fine, and the navbar's Install is outside the body
});
