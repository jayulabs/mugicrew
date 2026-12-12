// The glyph guard: proves the recording stack (VHS -> ttyd/xterm.js -> headless Chromium, with the
// shared tape settings) draws every glyph in glyphs.txt. fontconfig coverage is not enough: a font can
// "have" a glyph and the stack still draw the fallback `_`. So glyph-guard.tape prints the list in a
// fixed grid, with one reference cell for a codepoint no font provides, and screenshots it; `check`
// crops each cell and fails a glyph whose pixels are blank or equal to the reference cell's.
//   glyph-guard.mjs grid [glyphs.txt]               print the grid (inside the tape) and write the layout file
//   glyph-guard.mjs check <screenshot.png> [glyphs.txt]  judge the screenshot; exit 1 naming each failure
// Uses only Node and ffmpeg (to decode the PNG to grey pixels).
import fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const PER_ROW = 16, PITCH = 4, REFERENCE = '', PADDING = 16; // PADDING: settings.tape's Set Padding
const LAYOUT = '/tmp/glyph-guard.json';

export function parseGlyphs(text) {
  return text.split('\n').filter(Boolean).map((l) => {
    const m = /^U\+([0-9A-F]{4,6}) (.)$/u.exec(l);
    if (!m) throw new Error(`glyphs.txt line is "U+XXXX <char>": ${JSON.stringify(l)}`);
    const cp = parseInt(m[1], 16);
    if (String.fromCodePoint(cp) !== m[2]) throw new Error(`${l}: codepoint and character agree`);
    return { cp, char: m[2] };
  });
}

const label = (g) => `U+${g.cp.toString(16).toUpperCase().padStart(4, '0')} ${g.char}`;

// Zero-based terminal column and row of each glyph (one per cell, PITCH columns and two rows apart,
// the glyph at the cell's second column); the reference cell follows the last glyph.
export function layoutGrid(glyphs) {
  const at = (i) => ({ col: (i % PER_ROW) * PITCH + 1, row: Math.floor(i / PER_ROW) * 2 });
  return {
    cells: glyphs.map((g, i) => ({ ...g, ...at(i) })),
    reference: { char: REFERENCE, cp: REFERENCE.codePointAt(0), ...at(glyphs.length) },
  };
}

// The grid as terminal output: each glyph placed by cursor addressing, so a wide glyph shifts nothing.
export function gridOutput(glyphs) {
  const { cells, reference } = layoutGrid(glyphs);
  const put = (c) => `\x1b[${c.row + 1};${c.col + 1}H${c.char}`;
  return `\x1b[?25l\x1b[2J${[...cells, reference].map(put).join('')}`;
}

// The ink of a cell crop: its tight bounding box of pixels that differ from the background (the
// crop's corner pixel), or null when the cell is blank.
function ink(px, w, h) {
  const bg = px[0];
  let x0 = w, y0 = h, x1 = -1, y1 = -1;
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
    if (Math.abs(px[y * w + x] - bg) > 40) { x0 = Math.min(x0, x); y0 = Math.min(y0, y); x1 = Math.max(x1, x); y1 = Math.max(y1, y); }
  }
  if (x1 < 0) return null;
  const bw = x1 - x0 + 1, bh = y1 - y0 + 1, out = new Float32Array(bw * bh);
  for (let y = 0; y < bh; y++) for (let x = 0; x < bw; x++) out[y * bw + x] = Math.abs(px[(y0 + y) * w + x0 + x] - bg);
  return { w: bw, h: bh, v: out };
}

// Two drawings are the same shape when their ink boxes agree within a pixel and, over the common
// box, their intensities differ by little on average. Cells do not sit on whole pixels, so the same
// glyph in two cells differs by anti-aliasing at its edges; a different glyph differs by far more.
function sameDrawing(a, b) {
  if (Math.abs(a.w - b.w) > 1 || Math.abs(a.h - b.h) > 1) return false;
  const w = Math.min(a.w, b.w), h = Math.min(a.h, b.h);
  let diff = 0, total = 0;
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) {
    const p = a.v[y * a.w + x], q = b.v[y * b.w + x];
    diff += Math.abs(p - q); total += Math.max(p, q);
  }
  return total === 0 || diff / total < 0.35;
}

// image: { width, height, data } with one grey byte per pixel. The terminal is `cols` x `rows` cells
// inside `padding`. Each cell crop is the glyph's column and its neighbours, over two rows.
export function judgeGrid(glyphs, image, { cols, rows, padding = PADDING }) {
  const cw = (image.width - 2 * padding) / cols, ch = (image.height - 2 * padding) / rows;
  const { cells, reference } = layoutGrid(glyphs);
  if (!(cw >= 1) || !(ch >= 1) || reference.row + 2 > rows || image.data.length < image.width * image.height) {
    throw new Error(`screenshot ${image.width}x${image.height} does not fit the ${cols}x${rows} terminal grid`);
  }
  const crop = (c) => {
    const x0 = Math.round(padding + (c.col - 1) * cw), y0 = Math.round(padding + c.row * ch), w = Math.round(3 * cw), h = Math.round(2 * ch);
    const out = new Uint8Array(w * h);
    for (let y = 0; y < h; y++) out.set(image.data.subarray((y0 + y) * image.width + x0, (y0 + y) * image.width + x0 + w), y * w);
    return ink(out, w, h);
  };
  const ref = crop(reference);
  return cells.filter((c) => {
    const d = crop(c);
    return !d || (ref && sameDrawing(d, ref));
  }).map(label);
}

function decode(png) {
  const probe = execFileSync('ffprobe', ['-v', 'error', '-select_streams', 'v:0', '-show_entries', 'stream=width,height', '-of', 'csv=p=0', png], { encoding: 'utf8' });
  const [width, height] = probe.trim().split(',').map(Number);
  const data = execFileSync('ffmpeg', ['-v', 'error', '-i', png, '-f', 'rawvideo', '-pix_fmt', 'gray', '-'], { maxBuffer: 1 << 28 });
  return { width, height, data: new Uint8Array(data) };
}

const here = fileURLToPath(import.meta.url);
if (process.argv[1] === here) {
  const [mode, a, b] = process.argv.slice(2);
  const read = (f) => parseGlyphs(fs.readFileSync(f ?? new URL('glyphs.txt', import.meta.url), 'utf8'));
  if (mode === 'grid') {
    const glyphs = read(a);
    fs.writeFileSync(LAYOUT, JSON.stringify({ cols: process.stdout.columns, rows: process.stdout.rows }));
    process.stdout.write(gridOutput(glyphs));
  } else if (mode === 'check' && a) {
    const failures = judgeGrid(read(b), decode(a), JSON.parse(fs.readFileSync(LAYOUT, 'utf8')));
    if (failures.length) {
      console.error(`glyph guard: the recording stack does not render ${failures.length} glyph(s); the fix is in the recording image (Containerfile), see README:`);
      for (const f of failures) console.error(f);
      process.exit(1);
    }
    console.log(`glyph guard: all glyphs render`);
  } else {
    console.error('usage: glyph-guard.mjs grid [glyphs.txt] | check <screenshot.png> [glyphs.txt]');
    process.exit(2);
  }
}
