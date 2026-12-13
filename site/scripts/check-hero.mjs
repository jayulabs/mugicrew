// Asserts the hero page at / carries the ADR 0506 composition in order: a main
// landmark wrapping the page body, the tagline, the short description, the
// open-source line, the Start learning and "or install it now" links, the
// hero-loop recording and the five one-liner headings; and that the lens doors,
// the spine figure and everything ADR 0506 retired (the install line, the Try it
// link to /try, the AI content disclosure line and ADR 0422's verb headings)
// stay out of the body.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { run } from './lib.mjs';

// Markers in document order: [name, test] where test finds the marker's index.
const link = (to, text) => (html) => {
  const m = new RegExp(`<a [^>]*href="[^"]*${to}/?"[^>]*>(?:(?!</a>).)*${text ?? ''}`, 's').exec(html);
  return m ? m.index : -1;
};
export const ONE_LINER_HEADINGS = [
  'Any idea is a Signal.',
  'The fog clears before the build.',
  'Agents build against your decisions.',
  'Any repository, any language.',
  'Runs on Claude Code.',
];
// ADR 0422's verb headings, retired by ADR 0506.
export const VERB_HEADINGS = [
  'Capture your ideas as signals.',
  'Chart the course and clear the fog.',
  'Let agents handle everything else.',
  'Work on any codebase.',
  'Use your existing code harness.',
];
// Retired marker: the page must not carry it.
export const DISCLOSURE = 'AI Content Disclosure: No generated text was used for any content on this page.';
const INSTALL_LINE = 'npm i -g @jayulabs/mugicrew';
const MARKERS = [
  ['main landmark', (h) => h.indexOf('<main')],
  ['tagline anchor', (h) => h.indexOf('id="what-it-is"')],
  ['short description', (h) => h.indexOf('mugicrew helps you build in your repository')],
  ['open-source line', (h) => h.indexOf('Free and open-source forever.')],
  ['link to Start learning', link('/learn', 'Start learning')],
  ['link to the full install guide', link('/try/install', 'or install it now')],
  ['recording spot', (h) => h.indexOf('data-recording="hero-loop"')],
  ...ONE_LINER_HEADINGS.map((t) => [`one-liner "${t}"`, (h) => h.indexOf(t)]),
];
const RETIRED_DOORS = ['/workspace', '/framework', '/game'];

// The page body between the shared navbar and footer, which keep their lens links.
function body(html) {
  const start = html.indexOf('main-wrapper');
  const end = html.indexOf('<footer');
  return html.slice(Math.max(start, 0), end < 0 ? html.length : end);
}

// The hero loop plays inline: a muted looping autoplaying MP4 with a poster,
// both files present in the build.
function checkVideo(dir, html) {
  const at = html.indexOf('data-recording="hero-loop"');
  const tag = at < 0 ? null : /<video\b[^>]*>/.exec(html.slice(at));
  if (!tag) return ['index.html: hero loop is not a video'];
  const errs = [];
  for (const attr of ['autoplay', 'loop', 'muted', 'playsinline']) {
    if (!new RegExp(`\\b${attr}\\b`).test(tag[0])) errs.push(`index.html: hero video lacks ${attr}`);
  }
  const src = /<source [^>]*src="[^"]*?\/(recordings\/[^"]+\.mp4)"/.exec(html.slice(at));
  const poster = /poster="[^"]*?\/(recordings\/[^"]+)"/.exec(tag[0]);
  if (!src) errs.push('index.html: hero video has no MP4 source');
  if (!poster) errs.push('index.html: hero video has no poster');
  for (const m of [src, poster]) {
    if (m && !fs.existsSync(path.join(dir, m[1]))) errs.push(`index.html: built file ${m[1]} is missing`);
  }
  return errs;
}

export function checkHero(dir) {
  const errs = [];
  const file = path.join(dir, 'index.html');
  if (!fs.existsSync(file)) return ['index.html: missing'];
  const html = fs.readFileSync(file, 'utf8');
  const page = body(html);
  let last = -1;
  for (const [name, find] of MARKERS) {
    const at = find(page);
    if (at < 0) errs.push(`index.html: no ${name}`);
    else if (at < last) errs.push(`index.html: ${name} is out of order`);
    else last = at;
  }
  errs.push(...checkVideo(dir, html));
  if (page.includes('id="doors"')) errs.push('index.html: lens doors are back');
  for (const to of RETIRED_DOORS) {
    if (link(to)(page) >= 0) errs.push(`index.html: link to ${to} is back`);
  }
  if (page.includes('class="chart-figure')) errs.push('index.html: spine figure is back');
  if (page.includes(INSTALL_LINE)) errs.push('index.html: install line is back');
  if (link('/try')(page) >= 0) errs.push('index.html: link to /try is back');
  if (page.includes(DISCLOSURE)) errs.push('index.html: AI content disclosure line is back');
  for (const t of VERB_HEADINGS) {
    if (page.includes(t)) errs.push(`index.html: verb heading "${t}" is back`);
  }
  return errs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'build');
  run(checkHero(dir), 'hero page carries the ADR 0506 composition in order');
}
