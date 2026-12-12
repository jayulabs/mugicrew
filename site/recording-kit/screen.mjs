// Reading a real Claude Code screen in the reference run. Sessions are named by bead id, so a
// session is found by what it is (an agent's, not the TUI's), and the crewmate's turn is read
// off the screen: Claude Code idle at an empty input after a reply. A word-in-the-text needle is
// not enough, because the session's own prompt is on screen from the first frame.
import { stripAnsi } from '../src/figures/ansi.mjs';

// sessions: [{ name, created }]. The TUI's own sessions are tui-*; skip those and any in
// `exclude`. Prefer a name containing `hint` (e.g. the Signal's bead id), else the newest.
export function pickSession(sessions, hint, exclude = []) {
  const c = sessions.filter((s) => !/^tui-/.test(s.name) && !exclude.includes(s.name));
  const named = hint ? c.filter((s) => s.name.includes(hint)) : [];
  return [...(named.length ? named : c)].sort((a, b) => b.created - a.created)[0];
}

// The pane Claude Code runs in: the oldest of a session's panes (lines of `#{pane_id}`, e.g. %3).
// A bare session target means its ACTIVE pane, and a crewmate that splits a side pane (tmux
// split-window through MUGICREW_HITL_PANE) makes that one active, so every read and keystroke
// goes to this pane id instead, pinned when the session is first found.
export function claudePane(paneIds) {
  const ids = paneIds.map((l) => l.trim()).filter((l) => /^%\d+$/.test(l));
  return ids.sort((a, b) => Number(a.slice(1)) - Number(b.slice(1)))[0];
}

const DIM = /\x1b\[2m[^\x1b]*(?:\x1b\[(?:0|22)m)?/g;
const stripped = (raw) => stripAnsi(raw);

// The last input line (❯ ...) of a raw screen, or undefined.
function inputLine(lines) {
  for (let i = lines.length - 1; i >= 0; i--) if (/^(?:\x1b\[[\d;]*m)*❯/.test(lines[i])) return i;
}

// True when the input box holds nothing typed. Dim text (ESC[2m) after ❯ is Claude Code's
// autosuggestion ghost text, not typed input.
export function inputEmpty(raw) {
  const lines = raw.split('\n');
  const i = inputLine(lines);
  if (i === undefined) return false;
  const after = lines[i].replace(/^(?:\x1b\[[\d;]*m)*❯/, '').replace(DIM, '');
  return stripped(after).replace(/[\s ]/g, '') === '';
}

// Claude Code's own right-aligned notices ("✔ Update installed · /restart to apply") print between
// the done line and the input box. They are not the turn's text: far-indented, never a tool result.
const NOTICE = /^\s{20,}\S/;
const notNotice = (l) => !NOTICE.test(l);

// True while a turn is running: a spinner line ("✻ Flummoxing…", "esc to interrupt") or a tool
// call with no "… for Ns · done" line after it, anywhere in the lines above the input box.
export function turnRunning(raw) {
  const lines = raw.split('\n');
  const i = inputLine(lines);
  const above = lines.slice(0, i ?? lines.length).map(stripped).filter((l) => l.trim() && !/^\s*[─-]{10,}/.test(l) && notNotice(l));
  const tail = above.slice(-8);
  if (tail.some((l) => /esc to interrupt|^\s*\S\s+[A-Z][a-z]+…(?:\s|$)/.test(l))) return true;
  return /^\s*[⏺●]/.test(above.at(-1) ?? '') || /^\s*⎿/.test(above.at(-1) ?? '');
}

// True when it is the crewmate's turn: a "... for 20s · done" line is the last text above the
// input box, no spinner or tool call is running, and nothing has been typed.
export function crewmateTurn(raw) {
  if (questionForm(raw)) return true;
  const lines = raw.split('\n');
  const i = inputLine(lines);
  if (i === undefined || !inputEmpty(raw) || turnRunning(raw)) return false;
  const above = lines.slice(0, i).map(stripped).filter((l) => l.trim() && !/^\s*[─-]{10,}/.test(l) && notNotice(l));
  return DONE.test(above.at(-1) ?? '');
}

// True when the crewmate's turn ends on mugicrew's session-finished banner (the four lines the crew
// prompt tells it to print once its work is done). The crewmate then waits for the human's /exit, which
// is what publishes its Drafts and closes its bead, so nothing more is to be answered. Only the last
// turn counts: the text after the previous turn's done line or the previous answer typed (❯). The
// prompt that describes the banner ("print exactly these four lines") is not the banner.
export function sessionFinished(raw) {
  if (questionForm(raw) || !crewmateTurn(raw)) return false;
  const lines = raw.split('\n');
  const above = lines.slice(0, inputLine(lines)).map(stripped).filter((l) => l.trim() && !/^\s*[─-]{10,}/.test(l) && notNotice(l));
  // a redraw can repeat the done line directly above the last one: skip those so the segment is not emptied
  let end = above.length - 1; // the done line
  while (end > 0 && DONE.test(above[end - 1]) && DONE.test(above[end])) end--;
  const seg = above.slice(above.findLastIndex((l, k) => k < end && (DONE.test(l) || /^\s*❯/.test(l))) + 1, end);
  const at = seg.findIndex((l) => CLOSING.test(l));
  return at >= 0 && !/print exactly these four lines/.test(seg[at - 2] ?? '');
}
const CLOSING = /The work for this session is finished\./;
export const DONE = /\bfor \d+\w*\b.*\bdone\b|Churned for/;

// Claude Code's multi-tab question form (an AskUserQuestion): tabs, a question, a numbered option
// list with a ❯ menu cursor, and a "enter to select · ↑/↓ to navigate · ←/→ to switch · esc to
// cancel" footer. While it is up there is no empty input box and no "done" line: the ❯ is the menu
// cursor, and the crewmate waits on an answer. Returns { options, cursor } (option texts, and the
// index under ❯, -1 if none showed) or undefined when no form is pending. Only a footer among the
// last lines counts, so a form scrolled up the screen does not.
export function questionForm(raw) {
  const lines = raw.split('\n').map(stripped);
  const text = lines.map((l, i) => i).filter((i) => lines[i].trim());
  const foot = text.slice(-6).find((i) => /enter to select/i.test(lines[i]) && /to navigate/i.test(lines[i]));
  if (foot === undefined) return undefined;
  const numbered = (l) => l.match(/^\s*(❯\s*)?(\d+)\.\s+(\S.*)$/);
  const cur = lines.slice(0, foot).findLastIndex((l) => /^\s*❯/.test(l));
  // the option list: numbered lines 1, 2, 3… running up to the footer, from the last "1." at or above the cursor
  let first = -1;
  for (let i = cur < 0 ? foot : cur; i >= 0 && i > foot - 25; i--) if (numbered(lines[i])?.[2] === '1') { first = i; break; }
  const options = [];
  let cursor = -1;
  if (first >= 0) {
    for (let i = first; i < foot; i++) {
      const m = numbered(lines[i]);
      if (!m || Number(m[2]) !== options.length + 1) continue;
      if (m[1]) cursor = options.length;
      options.push(m[3].trim());
    }
  }
  return { options, cursor };
}

// The keys that answer the form's current tab: move to the recommended option (else the first) and
// press Enter, which selects it and moves on; on the last tab that option is Submit.
export function formKeys(raw) {
  const f = questionForm(raw);
  if (!f) return [];
  const rec = f.options.findIndex((o) => /\(Recommended\)/i.test(o));
  const want = rec >= 0 ? rec : 0;
  const move = f.cursor < 0 ? 0 : want - f.cursor;
  return [...Array(Math.abs(move)).fill(move > 0 ? 'Down' : 'Up'), 'Enter'];
}

// How many turns the screen shows finished, and the last one's line. A reply that has ended
// changes this; the pre-reply screen, where the previous turn's done line is still last above
// an empty input, does not.
export function turnSignature(raw) {
  const done = raw.split('\n').map(stripped).filter((l) => DONE.test(l));
  return `${done.length}|${done.at(-1) ?? ''}`;
}

// True when the crewmate's turn ended after `before` (the screen as the answer was sent).
// A question form is the crewmate's turn too, and has no done line of its own: it ends the wait
// when the screen the answer was sent from showed none.
export const turnEndedSince = (before, raw) => (questionForm(raw) ? !questionForm(before) : crewmateTurn(raw) && turnSignature(raw) !== turnSignature(before));
