// Asserts the Learn section's frame: every /learn page carries the sidebar,
// no Learn page carries SurfaceTabs markup or a TUTORIAL- link, no page a [snapshot:/[diagram:/[recording: placeholder or unfilled measured figure, pagination runs landing → 0…10 → G1–G3 and Reference pages carry none,
// the explainer pages carry none, the header has a Learn item on every route,
// and no Learn page links to an ADR or crew-doc path.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ROUTES, LEARN_ROUTES, htmlPages } from './check-build.mjs';
import { run } from './lib.mjs';
import { noiseErrors } from '../recording-kit/session.mjs';

const SIDEBAR = /<[a-z]+[^>]*class="[^"]*theme-doc-sidebar-container/;
const LEARN_ITEM = /<a[^>]*class="[^"]*navbar__link[^"]*"[^>]*href="[^"]*\/learn\/?"[^>]*>\s*Learn\s*<\/a>/;
const FORBIDDEN_LINK = /href="[^"]*(?:\/docs\/adr\/|\/adr\/\d|crewdocs)[^"]*"/;

// The five diagrams Learn draws for the to-do example, each under its section's <h2>.
export const DIAGRAMS = [
  { page: 'learn/tutorial/meet-the-tui/index.html', heading: 'The Signal', title: 'The spine' },
  { page: 'learn/tutorial/survey-the-fog/index.html', heading: 'What the Survey left', title: 'Fog on the to-do Chart' },
  { page: 'learn/tutorial/approve-and-land-the-chart/index.html', heading: 'Watch the Chart land', title: 'Branch topology' },
  { page: 'learn/tutorial/the-spec-and-the-checkpoint/index.html', heading: 'The Checkpoint and its Builds', title: 'Checkpoint lifecycle' },
  { page: 'learn/tutorial/run-what-you-built/index.html', heading: 'What you walked', title: 'The walked chain' },
];

// The section under `heading`: from its <h2> to the next <h2>, or null.
function section(html, heading) {
  const m = new RegExp(`<h2\\b[^>]*>${heading.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?:<|$)`).exec(html);
  if (!m) return null;
  const rest = html.slice(m.index + m[0].length);
  const n = rest.search(/<h2\b/);
  return n < 0 ? rest : rest.slice(0, n);
}

// The header is asserted elsewhere; only the page body is searched.
const LENS_LINK = /href="[^"]*\/(?:workspace|framework|game)\/?(?:[#?"][^"]*)?"/;
const SURFACE_TABS = /role="tablist"|class="[^"]*\btabs-container\b/;
const PRONOUN = /\b(?:he|him|his|she|her)\b/i;
const TUTORIAL_LINK = /href="[^"]*TUTORIAL-[^"]*"/;
// [snapshot:/[diagram:/[recording: drafts, other bracketed figure drafts, and measured-figure markers.
export const UNFILLED = [/\[(?:snapshot|diagram|recording|session stills?|session stepper|finding)\b/, /\[measured\b/, /\[(?:Go version|plan name|usage window)\b/];
const PAGINATION_LINK = /<a\b[^>]*class="[^"]*\bpagination-nav__link--(prev|next)\b[^"]*"[^>]*href="([^"]*)"|<a\b[^>]*href="([^"]*)"[^>]*class="[^"]*\bpagination-nav__link--(prev|next)\b[^"]*"/g;

// The reading order: the landing page, sections 0-10, then G1-G3. Every other Learn page is Reference.
const ORDER = ['learn/index.html', ...LEARN_ROUTES.filter((r) => r.startsWith('learn/tutorial/') || r.startsWith('learn/going-further/'))];
const routeOf = (r) => '/' + r.replace(/index\.html$/, '');

// The page's previous and next hrefs, with the site's base path removed.
function pagination(html) {
  const out = {};
  for (const m of html.matchAll(PAGINATION_LINK)) out[m[1] ?? m[4]] = (m[2] ?? m[3]).replace(/^\/mugicrew(?=\/)/, '');
  return out;
}

// The landing page's doors and its three columns of pages.
const hrefs = (html) => [...html.matchAll(/<a\b[^>]*href="([^"]*)"/g)].map((m) => m[1].replace(/^\/mugicrew(?=\/)/, ''));
const DOOR = (html, to) => new RegExp(`<a\\b[^>]*class="[^"]*\\blearn-door\\b[^"]*"[^>]*href="(?:/mugicrew)?${to}"|<a\\b[^>]*href="(?:/mugicrew)?${to}"[^>]*class="[^"]*\\blearn-door\\b`).test(html);

export function landingErrors(html) {
  const errs = [];
  if (!DOOR(html, '/learn/tutorial/set-up-to-follow-along/')) errs.push('learn/index.html: no Follow along door to section 0');
  if (!DOOR(html, '/learn/tutorial/meet-the-tui/')) errs.push('learn/index.html: no Just read door to section 1');
  const cols = [...html.matchAll(/<section\b[^>]*class="[^"]*\blearn-columns__col\b[^"]*"[^>]*>([\s\S]*?)<\/section>/g)].map((m) => m[1]);
  if (cols.length !== 3) errs.push(`learn/index.html: ${cols.length} page columns, want 3`);
  const want = [
    ['Tutorial', LEARN_ROUTES.filter((r) => r.startsWith('learn/tutorial/'))],
    ['Going further', LEARN_ROUTES.filter((r) => r.startsWith('learn/going-further/'))],
    ['Reference', LEARN_ROUTES.filter((r) => r !== 'learn/index.html' && !/^learn\/(tutorial|going-further)\//.test(r))],
  ];
  want.forEach(([name, routes], i) => {
    if (!cols[i]) return;
    if (!new RegExp(`<h3[^>]*>\\s*${name}\\s*<`).test(cols[i])) errs.push(`learn/index.html: column ${i + 1} is not ${name}`);
    const got = hrefs(cols[i]);
    for (const r of routes) if (!got.includes(routeOf(r))) errs.push(`learn/index.html: ${name} column does not list ${routeOf(r)}`);
  });
  return errs;
}

// Group 1 is the stepper's name (data-stepper), group 2 its figures.
const STACKED = /<div class="stp-stacked"(?: data-stepper="([^"]*)")?>((?:\s*<figure\b[\s\S]*?<\/figure>)+)\s*<\/div>/g; // a stacked (no-JS) stepper

const withoutComments = (html) => html.replace(/<!--[\s\S]*?-->/g, '');
const recordingKit = (file) => path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'recording-kit', file);

// The figure count of the page's stacked stepper called `name`, or null when the page has none.
const stackedCount = (html, name) => {
  const m = [...withoutComments(html).matchAll(STACKED)].find((x) => x[1] === name);
  return m ? (m[0].match(/<figure\b/g) ?? []).length : null;
};

// Every stepper in the page's server-rendered HTML holds each of its steps as a numbered figure
// with a caption: "k/n" for k = 1..n, in order.
export function stepperErrors(rendered, page) {
  const html = withoutComments(rendered); // React's text-node separators
  const errs = [];
  for (const [, , body] of html.matchAll(STACKED)) {
    const figs = body.match(/<figure\b[\s\S]*?<\/figure>/g) ?? [];
    figs.forEach((f, i) => {
      const num = f.match(/class="stp-num">\s*(\d+)\/(\d+)\s*</);
      if (!num || Number(num[1]) !== i + 1 || Number(num[2]) !== figs.length) errs.push(`${page}: stepper step ${i + 1} is not numbered ${i + 1}/${figs.length}`);
      if (!/<figcaption>\s*<span class="stp-num">[^<]*<\/span>\s*[^\s<]/.test(f)) errs.push(`${page}: stepper step ${i + 1} has no caption`);
    });
    if (figs.length < 2) errs.push(`${page}: stepper holds ${figs.length} figures`);
  }
  return errs;
}

// The annotated snapshots: a built page must carry each callout its manifest entry names, in order.
export const CALLOUT_FIGS = [{ page: 'learn/tutorial/track-your-checkpoint-to-its-land/index.html', figure: 'exec-landing' }];

export function calloutErrors(rendered, page, figure, callouts) {
  const got = [...rendered.matchAll(/data-callout="([^"]*)"/g)].map((m) => m[1]);
  const want = callouts.map((c) => c.label);
  return want.length === 0 || want.every((l) => got.includes(l)) ? [] : [`${page}: figure ${figure} lacks callouts ${want.filter((l) => !got.includes(l)).join(', ')}`];
}

// Learn pages that carry a stepper, and its step count in the kit's manifest.
export const STEPPERS = [
  { page: 'learn/tutorial/start-the-loop/index.html', stepper: 'grilling-row' },
  { page: 'learn/tutorial/track-your-checkpoint-to-its-land/index.html', stepper: 'checkpoint-word' },
];

// Session-still steppers (stills.json): page and stepper name; each must render all its steps.
export const STILL_STEPPERS = [
  { page: 'learn/tutorial/triage/index.html', stepper: 'triage-stepper' },
  { page: 'learn/tutorial/survey-the-fog/index.html', stepper: 'survey' },
  { page: 'learn/tutorial/start-the-loop/index.html', stepper: 'grilling-session' },
  { page: 'learn/tutorial/start-the-loop/index.html', stepper: 'prototype' },
  { page: 'learn/tutorial/approve-and-land-the-chart/index.html', stepper: 'chart-approval' },
  { page: 'learn/tutorial/approve-the-checkpoint/index.html', stepper: 'checkpoint-approval' },
];

export function checkLearn(dir) {
  const errs = [];
  const read = (r) => {
    const file = path.join(dir, r);
    return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null;
  };
  // Explainer routes (the landing page and the install guide) carry no sidebar.
  for (const r of ROUTES) {
    const html = read(r);
    if (html !== null && SIDEBAR.test(html)) errs.push(`${r}: explainer page carries the Learn sidebar`);
  }
  for (const r of [...ROUTES, ...LEARN_ROUTES]) {
    const html = read(r);
    if (html !== null && !LEARN_ITEM.test(html)) errs.push(`${r}: header has no Learn item`);
  }
  for (const r of LEARN_ROUTES) {
    const html = read(r);
    if (html === null) continue;
    if (!SIDEBAR.test(html)) errs.push(`${r}: no sidebar`);
  }
  for (const f of htmlPages(dir)) {
    if (!f.startsWith('learn')) continue;
    const m = fs.readFileSync(path.join(dir, f), 'utf8').match(FORBIDDEN_LINK);
    if (m) errs.push(`${f}: links to an ADR or crew-doc path ${m[0]}`);
  }
  for (const f of htmlPages(dir)) {
    if (f.startsWith('learn') && LENS_LINK.test(fs.readFileSync(path.join(dir, f), 'utf8').replace(/<nav\b[^>]*navbar[\s\S]*?<\/nav>/, ''))) errs.push(`${f}: links to a lens page`);
  }
  for (const f of htmlPages(dir)) {
    if (!f.startsWith('learn')) continue;
    const html = fs.readFileSync(path.join(dir, f), 'utf8');
    if (SURFACE_TABS.test(html)) errs.push(`${f}: carries SurfaceTabs markup`);
    if (TUTORIAL_LINK.test(html)) errs.push(`${f}: links to a TUTORIAL- placeholder`);
  }
  // No built Learn page keeps a draft placeholder or an unfilled measured-figure marker.
  for (const f of htmlPages(dir)) {
    if (!f.startsWith('learn')) continue;
    const text = withoutComments(fs.readFileSync(path.join(dir, f), 'utf8'));
    for (const re of UNFILLED) if (re.test(text)) errs.push(`${f}: carries an unfilled placeholder ${re}`);
  }
  // Crewmates are referred to without pronouns: no tutorial or going-further page's prose carries one.
  // The generated bead glossary is the domain GLOSSARY.md verbatim, so it is not held to this.
  for (const f of htmlPages(dir)) {
    if (!/^learn\/(?:tutorial|going-further)\//.test(f)) continue;
    const prose = fs.readFileSync(path.join(dir, f), 'utf8').replace(/<(script|style|pre|code|svg)\b[\s\S]*?<\/\1>/g, ' ').replace(/<!--[\s\S]*?-->/g, ' ').replace(/<[^>]*>/g, ' ');
    const m = prose.match(PRONOUN);
    if (m) errs.push(`${f}: refers to a crewmate with the pronoun "${m[0]}"`);
  }
  for (const { page, heading, title } of DIAGRAMS) {
    const html = read(page);
    if (html === null) continue;
    const sec = section(html, heading);
    if (sec === null) { errs.push(`${page}: missing heading ${heading}`); continue; }
    const fig = (sec.match(/<figure\b[\s\S]*?<\/figure>/g) ?? []).find((f) => f.includes(`>${title}`));
    if (!fig) { errs.push(`${page}: no ${title} diagram under ${heading}`); continue; }
    if (!/<svg[^>]*aria-labelledby=/.test(fig) || !/<title[^>]*>[^<]+<\/title>/.test(fig)) errs.push(`${page}: ${title} diagram without title/aria-label`);
    if (!/<figcaption>[^<]+<\/figcaption>/.test(fig)) errs.push(`${page}: ${title} diagram without caption`);
  }
  const manifest = JSON.parse(fs.readFileSync(recordingKit('snapshots.json'), 'utf8'));
  for (const { page, stepper } of STEPPERS) {
    const html = read(page);
    if (html === null) continue;
    const want = manifest.figures.filter((f) => f.stepper === stepper).length;
    const got = stackedCount(html, stepper) ?? 0;
    if (got !== want) errs.push(`${page}: stepper ${stepper} renders ${got} figures, want ${want}`);
    errs.push(...stepperErrors(html, page));
  }
  for (const { page, figure } of CALLOUT_FIGS) {
    const html = read(page);
    if (html === null) continue;
    errs.push(...calloutErrors(html, page, figure, manifest.figures.find((f) => f.name === figure)?.callouts ?? []));
  }
  const stills = JSON.parse(fs.readFileSync(recordingKit('stills.json'), 'utf8')).stills;
  for (const { page, stepper } of STILL_STEPPERS) {
    const html = read(page);
    if (html === null) continue;
    const want = stills.filter((s) => s.stepper === stepper).length;
    if (stackedCount(html, stepper) !== want) errs.push(`${page}: no stepper ${stepper} of ${want} figures`);
    errs.push(...stepperErrors(html, page));
  }
  const landing = read('learn/index.html');
  if (landing !== null) errs.push(...landingErrors(landing));
  for (const r of LEARN_ROUTES) {
    const html = read(r);
    if (html === null) continue;
    const got = pagination(html);
    const at = ORDER.indexOf(r);
    const want = at < 0 ? {} : { ...(at > 0 && { prev: routeOf(ORDER[at - 1]) }), ...(at < ORDER.length - 1 && { next: routeOf(ORDER[at + 1]) }) };
    if (JSON.stringify(got) !== JSON.stringify(want)) errs.push(`${r}: pagination is ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
  }
  return errs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'build');
  const site = path.resolve(dir, '..');
  run([...checkLearn(dir), ...noiseErrors(path.join(site, 'recording-kit', 'capture')), ...noiseErrors(path.join(site, 'static', 'snapshots'))], 'Learn pages carry the sidebar, explainer pages none, every header a Learn item');
}
