import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseAnsi, runStyle, c256, stripAnsi } from './ansi.mjs';

const frame = readFileSync(new URL('./fixtures/defog-live.ansi', import.meta.url), 'utf8');
const text = (line) => line.map(([, t]) => t).join('');

test('a captured frame is 30 lines within 120 columns once styles are stripped', () => {
  const lines = parseAnsi(frame);
  assert.equal(lines.length, 30);
  const widths = lines.map((l) => [...text(l)].length);
  assert.ok(widths.every((w) => w <= 120));
  assert.equal(Math.max(...widths), 120); // the status bar spans the frame
  assert.deepEqual(stripAnsi(frame).split('\n').map((l) => [...l].length), widths);
  assert.ok(!text(lines[0]).includes('\x1b'));
});

test('256-colour foregrounds and bold map to a styled run, and a reset clears them', () => {
  const [line] = parseAnsi('\x1b[1;38;5;212mhi\x1b[0m there');
  assert.deepEqual(line[0], [{ bold: true, fg: c256(212) }, 'hi']);
  assert.deepEqual(line[1], [{}, ' there']);
});

test('16-colour, bright and background codes use the base palette', () => {
  const [line] = parseAnsi('\x1b[31ma\x1b[92mb\x1b[44mc\x1b[39;49md');
  assert.equal(line[0][0].fg, c256(1));
  assert.equal(line[1][0].fg, c256(10));
  assert.equal(line[2][0].bg, c256(4));
  assert.deepEqual(line[3][0], { });
});

test('true colour sets rgb()', () => {
  const [line] = parseAnsi('\x1b[38;2;10;20;30;48;2;1;2;3mx');
  assert.equal(line[0][0].fg, 'rgb(10,20,30)');
  assert.equal(line[0][0].bg, 'rgb(1,2,3)');
});

test('grey-ramp and cube 256 colours', () => {
  assert.equal(c256(232), 'rgb(8,8,8)');
  assert.equal(c256(16), 'rgb(0,0,0)');
  assert.equal(c256(231), 'rgb(255,255,255)');
});

test('faint, italic, underline and reverse set and unset', () => {
  const [line] = parseAnsi('\x1b[2;3;4;7ma\x1b[22;23;24;27mb');
  assert.deepEqual(line[0][0], { faint: true, italic: true, underline: true, reverse: true });
  assert.deepEqual(line[1][0], { bold: false, faint: false, italic: false, underline: false, reverse: false });
});

test('style carries across lines until reset', () => {
  const lines = parseAnsi('\x1b[1mone\ntwo\x1b[0m');
  assert.equal(lines[1][0][0].bold, true);
});

test('runStyle maps attributes to CSS, swapping colours on reverse', () => {
  assert.deepEqual(
    runStyle({ fg: 'red', bold: true, faint: true, italic: true, underline: true }),
    { color: 'red', background: undefined, fontWeight: 700, opacity: 0.6, fontStyle: 'italic', textDecoration: 'underline' },
  );
  const r = runStyle({ fg: 'red', bg: 'blue', reverse: true });
  assert.equal(r.color, 'blue');
  assert.equal(r.background, 'red');
});
