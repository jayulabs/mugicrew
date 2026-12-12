import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const site = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const kit = path.join(site, 'recording-kit');

const listed = new Set(
  fs.readFileSync(path.join(kit, 'glyphs.txt'), 'utf8').split('\n').filter(Boolean).map((l) => {
    const m = /^U\+([0-9A-F]{4,6}) (.)$/u.exec(l);
    assert.ok(m, `glyphs.txt line is "U+XXXX <char>": ${JSON.stringify(l)}`);
    assert.equal(String.fromCodePoint(parseInt(m[1], 16)), m[2], `${l}: codepoint and character agree`);
    return m[2];
  }),
);

test('every non-ASCII character in the TUI snapshots is in the recording kit glyph list', () => {
  const manifest = JSON.parse(fs.readFileSync(path.join(kit, 'snapshots.json'), 'utf8'));
  const missing = new Map();
  for (const f of manifest.figures) {
    for (const c of fs.readFileSync(path.join(site, 'static', 'snapshots', f.file), 'utf8')) {
      if (c.codePointAt(0) > 127 && !listed.has(c)) missing.set(c, f.file);
    }
  }
  const lines = [...missing].map(([c, file]) => `U+${c.codePointAt(0).toString(16).toUpperCase().padStart(4, '0')} ${c} (in ${file})`);
  assert.deepEqual(lines, [], `add to recording-kit/glyphs.txt:\n${lines.join('\n')}`);
});
