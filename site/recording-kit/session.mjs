// The kit's handling of a recorded Claude Code session (ADR 0490): a capture is a directory of
// numbered ANSI frames (`tmux capture-pane -e`, only distinct frames kept), scrubbed before it is
// committed. Stills are cut from the committed frames by index, only after the crewmate's long
// opening prompt has scrolled off the screen.
import fs from 'node:fs';
import path from 'node:path';
import { stripAnsi } from '../src/figures/ansi.mjs';

// Host paths -> a visitor's: the work directory reads as ~/todo, the home directory as the public home.
export function scrubHostPaths(text, { home, work, publicHome = '/home/tester' } = {}) {
  let t = text;
  if (work) t = t.split(work).join(`${publicHome}/todo`);
  if (home) t = t.split(home).join(publicHome);
  return t;
}

// What a signed-in run leaks, replaced or removed; every other character is what Claude Code drew.
// - the plan name in the welcome header ("Opus 5.5 · Claude Ultra" -> "Opus 5.5");
// - host paths (the home directory, the maintainer's work directory) -> a visitor's;
// - any personal status line (the shell prompt line with a context gauge, the permission-mode
//   line), blanked so the line count stays 30;
// - Claude Code's "⎿ Tip: …" lines, blanked the same way;
// - the TUI header's Release notice ("↑ v0.9.0 · "), which is run-to-run chrome: the header reads as
//   in the other TUI snapshots, its right-aligned text kept in its columns.
export const TIP_LINE = /^\s*⎿[\s\u00a0]*Tip:/;
export const RELEASE_NOTICE = /(?:\x1b\[[0-9;]*m)*↑ v\d[^\s\x1b]*(?:\x1b\[[0-9;]*m)* · /;
function dropReleaseNotice(l) {
  const m = RELEASE_NOTICE.exec(l);
  if (!m) return l;
  const gap = stripAnsi(m[0]).length;
  const out = l.replace(RELEASE_NOTICE, '');
  return out.replace(/(\S)( {2,})/, (_, a, sp) => a + sp + ' '.repeat(gap));
}

export function scrubFrame(text, { home, work, publicHome = '/home/tester' } = {}) {
  let t = text.replace(/ · Claude (Ultra|Max|Pro|Team|Enterprise)/g, '');
  t = t.replace(/\/tmp\/nix-shell[^\s\x1b]*?\/(demo|todo)\b/g, '/tmp/$1');
  return scrubHostPaths(t, { home, work, publicHome })
    .split('\n')
    .map((l) => {
      const plain = stripAnsi(l);
      return /ctx:\d+%|auto mode on/.test(plain) || TIP_LINE.test(plain) ? '' : dropReleaseNotice(l);
    })
    .join('\n');
}

// Frames that differ from the one before.
export function dedupeFrames(frames) {
  return frames.filter((f, i) => i === 0 || f !== frames[i - 1]);
}

// The opening prompt's lines as the session's first frame shows them: its prose lines, without Claude
// Code's chrome (the welcome header, title and input-box rules, status lines, the session-finished
// banner). A real crewmate's prompt is longer than the screen, so the first frame may start
// mid-prompt and its "❯ " line may be gone; the prose that is left is what must scroll off.
// Undefined when the frame holds no prose.
const CHROME = /[─━│╭╮╰╯▐▛▜▝▘█▌]|Claude Code|^\s*⏵|shift\+tab|\? for shortcuts|esc to |ctx:\d|\/effort|\b(Opus|Sonnet|Haiku|Fable)\b|The work for this session is finished|^\s*[·✻✽✶✢*]\s|…\s*$|^\S+\s+git:\(.*\)/;
export function openingPrompt(firstFrame) {
  const lines = stripAnsi(firstFrame)
    .split('\n')
    .map((l) => l.replace(/^❯\s?/, '').trim())
    .filter((l) => l.length >= 12 && !CHROME.test(l));
  return lines.length ? lines : undefined;
}

// True once none of the opening prompt's lines is on the screen any more.
export function promptGone(frame, opening) {
  const shown = new Set(stripAnsi(frame).split('\n').map((l) => l.replace(/^❯\s?/, '').trim()));
  return !opening.some((l) => shown.has(l));
}

// A session's committed frames, in numbered order.
export function loadSession(dir) {
  return fs
    .readdirSync(dir)
    .filter((f) => /^\d{4}\.ansi$/.test(f))
    .sort()
    .map((f) => fs.readFileSync(path.join(dir, f), 'utf8'));
}

// Writes frames as numbered files (0000.ansi, …), replacing the directory's earlier frames.
export function saveSession(dir, frames) {
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  frames.forEach((f, i) => fs.writeFileSync(path.join(dir, `${String(i).padStart(4, '0')}.ansi`), f));
}

// Scrubs, dedupes and saves each session of a frames map as <dir>/<session>/NNNN.ansi; `log`, when
// given, is called with "<session>: N distinct frames".
export function saveFrames(dir, frames, scrub, log) {
  for (const [name, list] of frames) {
    const kept = dedupeFrames(list.map(scrub));
    saveSession(path.join(dir, name.replace(/[^\w.-]/g, '_')), kept);
    if (log) log(`${name}: ${kept.length} distinct frames`);
  }
}

// The last frame of the session a failed step waited on: a live capture while it lives, else the last
// frame the sampler held for it, else undefined (no session matched, or none ever sampled).
export function waitedLastFrame(name, live, capture, frames) {
  if (!name) return undefined;
  return live ? capture() : frames.get(name)?.at(-1);
}

// A failed run's evidence, written to `dir` after removing its previous contents, all through `scrub`
// as committed frames are: per session a subfolder of its distinct frames (numbered, as a capture's),
// tui-last.ansi, waited-last.ansi (only when a session was waited on), figures.partial.json,
// error.txt, and beads.json (`bd list --all --json` text; the run's container is --rm).
export function writeFailedRun(dir, { frames, tui, waited, figures, message, beads }, scrub, log) {
  // Empty the folder, never remove it: in the paid run it is a bind mount, and rmdir on a mount point is EBUSY.
  fs.mkdirSync(dir, { recursive: true });
  for (const e of fs.readdirSync(dir)) fs.rmSync(path.join(dir, e), { recursive: true, force: true });
  saveFrames(dir, frames, scrub, log);
  fs.writeFileSync(path.join(dir, 'tui-last.ansi'), scrub(tui ?? ''));
  if (waited !== undefined) fs.writeFileSync(path.join(dir, 'waited-last.ansi'), scrub(waited));
  fs.writeFileSync(path.join(dir, 'figures.partial.json'), `${JSON.stringify(figures ?? {}, null, 2)}\n`);
  fs.writeFileSync(path.join(dir, 'error.txt'), `${scrub(message ?? '')}\n`);
  fs.writeFileSync(path.join(dir, 'beads.json'), scrub(beads || '[]'));
}

// Cuts every still of the manifest from the committed capture into outDir. A still is a session
// and a frame index; one that falls before the opening prompt has scrolled away is an error.
export function cutStills(manifest, captureDir, outDir) {
  fs.mkdirSync(outDir, { recursive: true });
  const cache = new Map();
  for (const s of manifest.stills) {
    if (!cache.has(s.session)) cache.set(s.session, loadSession(path.join(captureDir, s.session)));
    const frames = cache.get(s.session);
    const frame = frames[s.frame];
    if (frame === undefined) throw new Error(`still ${s.name}: ${s.session} has no frame ${s.frame}`);
    const opening = openingPrompt(frames[0]);
    if (opening && !promptGone(frame, opening)) throw new Error(`still ${s.name}: frame ${s.frame} of ${s.session} still shows the opening prompt`);
    fs.writeFileSync(path.join(outDir, s.file), frame);
  }
}

// Every .ansi file under `dir` (recursively) that still shows a Claude Code tip line or the TUI's
// Release notice: the run-to-run chrome scrubFrame removes. One message per file.
export function noiseErrors(dir) {
  const errs = [];
  const walk = (d) => {
    for (const e of fs.readdirSync(d, { withFileTypes: true })) {
      const p = path.join(d, e.name);
      if (e.isDirectory()) walk(p);
      else if (e.name.endsWith('.ansi')) {
        const lines = stripAnsi(fs.readFileSync(p, 'utf8')).split('\n');
        if (lines.some((l) => TIP_LINE.test(l))) errs.push(`${p}: shows a Claude Code tip line`);
        if (lines.some((l) => /↑ v\d/.test(l))) errs.push(`${p}: shows the TUI's Release notice`);
      }
    }
  };
  walk(dir);
  return errs;
}
