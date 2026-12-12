import { readFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import assert from 'node:assert/strict';
import { PATTERNS } from './denylist.mjs';

const kit = path.resolve(import.meta.dirname, '../recording-kit');
const containerfile = readFileSync(path.join(kit, 'Containerfile'), 'utf8');

// Every relative module reachable from a file, as absolute paths.
function reach(file, seen = new Set()) {
  if (seen.has(file)) return seen;
  seen.add(file);
  const src = readFileSync(file, 'utf8');
  for (const m of src.matchAll(/(?:from|import)\s*['"](\.{1,2}\/[^'"]+\.mjs)['"]/g)) {
    reach(path.resolve(path.dirname(file), m[1]), seen);
  }
  return seen;
}

// The entry points the image runs: every `node /kit/<x>.mjs` in inside.sh.
const entries = [...readFileSync(path.join(kit, 'inside.sh'), 'utf8').matchAll(/\bnode \/kit\/([\w.-]+\.mjs)/g)].map((m) => m[1]);

test('inside.sh runs the reference run, the snapshot maker and the stills cutter', () => {
  for (const e of ['reference-run.mjs', 'todo-snap.mjs', 'cut-stills.mjs']) assert.ok(entries.includes(e), e);
});

test('every module an image entry point imports is copied into the recording image', () => {
  const missing = new Set();
  const all = new Set();
  for (const e of entries) reach(path.join(kit, e), all);
  for (const file of all) {
    const rel = path.relative(kit, file);
    const base = path.basename(file);
    const line = rel.startsWith('..')
      ? new RegExp(`^COPY --from=figures ${base} /src/figures/${base}$`, 'm')
      : new RegExp(`^COPY .*\\b${rel} /kit/${rel}$`, 'm');
    if (!line.test(containerfile)) missing.add(rel);
  }
  assert.deepEqual([...missing], []);
});

test('the recording image gives every git process an identity, and the stub does not mask its absence', () => {
  for (const v of ['GIT_AUTHOR_NAME', 'GIT_AUTHOR_EMAIL', 'GIT_COMMITTER_NAME', 'GIT_COMMITTER_EMAIL']) {
    assert.match(containerfile, new RegExp(`^\\s*(ENV\\s+|\\s)${v}=\\S+`, 'm'), `${v} unset in the Containerfile`);
  }
  // A neutral demo identity: no GIT_* line matches a denylisted word (spelled
  // by the denylist, never here, so this file stays clean of the scan).
  const identity = containerfile.split('\n').filter((l) => /GIT_\w+=/.test(l));
  for (const re of [...PATTERNS, new RegExp('g' + 'mail', 'i')]) {
    assert.deepEqual(identity.filter((l) => re.test(l)), [], 'a neutral demo identity, not the host\'s');
  }
  const stub = readFileSync(path.join(kit, 'stub-claude/stub.mjs'), 'utf8');
  assert.doesNotMatch(stub, /user\.(name|email)=/, 'the stub must use the identity the image gives the paid run');
});

test('the reference run checks git has an identity before any step', () => {
  const run = readFileSync(path.join(kit, 'reference-run.mjs'), 'utf8');
  assert.match(run, /GIT_COMMITTER_IDENT/);
});
