// The responder at the screen level: a fake crewmate shows real Claude Code screens (the idle and
// question-form fixtures), and the responder answers whatever each turn left pending.
import { readFileSync } from 'node:fs';
import test from 'node:test';
import assert from 'node:assert/strict';
import { respond, screenShape, FALLBACK } from '../recording-kit/responder.mjs';
import { turnEndedSince, sessionFinished } from '../recording-kit/screen.mjs';
import { idleFoot } from '../recording-kit/stub-claude/behaviours.mjs';

const fixtures = new URL('../recording-kit/stub-claude/fixtures/', import.meta.url);
const frame = (n) => JSON.parse(readFileSync(new URL(`${n}.json`, fixtures), 'utf8')).join('\n');
const FORM = readFileSync(new URL('question-form-claude-2.1.345.ansi', fixtures), 'utf8');
// a finished text turn; each n is a distinct turn (its "Churned for Ns" line differs)
const text = (n) => frame('triage-idle').replace(/Churned for \d+s/, `Churned for ${n}s`);
const BUSY = frame('triage-busy');
// a finished turn that ends on mugicrew's session-finished banner (the crew prompt's four lines)
const BANNER = ['  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━', '  ✅ **The work for this session is finished.** You may close this chat.', '  `/exit` or hit Ctrl+C twice to close.', '  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━', ''];
const finished = (n) => text(n).split('\n').flatMap((l) => (l.includes('Churned for') ? [...BANNER, l] : [l])).join('\n');

// A fake crewmate: `script` is the screens it shows, one per answer it receives (the first is up
// before any). Each answer, typed or through the form, advances to the next screen; the bead closes
// once the screen after `closeAfter` answers is up, and the session is gone when the script runs out.
function crewmate({ script, closeAfter = Infinity, ...over }) {
  const log = [];
  let i = 0;
  const advance = () => { i++; };
  const io = {
    session: 'todo-s1', bead: 'todo-s1', reply: 'My reply.', maxRounds: 6,
    done: () => i >= closeAfter,
    waitTurn: async (last) => {
      const raw = script[i];
      if (raw === undefined) return 'gone';
      if (last !== undefined) assert.equal(turnEndedSince(last, raw), true, `screen ${i} is a new turn after the one answered`);
      return raw;
    },
    send: (t) => { log.push(`text:${t}`); advance(); },
    answerForm: async () => { log.push('form'); advance(); return BUSY; },
    ...over,
  };
  return { io, log };
}

test('a form is answered through the form', async () => {
  const { io, log } = crewmate({ script: [FORM, text(5)], closeAfter: 1 });
  assert.equal(await respond(io), 1);
  assert.deepEqual(log, ['form']);
});

test('a plain-text turn gets the step\'s reply', async () => {
  const { io, log } = crewmate({ script: [text(5), text(6)], closeAfter: 1 });
  assert.equal(await respond(io), 1);
  assert.deepEqual(log, ['text:My reply.']);
});

test('a step with no reply of its own answers text with the fallback line from the start', async () => {
  const { io, log } = crewmate({ script: [text(5), text(6)], closeAfter: 1, reply: undefined });
  await respond(io);
  assert.deepEqual(log, [`text:${FALLBACK}`]);
  assert.equal(FALLBACK, 'Take your recommended option for the rest.');
});

test('a form, then a plain-text turn', async () => {
  const { io, log } = crewmate({ script: [FORM, text(5), text(6)], closeAfter: 2 });
  assert.equal(await respond(io), 2);
  assert.deepEqual(log, ['form', 'text:My reply.']);
});

test('a plain-text turn, then a form: the reply goes once, the form is answered', async () => {
  const { io, log } = crewmate({ script: [text(5), FORM, text(6)], closeAfter: 2 });
  assert.equal(await respond(io), 2);
  assert.deepEqual(log, ['text:My reply.', 'form']);
});

test('later plain-text rounds get the fallback line, in any mix with forms', async () => {
  const { io, log } = crewmate({ script: [text(5), text(6), FORM, text(7), text(8)], closeAfter: 4 });
  assert.equal(await respond(io), 4);
  assert.deepEqual(log, ['text:My reply.', `text:${FALLBACK}`, 'form', `text:${FALLBACK}`]);
});

test('a second form right after the first is answered too', async () => {
  const { io, log } = crewmate({ script: [FORM, FORM, text(5)], closeAfter: 2 });
  await respond(io);
  assert.deepEqual(log, ['form', 'form']);
});

test('it ends with the session gone after auto-exit, though the bead state never reads true', async () => {
  const { io, log } = crewmate({ script: [text(5)] });
  assert.equal(await respond(io), 1);
  assert.deepEqual(log, ['text:My reply.']);
});

test('it sends nothing when the bead is already done', async () => {
  const { io, log } = crewmate({ script: [text(5)], closeAfter: 0 });
  assert.equal(await respond(io), 0);
  assert.deepEqual(log, []);
});

test('at the round cap it fails naming the session, bead, rounds and the last screen', async () => {
  const { io, log } = crewmate({ script: [text(5), text(6), text(7), text(8)], maxRounds: 2 });
  await assert.rejects(respond(io), (e) => {
    assert.match(e.message, /session todo-s1 \(bead todo-s1\)/);
    assert.match(e.message, /after 2 rounds \(cap 2\)/);
    assert.match(e.message, /a finished turn at an empty input/);
    return true;
  });
  assert.equal(log.length, 2);
});

test('a turn that ends on a screen the responder does not know fails with its shape', async () => {
  const typed = text(5).replace('\u001b[2mAgree', 'Agree');
  await assert.rejects(respond(crewmate({ script: [typed] }).io), /neither a question form nor a finished turn.*text typed in the input/);
});

test('the shape of a screen is named for the failure message', () => {
  assert.match(screenShape(FORM), /question form/);
  assert.match(screenShape(text(5)), /finished turn/);
  assert.match(screenShape(BUSY), /still running/);
  assert.equal(screenShape(undefined), 'no screen');
});

test('a turn that ends on the session-finished banner ends the step with no reply sent', async () => {
  const { io, log } = crewmate({ script: [text(5), finished(6)] });
  assert.equal(await respond(io), 1);
  assert.deepEqual(log, ['text:My reply.']);
});

test('a banner at the first turn ends the step at once, and the fallback line is never sent to it', async () => {
  const { io, log } = crewmate({ script: [finished(5)], reply: undefined });
  assert.equal(await respond(io), 0);
  assert.deepEqual(log, []);
});

test('the banner ends the step even after the round cap is spent', async () => {
  const { io } = crewmate({ script: [text(5), finished(6)], maxRounds: 1 });
  assert.equal(await respond(io), 1);
});

test('the banner is read only in the last turn, never in the prompt that describes it or in an earlier turn', () => {
  assert.equal(sessionFinished(finished(5)), true);
  assert.equal(sessionFinished(text(5)), false);
  assert.equal(sessionFinished(BUSY), false, 'the crew prompt quotes the banner, but a turn is still running');
  assert.equal(sessionFinished(FORM), false);
  // an earlier turn's banner, then a newer turn without one
  const later = finished(5).replace(/(Churned for 5s[^\n]*\n)/, `$1\n❯ Take your recommended option.\n\n  Anything else?\n\n✻ Churned for 9s · done 4:30 AM\n`);
  assert.equal(sessionFinished(later), false);
  // the prompt's own quoted banner at the top of a first turn
  const quoted = ['  print exactly these four lines and stop:', ...BANNER, '  Hello.', ''].join('\n');
  assert.equal(sessionFinished(text(5).replace(/^/, `${quoted}\n`)), false);
});

// the stub's idle screen as it composes it: the transcript (ending on finishTurn's done line), then the idle foot
const DONE5 = frame('triage-idle').split('\n')[0].replace(/Churned for \d+s/, 'Churned for 5s');
const stubIdle = (transcript) => [...transcript, ...idleFoot(transcript, frame('triage-idle').split('\n'))].join('\n');

test('the stub idle screen draws a finished turn\'s done line once, and the banner on it ends the session', () => {
  const screen = stubIdle(['  Hi.', '', ...BANNER, DONE5, '']);
  assert.equal(screen.split('\n').filter((l) => /Churned for/.test(l)).length, 1);
  assert.equal(sessionFinished(screen), true);
  // a fresh session, with no done line in its transcript yet, keeps the foot's own
  assert.equal(stubIdle(['  Hi.', '']).split('\n').filter((l) => /Churned for/.test(l)).length, 1);
});

test('a done line repeated directly above the last one does not empty the last turn', () => {
  const lines = finished(5).split('\n');
  const at = lines.findIndex((l) => l.includes('Churned for'));
  lines.splice(at, 0, lines[at], '');
  assert.equal(sessionFinished(lines.join('\n')), true);
  assert.equal(sessionFinished(text(5).split('\n').flatMap((l) => (l.includes('Churned for') ? [l, l] : [l])).join('\n')), false);
});
