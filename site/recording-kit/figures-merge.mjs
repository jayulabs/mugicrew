// How todo-snap.mjs updates src/figures/figures.json. It owns `mugicrew` (the snapshots' title bar)
// and the seeded screen measures; every other key (the reference run's `sessionMugicrew`,
// `claudeCode`, `go`, `afkSeconds`, `chartCounts`, …) is the reference run's and survives untouched.
export function mergeSnapshotFigures(known, { version, measured = {} }) {
  const merged = { ...known, mugicrew: version };
  for (const [name, value] of Object.entries(measured)) {
    if (name in known && name !== 'mugicrew') throw new Error(`measure ${name} is already in figures.json: seeded measures never overwrite another writer's keys`);
    merged[name] = value;
  }
  return merged;
}
