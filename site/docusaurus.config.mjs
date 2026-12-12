import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import remarkRewriteLinks, { learnGuides } from './src/plugins/rewrite-links.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const appRoot = path.resolve(here, '..');

// The only Markdown the site renders (ADR 0366), relative to the Application root.
// Docs also shown as Learn pages: repo file -> Learn doc id. The docs plugin keys a file by its
// real path, so Learn gets a gitignored copy (its text unedited, after a pagination front matter), refreshed on every config load.
const learnPages = {
  'docs/configuration.md': 'customization/configuration',
  'docs/gitlab.md': 'third-party-support/gitlab',
  'docs/jira.md': 'third-party-support/jira',
};
const learnDir = 'site/learn';
const origins = {};
const rendered = {
  'docs/install.md': '/try/install',
  ...learnGuides(learnDir, fs.readdirSync(path.join(appRoot, learnDir), { recursive: true }).map((f) => f.split(path.sep).join('/'))),
};
// Build-time generators: this loop copies each rendered doc into site/learn/customization or site/learn/third-party-support as a side
// effect of loading the config; scripts/gen-glossary.mjs writes learn/bead-glossary.md. Both outputs are git-ignored.
for (const [src, id] of Object.entries(learnPages)) {
  const dest = path.join(appRoot, learnDir, `${id}.md`);
  fs.mkdirSync(path.dirname(dest), { recursive: true });
  // The copy opts out of pagination: Reference pages have no previous or next.
  fs.writeFileSync(dest, `---\npagination_prev: null\npagination_next: null\n---\n\n${fs.readFileSync(path.join(appRoot, src), 'utf8')}`);
  origins[`${learnDir}/${id}.md`] = src;
  rendered[src] = `/learn/${id}`;
}

/** @type {import('@docusaurus/types').Config} */
export default {
  title: 'mugicrew',
  tagline: 'Chart the fog before you build.',
  url: 'https://jayulabs.github.io',
  baseUrl: '/mugicrew/',
  trailingSlash: false,
  favicon: 'img/compass-rose.svg',
  onBrokenLinks: 'throw',
  onBrokenAnchors: 'throw',
  onDuplicateRoutes: 'throw',
  markdown: {
    format: 'detect',
    hooks: { onBrokenMarkdownLinks: 'throw', onBrokenMarkdownImages: 'throw' },
  },
  plugins: [
    // The tutorial's TUI snapshots are committed ANSI files, imported as plain text.
    () => ({
      name: 'ansi-as-text',
      configureWebpack: () => ({ module: { rules: [{ test: /(\.ansi|capture\/critique\.txt)$/, type: 'asset/source' }] } }),
    }),
    [
      '@docusaurus/plugin-content-docs',
      {
        id: 'learn',
        path: './learn',
        routeBasePath: 'learn',
        sidebarPath: './learn-sidebars.js',
        // Before the defaults: Docusaurus's own link resolver would otherwise reject links to docs outside Learn.
        beforeDefaultRemarkPlugins: [[remarkRewriteLinks, { root: appRoot, rendered, exists: fs.existsSync, origins }]],
      },
    ],
  ],
  presets: [
    [
      'classic',
      {
        docs: {
          path: '../docs',
          include: ['install.md'],
          routeBasePath: 'try',
          sidebarPath: false,
          // Before the defaults, as for Learn: docs rendered into Learn must resolve to their Learn routes first.
          beforeDefaultRemarkPlugins: [[remarkRewriteLinks, { root: appRoot, rendered, exists: fs.existsSync }]],
        },
        blog: false,
        theme: { customCss: './src/css/custom.css' },
      },
    ],
  ],
  themeConfig: {
    colorMode: { defaultMode: 'light', disableSwitch: true, respectPrefersColorScheme: false },
    navbar: {
      title: 'mugicrew',
      logo: { alt: 'mugicrew compass rose', src: 'img/compass-rose.svg' },
      items: [
        { to: '/learn', label: 'Learn', position: 'left' },
        { to: '/try/install', label: 'Install', position: 'left' },
        { href: 'https://github.com/jayulabs/mugicrew', label: 'GitHub', position: 'right' },
        { href: 'https://www.npmjs.com/package/@jayulabs/mugicrew', label: 'npm', position: 'right' },
      ],
    },
    footer: {
      links: [
        {
          title: 'mugicrew',
          items: [
            { label: 'GitHub', href: 'https://github.com/jayulabs/mugicrew' },
            { label: 'npm', href: 'https://www.npmjs.com/package/@jayulabs/mugicrew' },
          ],
        },
      ],
    },
  },
};
