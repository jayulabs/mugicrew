import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { pickCritique } from '../recording-kit/critique.mjs';

const kit = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'recording-kit');

test('pickCritique skips the nits aggregate even when bd lists it first', () => {
  const list = [
    { title: 'Nits and smells from the first slice review', created_at: '2026-12-12T01:00:00Z' },
    { title: 'Add input silently drops pasted text', created_at: '2026-12-12T00:59:00Z' },
  ];
  assert.equal(pickCritique(list).title, 'Add input silently drops pasted text');
});

test('pickCritique takes the earliest-created blocking Critique and none when only nits exist', () => {
  const list = [
    { title: 'Later blocker', created_at: '2026-12-12T03:00:00Z' },
    { title: 'Earlier blocker', created_at: '2026-12-12T02:00:00Z' },
  ];
  assert.equal(pickCritique(list).title, 'Earlier blocker');
  assert.equal(pickCritique([{ title: 'Nits and smells from x' }]), undefined);
});

test('the captured critique.txt is a blocking Critique, and the seeded exec-fixing Critique carries its title', () => {
  const title = fs.readFileSync(path.join(kit, 'capture', 'critique.txt'), 'utf8').split('\n')[0].trim();
  assert.ok(title && !/^nits and smells/i.test(title));
  assert.match(fs.readFileSync(path.join(kit, 'todo-seed.sh'), 'utf8'), /critique\.txt/);
  assert.ok(fs.readFileSync(path.join(kit, '..', 'static', 'snapshots', 'exec-fixing.ansi'), 'utf8').includes(title));
});
