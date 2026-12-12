// Asserts the production build holds exactly the two explainer routes, the Learn routes (plus the 404
// page) and no page rendered from README, GLOSSARY, ADRs or crew docs.
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { walk, run } from './lib.mjs';

export const ROUTES = ['index.html', 'try/install.html'];

// The Learn routes: the landing page, the tutorial, Going further and the Reference pages.
export const LEARN_ROUTES = [
  'learn.html',
  'learn/tutorial/set-up-to-follow-along.html',
  'learn/tutorial/meet-the-tui.html',
  'learn/tutorial/triage.html',
  'learn/tutorial/survey-the-fog.html',
  'learn/tutorial/start-the-loop.html',
  'learn/tutorial/approve-and-land-the-chart.html',
  'learn/tutorial/the-spec-and-the-checkpoint.html',
  'learn/tutorial/review-and-critiques.html',
  'learn/tutorial/approve-the-checkpoint.html',
  'learn/tutorial/track-your-checkpoint-to-its-land.html',
  'learn/tutorial/run-what-you-built.html',
  'learn/going-further/retrospective-and-discussions.html',
  'learn/going-further/initiatives.html',
  'learn/going-further/third-party-support.html',
  'learn/troubleshooting.html',
  'learn/bead-glossary.html',
  'learn/cli-verbs.html',
  'learn/customization/configuration.html',
  'learn/third-party-support/gitlab.html',
  'learn/third-party-support/jira.html',
];

export function htmlPages(dir) {
  return walk(dir, (n) => n.endsWith('.html'));
}

export function check(dir) {
  const want = [...ROUTES, ...LEARN_ROUTES, '404.html'].sort();
  const got = htmlPages(dir);
  const errs = [];
  for (const w of want) if (!got.includes(w)) errs.push(`missing route page ${w}`);
  for (const g of got) if (!want.includes(g)) errs.push(`unexpected page ${g}`);
  return errs;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'build');
  run(check(dir), 'build holds exactly the explainer and Learn routes');
}
