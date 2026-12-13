// Asserts the production build holds exactly the two explainer routes, the Learn routes (plus the 404
// page), no slashless internal page link and no page rendered from README, GLOSSARY, ADRs or crew docs.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { walk, run } from './lib.mjs';

export const ROUTES = ['index.html', 'try/install/index.html'];

// The Learn routes: the landing page, the tutorial, Going further and the Reference pages.
export const LEARN_ROUTES = [
  'learn/index.html',
  'learn/tutorial/set-up-to-follow-along/index.html',
  'learn/tutorial/meet-the-tui/index.html',
  'learn/tutorial/triage/index.html',
  'learn/tutorial/survey-the-fog/index.html',
  'learn/tutorial/start-the-loop/index.html',
  'learn/tutorial/approve-and-land-the-chart/index.html',
  'learn/tutorial/the-spec-and-the-checkpoint/index.html',
  'learn/tutorial/review-and-critiques/index.html',
  'learn/tutorial/approve-the-checkpoint/index.html',
  'learn/tutorial/track-your-checkpoint-to-its-land/index.html',
  'learn/tutorial/run-what-you-built/index.html',
  'learn/going-further/retrospective-and-discussions/index.html',
  'learn/going-further/initiatives/index.html',
  'learn/going-further/third-party-support/index.html',
  'learn/troubleshooting/index.html',
  'learn/bead-glossary/index.html',
  'learn/cli-verbs/index.html',
  'learn/customization/configuration/index.html',
  'learn/third-party-support/gitlab/index.html',
  'learn/third-party-support/jira/index.html',
];

export function htmlPages(dir) {
  return walk(dir, (n) => n.endsWith('.html'));
}

const BASE = '/mugicrew/';

// The internal page links of html that lack their trailing slash: <a href>s under BASE whose path (before
// any ?query or #fragment) is not a static asset (final segment with an extension) and does not end in "/".
export function slashlessLinks(html) {
  const out = [];
  for (const m of html.matchAll(/<a\s[^>]*?\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')/gi)) {
    const href = m[1] ?? m[2];
    if (!href.startsWith(BASE)) continue;
    const p = href.split(/[?#]/)[0];
    if (p.endsWith('/') || /\.[^/]+$/.test(p)) continue;
    out.push(href);
  }
  return out;
}

export function check(dir) {
  const want = [...ROUTES, ...LEARN_ROUTES, '404.html'].sort();
  const got = htmlPages(dir);
  const errs = [];
  for (const w of want) if (!got.includes(w)) errs.push(`missing route page ${w}`);
  for (const g of got) if (!want.includes(g)) errs.push(`unexpected page ${g}`);
  for (const g of got) {
    for (const l of slashlessLinks(fs.readFileSync(path.join(dir, g), 'utf8'))) errs.push(`${g}: internal link without trailing slash ${l}`);
  }
  return errs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'build');
  run(check(dir), 'build holds exactly the explainer and Learn routes');
}
