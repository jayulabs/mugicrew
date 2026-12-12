// Reads one named measured figure from the kit's committed figures file. Unknown names throw,
// so a page that cites a figure the reference run never measured fails the build.
export function readFigure(figures, name) {
  if (name === 'elapsed' && figures.afkSeconds && typeof figures.afkSeconds === 'object') return elapsed(figures.afkSeconds);
  if (typeof name !== 'string' || !Object.hasOwn(figures, name)) {
    throw new Error(
      `unknown measured figure "${name}"; known: ${Object.keys(figures).sort().join(', ') || '(none)'}`,
    );
  }
  return figures[name];
}

// The run's elapsed time: the sum of its measured stretches, in words ("about 17 minutes").
function elapsed(afkSeconds) {
  const mins = Math.round(Object.values(afkSeconds).reduce((a, b) => a + b, 0) / 60);
  const h = Math.floor(mins / 60);
  const m = mins % 60;
  const part = (n, unit) => `${n} ${unit}${n === 1 ? '' : 's'}`;
  return `about ${[h && part(h, 'hour'), (m || !h) && part(m, 'minute')].filter(Boolean).join(' ')}`;
}
