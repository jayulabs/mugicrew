// Claude Code's folder-trust menu lists "No, exit" first (preselected) and "Yes, I trust this
// folder" second, and the order has changed between versions. Pick the answer by its label.
import { stripAnsi } from '../src/figures/ansi.mjs';

export const isTrustPrompt = (text) => /trust (the files in )?this folder/i.test(stripAnsi(text));

// The number shown beside the "Yes, I trust ..." line, or undefined when the screen has none.
export function trustYesKey(text) {
  for (const line of stripAnsi(text).split('\n')) {
    const m = line.match(/^\s*(?:[❯>›]\s*)?(\d+)[.)]\s+Yes, (?:I\s+)?trust/i);
    if (m) return m[1];
  }
}

// The tmux keys that answer yes, or undefined when there is no menu. Numbered menu: the number
// beside the "Yes, ..." line. Unnumbered menu (Claude Code 2.1.345): the ❯ line is preselected,
// so move Up/Down to the "Yes, ... trust" line, then Enter.
export function trustYesKeys(text) {
  const key = trustYesKey(text);
  if (key) return [key];
  const lines = stripAnsi(text).split('\n');
  const yes = lines.findIndex((l) => /^\s*(?:[❯>›]\s*)?Yes, (?:I\s+)?trust/i.test(l));
  const cursor = lines.findIndex((l) => /^\s*[❯>›]\s+\S/.test(l) && !/^\s*[❯>›]\s*\d/.test(l));
  if (yes < 0 || cursor < 0) return;
  const moves = Array(Math.abs(yes - cursor)).fill(yes > cursor ? 'Down' : 'Up');
  return [...moves, 'Enter'];
}
