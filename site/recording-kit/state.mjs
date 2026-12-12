// What the reference run waits on: the bead graph's state and the TUI on screen, never a word
// that may appear anywhere on a screen. All pure, so each is tested on frames and bead lists.
import { stripAnsi } from '../src/figures/ansi.mjs';

// One predicate over `bd list --all --json` beads: id (the whole id), kind (the kind:* label), status, notStatus,
// closeReason (a prefix of close_reason), titleIncludes, ready (true: no `blocks` dependency on a bead
// that is not closed, judged against `all`, the whole list). All given fields must hold.
export function beadMatches(b, q, all = []) {
  const labels = b.labels ?? [];
  return (!q.id || b.id === q.id)
    && (!q.kind || labels.includes(`kind:${q.kind}`))
    && (!q.status || b.status === q.status)
    && (!q.notStatus || b.status !== q.notStatus)
    && (!q.closeReason || (b.close_reason ?? '').startsWith(q.closeReason))
    && (!q.titleIncludes || (b.title ?? '').includes(q.titleIncludes))
    && (!q.ready || !(b.dependencies ?? []).some((d) => d.type === 'blocks' && all.some((x) => x.id === d.depends_on_id && x.status !== 'closed')));
}

// True when every predicate (one, or a list) has a bead that matches it.
export function beadsHold(beads, preds) {
  return [].concat(preds).every((q) => beads.some((b) => beadMatches(b, q, beads)));
}

// The one bead a predicate names. Several matches is an error, not a pick of the first: a wrong
// row would open the wrong session.
export function pickBead(beads, q) {
  const hits = beads.filter((x) => beadMatches(x, q, beads));
  if (hits.length === 0) throw new Error(`no bead matches ${JSON.stringify(q)} to select`);
  if (hits.length > 1) throw new Error(`${hits.length} beads match ${JSON.stringify(q)} (${hits.map((x) => x.id).join(', ')}); narrow the predicate to one`);
  return hits[0];
}

// True when a TUI row shows the bead id as a whole token: `todo-7pz` is not `todo-7pz.1`.
export function rowHasId(row, id) {
  if (!row || !id) return false;
  const esc = id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`(?<![\\w.-])${esc}(?![\\w-]|\\.\\w)`).test(row);
}

// The TUI is on screen when its tab bar's loop segment is: a session pane never draws it.
const LOOP = /\bloop (on stale|on|off|starting…|limited stale|limited|restarting|draining|stopped)\b/;
export const tuiOnScreen = (text) => LOOP.test(stripAnsi(text)) && !/Resume this session with/.test(stripAnsi(text));
export const loopState = (text) => stripAnsi(text).match(LOOP)?.[1];

// The row the TUI's cursor (❯) is on, as text, or undefined.
export function selectedRow(text) {
  return stripAnsi(text).split('\n').find((l) => /^\s*(?:[│┃]\s*)?❯ /.test(l));
}

// A /exit step's send, as steps: wait for `when`, then act only on a session that still lives.
// mugicrew auto-exits a session once its work is recorded, so the session may be gone by the time
// `when` holds (nothing to send, the /exit is done) or vanish while we wait for its turn or just
// before the send (re-checked last, so the send is skipped; a send that still loses the race
// lands on no session and is harmless). Returns 'gone' or 'sent'; io is the tmux side.
export async function exitSession(io) {
  await io.whenHolds();
  if (!io.alive()) return 'gone';
  if (!io.turn() && (await io.waitTurnOrGone()) === 'gone') return 'gone';
  if (!io.alive()) return 'gone';
  io.send();
  return 'sent';
}

// A HITL session is named by its bead's id, with the . and : tmux rewrites swapped for _ (mugicrew's
// tmuxName). The bead a session drives, or undefined.
export const sessionBead = (beads, name) => beads.find((x) => x.id?.replace(/[.:]/g, '_') === name);

// True once the bead a session drives is closed: the responder's end of a session step.
export const sessionBeadClosed = (beads, name) => sessionBead(beads, name)?.status === 'closed';

// Human-launched defog beads: the kit answers only the ones it has a step for.
const HITL_KINDS = ['grilling', 'survey', 'prototype'];

// What a stretch does on one look at the bead list. A stretch waits for its `until`, but the crew may
// file a bead only a human can launch (a follow-up Grilling, once storage and layout are settled), and
// nobody would, so the Chart would never reach its Spec. Returns one of:
//   { action: 'done' }               the stretch's `until` holds
//   { action: 'grilling', bead }     an open, unblocked Grilling the kit has not answered: answer it
//   { action: 'fail', message }      a HITL bead the kit cannot handle, or a Grilling past `grillings.max`
//   { action: 'wait' }
// `handled`: ids of the follow-up Grillings already answered. `grillings`: { max } or none.
export function stretchAction(beads, { until, grillings, handled = [] }) {
  if (beadsHold(beads, until)) return { action: 'done' };
  const open = beads.filter((x) => HITL_KINDS.some((k) => beadMatches(x, { kind: k, status: 'open', ready: true }, beads)) && !handled.includes(x.id));
  for (const bead of open) {
    const kind = (bead.labels ?? []).find((l) => l.startsWith('kind:'))?.slice(5);
    if (kind !== 'grilling') return { action: 'fail', message: `an open ${kind} ${bead.id} ("${bead.title}") needs a human and this stretch has no step for it` };
    const max = grillings?.max ?? 0;
    if (handled.length >= max) return { action: 'fail', message: `an open grilling ${bead.id} ("${bead.title}") appeared after the ${max} follow-up Grillings the run answers` };
    return { action: 'grilling', bead };
  }
  return { action: 'wait' };
}
