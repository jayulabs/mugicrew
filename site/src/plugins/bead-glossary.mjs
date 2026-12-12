// beadKinds(glossaryMd) → [{ term, markdown }]: the bead-kind entries of
// GLOSSARY.md's "## Bead kinds" section, in file order, stripped for people.
// The strip rule is crewdocs/vocabulary_test.go's stripEntry, widened to the
// crew's two citation forms, plus whole "See ADR …" sentences:
//   - parentheticals of ADR items, with their leading space: the old
//     "(ADR NNNN, ADR NNNN)" and the crew's "(ADR NNNN (slug) §n)", items
//     joined by ", ", " and " or ", and ";
//   - "See ADR …" sentences, and "; see ADR …" / ", see ADR …" clauses, which
//     may span lines; the "; " or ", " introducing a clause goes with it, the
//     sentence keeping its period (a "(see ADR …)" parenthetical is neither,
//     so it stays and fails the residual check);
//   - a History line with its continuation lines.
// A residual ADR citation is an error naming its entry: reword GLOSSARY.md,
// never loosen the rule.

const SECTION = /^## Bead kinds\s*$/;
const ENTRY_HEAD = /^- \*\*([^*]+)\*\* — /;
const KIND_BULLET = /^\s+- (?:_|\*)(?:Owner|Structure):?(?:_|\*)/;
const HISTORY_BULLET = /^(\s*)(?:- )?(?:_|\*)History:?(?:_|\*)/;
// One citation item: ADR NNNN, optionally " (slug)" and optionally " §1.2".
const ADR_ITEM = String.raw`ADR\s+\d{4}(?:\s+\([^()]*\))?(?:\s+§[\d.]*\d)?`;
// A parenthetical of items; the leading space (or a line break and its indent) goes with it.
const ADR_CITE = new RegExp(String.raw`(?: |\n[ \t]*)\(${ADR_ITEM}(?:(?:,\s+and\s+|,\s+|\s+and\s+)${ADR_ITEM})*\)`, 'g');
// A "see ADR …" sentence ends at a period followed by whitespace or end of text (it may span lines), so "§1.2." is stripped whole.
// After "; " or ", " the separator goes and the period stays; otherwise the sentence goes with its leading spaces.
const SEE_ADR_TAIL = String.raw`ADR[\s\S]*?\.(?=\s|$)`;
const SEE_ADR_CLAUSE = new RegExp(String.raw`[;,]\s+[Ss]ee ${SEE_ADR_TAIL}`, 'g');
// Bare sentences take a capital "See" only: a lowercase "(see ADR …)" parenthetical is not a sentence, so it stays and fails the residual check.
const SEE_ADR = new RegExp(String.raw` *See ${SEE_ADR_TAIL}`, 'g');
const RESIDUAL = /ADR\s+\d{4}/;
const EMPTY_BULLET = /^\s+- (?:_|\*)[A-Za-z]+:?(?:_|\*)\s*$/;

const indentOf = (l) => l.length - l.trimStart().length;

// Splits the section into "- **Term** — …" entries with their indented
// continuation lines (blank lines inside an entry are kept when more indented
// text follows).
function sectionEntries(md) {
  const lines = md.split('\n');
  const start = lines.findIndex((l) => SECTION.test(l));
  if (start < 0) throw new Error('GLOSSARY.md has no "## Bead kinds" section');
  const out = [];
  let cur = null;
  for (let i = start + 1; i < lines.length; i++) {
    const l = lines[i];
    if (/^## /.test(l)) break;
    const m = ENTRY_HEAD.exec(l);
    if (m) {
      cur = { term: m[1], lines: [l] };
      out.push(cur);
    } else if (cur && l.trim() === '') {
      cur.lines.push(l);
    } else if (cur && l.startsWith('  ')) {
      cur.lines.push(l);
    } else {
      cur = null;
    }
  }
  for (const e of out) while (e.lines.at(-1).trim() === '') e.lines.pop();
  return out;
}

function stripHistory(lines) {
  const out = [];
  let skipIndent = -1;
  for (const l of lines) {
    const h = HISTORY_BULLET.exec(l);
    if (h) {
      skipIndent = indentOf(l);
      continue;
    }
    if (skipIndent >= 0) {
      if (l.trim() === '') continue;
      if (indentOf(l) > skipIndent) continue;
      skipIndent = -1;
    }
    out.push(l);
  }
  return out;
}

export function stripEntry(term, lines) {
  let s = stripHistory(lines).join('\n');
  s = s.replace(ADR_CITE, '').replace(SEE_ADR_CLAUSE, '.').replace(SEE_ADR, '');
  s = s
    .split('\n')
    .filter((l) => !EMPTY_BULLET.test(l))
    .join('\n')
    .replace(/[ \t]+$/gm, '')
    .replace(/\n{3,}/g, '\n\n')
    .trimEnd();
  const m = RESIDUAL.exec(s);
  if (m) {
    const line = s.slice(0, m.index).split('\n').length - 1;
    throw new Error(
      `${term}: stripped entry still cites an ADR; reword GLOSSARY.md: ${s.split('\n')[line].trim()}`,
    );
  }
  return s;
}

export function beadKinds(md) {
  return sectionEntries(md)
    .filter((e) => e.lines.some((l) => KIND_BULLET.test(l)))
    .map((e) => ({ term: e.term, markdown: stripEntry(e.term, e.lines) }));
}

// GitHub-style heading slug, as Docusaurus derives anchors; guides deep-link
// a kind as /learn/bead-glossary#<slug>.
export const kindSlug = (term) =>
  term.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');

// beadGlossaryPage(glossaryMd) → the Markdown of the Learn bead glossary page:
// one heading per kind, anchored by its term, over the entry's description and
// sub-bullets (owner, structure, operations, notes).
export function beadGlossaryPage(md) {
  const sections = beadKinds(md).map(({ term, markdown }) => {
    const body = markdown
      .split('\n')
      .map((l, i) => (i === 0 ? l.replace(ENTRY_HEAD, '') : l.replace(/^ {2}/, '')))
      .join('\n')
      .replace(/\n(- )/, '\n\n$1');
    return `### ${term} {#${kindSlug(term)}}\n\n${body}\n`;
  });
  return [
    '---',
    'id: bead-glossary',
    'title: Bead glossary',
    'pagination_prev: null',
    'pagination_next: null',
    '---',
    '',
    '<!-- Generated from GLOSSARY.md by scripts/gen-glossary.mjs; do not edit. -->',
    '',
    '# Bead glossary',
    '',
    'Every kind of bead you meet in the TUI: what it is, who owns it, whether it is a leaf or a container, what crewmates do with it, and any notes.',
    '',
    ...sections,
  ].join('\n');
}
