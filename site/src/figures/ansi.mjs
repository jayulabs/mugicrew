// ANSI SGR (16/256/true colour, bold, faint, italic, underline, reverse) to styled runs, one
// array of runs per terminal line. Ported from the mc-catqp.2 prototype.
const BASE = ['#1e1f2b', '#e06c75', '#98c379', '#e5c07b', '#61afef', '#c678dd', '#56b6c2', '#c8ccd4',
  '#5c6370', '#ff7a85', '#b5e890', '#ffd68a', '#82c4ff', '#de9cf0', '#7fd4de', '#ffffff'];
export function c256(n) {
  if (n < 16) return BASE[n];
  if (n >= 232) { const v = 8 + (n - 232) * 10; return `rgb(${v},${v},${v})`; }
  n -= 16;
  const s = [0, 95, 135, 175, 215, 255];
  return `rgb(${s[Math.floor(n / 36)]},${s[Math.floor(n / 6) % 6]},${s[n % 6]})`;
}
export function parseAnsi(text) {
  const lines = [];
  let st = {};
  for (const raw of text.split('\n')) {
    const runs = [];
    const re = /\x1b\[([0-9;]*)m/g;
    let i = 0, m;
    const push = (t) => { if (t) runs.push([{ ...st }, t]); };
    while ((m = re.exec(raw))) {
      push(raw.slice(i, m.index));
      i = re.lastIndex;
      const p = m[1] === '' ? [0] : m[1].split(';').map(Number);
      for (let k = 0; k < p.length; k++) {
        const x = p[k];
        if (x === 0) st = {};
        else if (x === 1) st.bold = true;
        else if (x === 2) st.faint = true;
        else if (x === 3) st.italic = true;
        else if (x === 4) st.underline = true;
        else if (x === 7) st.reverse = true;
        else if (x === 22) { st.bold = false; st.faint = false; }
        else if (x === 23) st.italic = false;
        else if (x === 24) st.underline = false;
        else if (x === 27) st.reverse = false;
        else if (x >= 30 && x <= 37) st.fg = BASE[x - 30];
        else if (x >= 90 && x <= 97) st.fg = BASE[x - 82];
        else if (x >= 40 && x <= 47) st.bg = BASE[x - 40];
        else if (x >= 100 && x <= 107) st.bg = BASE[x - 92];
        else if (x === 39) delete st.fg;
        else if (x === 49) delete st.bg;
        else if (x === 38 || x === 48) {
          const key = x === 38 ? 'fg' : 'bg';
          if (p[k + 1] === 5) { st[key] = c256(p[k + 2]); k += 2; }
          else if (p[k + 1] === 2) { st[key] = `rgb(${p[k + 2]},${p[k + 3]},${p[k + 4]})`; k += 4; }
        }
      }
    }
    push(raw.slice(i));
    lines.push(runs);
  }
  return lines;
}
export function runStyle(s) {
  let fg = s.fg, bg = s.bg;
  if (s.reverse) [fg, bg] = [bg ?? '#1e1f2b', fg ?? '#c8ccd4'];
  return { color: fg, background: bg, fontWeight: s.bold ? 700 : undefined, opacity: s.faint ? 0.6 : undefined,
    fontStyle: s.italic ? 'italic' : undefined, textDecoration: s.underline ? 'underline' : undefined };
}
export const stripAnsi = (s) => s.replace(/\x1b\[[0-9;]*m/g, '');
