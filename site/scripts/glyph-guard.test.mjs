import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { parseGlyphs, layoutGrid, judgeGrid } from '../recording-kit/glyph-guard.mjs';

const kit = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'recording-kit');
const CW = 6, CH = 10, PAD = 2, COLS = 40, ROWS = 12;

// A synthetic screenshot: grey 8-bit pixels, background 0. `draw` maps a glyph char to a
// pattern (a function of the pixel within its cell); anything else is left blank.
function render(glyphs, patterns) {
  const { cells, reference } = layoutGrid(glyphs);
  const width = 2 * PAD + COLS * CW, height = 2 * PAD + ROWS * CH;
  const data = new Uint8Array(width * height);
  const paint = (cell, pattern) => {
    if (!pattern) return;
    const x0 = PAD + (cell.col) * CW, y0 = PAD + cell.row * CH;
    for (let y = 0; y < CH; y++) for (let x = 0; x < CW; x++) data[(y0 + y) * width + x0 + x] = pattern(x, y);
  };
  for (const c of cells) paint(c, patterns.get(c.char));
  paint(reference, patterns.get('ref'));
  return { width, height, data };
}
const opts = { cols: COLS, rows: ROWS, padding: PAD };
const drawn = (seed) => (x, y) => ((x * 7 + y * 3 + seed) % 5 === 0 ? 255 : 0);

test('parseGlyphs reads U+XXXX <char> lines and rejects a disagreeing line', () => {
  assert.deepEqual(parseGlyphs('U+256D ╭\nU+25B8 ▸\n'), [{ cp: 0x256d, char: '╭' }, { cp: 0x25b8, char: '▸' }]);
  assert.throws(() => parseGlyphs('U+256E ╭\n'), /agree/);
});

test('the kit glyph list lays out in a grid with a reference cell after the glyphs', () => {
  const glyphs = parseGlyphs(fs.readFileSync(path.join(kit, 'glyphs.txt'), 'utf8'));
  const { cells, reference } = layoutGrid(glyphs);
  assert.equal(cells.length, glyphs.length);
  assert.ok(reference.char === '');
});

test('a drawn cell passes; a blank cell fails; a cell equal to the reference fails', () => {
  const glyphs = parseGlyphs('U+2500 ─\nU+256D ╭\nU+25B8 ▸\nU+2022 •');
  const underscore = drawn(99);
  const patterns = new Map([
    ['─', drawn(1)],      // draws its own shape
    ['╭', undefined],      // blank
    ['▸', underscore],     // renders as the fallback, same pixels as the reference
    ['•', drawn(2)],
    ['ref', underscore],
  ]);
  const failures = judgeGrid(glyphs, render(glyphs, patterns), opts);
  assert.deepEqual(failures, ['U+256D ╭', 'U+25B8 ▸']);
});

test('every glyph drawn distinct from the reference passes', () => {
  const glyphs = parseGlyphs('U+2500 ─\nU+2502 │');
  const patterns = new Map([['─', drawn(1)], ['│', drawn(2)], ['ref', drawn(9)]]);
  assert.deepEqual(judgeGrid(glyphs, render(glyphs, patterns), opts), []);
});

test('a screenshot of the wrong shape is an error, not a pass', () => {
  const glyphs = parseGlyphs('U+2500 ─');
  assert.throws(() => judgeGrid(glyphs, { width: 3, height: 3, data: new Uint8Array(9) }, opts), /screenshot/);
});
