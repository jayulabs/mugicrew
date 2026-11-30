// Asserts the Learn section's frame: every /learn page carries the sidebar,
// the explainer pages carry none, the header has a Learn item on every route,
// and no Learn page links to an ADR or crew-doc path.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { ROUTES, LEARN_ROUTES, htmlPages } from './check-build.mjs';
import { run } from './lib.mjs';

const SIDEBAR = /<[a-z]+[^>]*class="[^"]*theme-doc-sidebar-container/;
const LEARN_ITEM = /<a[^>]*class="[^"]*navbar__link[^"]*"[^>]*href="[^"]*\/learn"[^>]*>\s*Learn\s*<\/a>/;
const FORBIDDEN_LINK = /href="[^"]*(?:\/docs\/adr\/|\/adr\/\d|crewdocs)[^"]*"/;

// The five diagrams Learn draws, each under its section's <h2>.
export const DIAGRAMS = [
  { page: 'learn/basic-concepts.html', heading: 'The spine', title: 'Chain of succession' },
  { page: 'learn/basic-concepts.html', heading: 'Beads, kinds and crewmates', title: 'Membership versus ordering' },
  { page: 'learn/basic-concepts.html', heading: 'Land', title: 'Branch topology' },
  { page: 'learn/working-the-spine.html', heading: '3. Defog the Chart', title: 'A Chart as a sea chart with fog' },
  { page: 'learn/working-the-spine.html', heading: '6. The Checkpoint and its Builds', title: 'Checkpoint lifecycle' },
];
// The header is asserted elsewhere; only the page body is searched.
const LENS_LINK = /href="[^"]*\/(?:workspace|framework|game)(?:[#?"][^"]*)?"/;
const SPINE_LINK = /href="[^"]*learn\/basic-concepts#the-spine"/;

// The section under `heading`: from its <h2> to the next <h2>, or null.
function section(html, heading) {
  const m = new RegExp(`<h2\\b[^>]*>${heading.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(?:<|$)`).exec(html);
  if (!m) return null;
  const rest = html.slice(m.index + m[0].length);
  const n = rest.search(/<h2\b/);
  return n < 0 ? rest : rest.slice(0, n);
}

export function checkLearn(dir) {
  const errs = [];
  const read = (r) => {
    const file = path.join(dir, r);
    return fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null;
  };
  // Explainer routes (the landing page, Try it and the install guide) carry no sidebar.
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
  const spine = read('learn/working-the-spine.html');
  if (spine !== null && !SPINE_LINK.test(spine)) errs.push('learn/working-the-spine.html: no link to learn/basic-concepts#the-spine');
  return errs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'build');
  run(checkLearn(dir), 'Learn pages carry the sidebar, explainer pages none, every header a Learn item');
}
