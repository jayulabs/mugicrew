// The recording kit's manifest (recording-kit/snapshots.json) names every TUI figure. A page
// refers to a figure by name; these read its output file name and a stepper's ordered steps.
export function figureByName(manifest, name) {
  const fig = manifest.figures.find((f) => f.name === name);
  if (!fig) {
    throw new Error(`unknown figure "${name}"; known: ${manifest.figures.map((f) => f.name).sort().join(', ')}`);
  }
  return fig;
}

// The steps of the stepper `name`, in step order, as the Stepper takes them once each
// `file` is swapped for its ANSI text: [{ label, caption, file }].
export function stepperSteps(manifest, name) {
  const steps = manifest.figures.filter((f) => f.stepper === name).sort((a, b) => a.step - b.step);
  if (steps.length === 0) {
    const known = [...new Set(manifest.figures.filter((f) => f.stepper).map((f) => f.stepper))].sort();
    throw new Error(`unknown stepper "${name}"; known: ${known.join(', ') || '(none)'}`);
  }
  return steps.map(({ label, caption, file }) => ({ label, caption, file }));
}

// The title bar of a TUI snapshot: the mugicrew version the kit measured.
export function titleFor(figuresFile) {
  if (typeof figuresFile.mugicrew !== 'string' || !figuresFile.mugicrew) {
    throw new Error('figures.json has no mugicrew version: run the recording kit (recording-kit/snapshots.sh)');
  }
  return `mugicrew ${figuresFile.mugicrew}`;
}

// The title bar of a session still: both versions the reference run measured (its own mugicrew, not the snapshots').
export function sessionTitleFor(figuresFile) {
  if (typeof figuresFile.sessionMugicrew !== 'string' || !figuresFile.sessionMugicrew) {
    throw new Error('figures.json has no sessionMugicrew version: run the recording kit (recording-kit/reference.sh)');
  }
  if (typeof figuresFile.claudeCode !== 'string' || !figuresFile.claudeCode) {
    throw new Error('figures.json has no Claude Code version: run the recording kit (recording-kit/reference.sh)');
  }
  return `mugicrew ${figuresFile.sessionMugicrew} · Claude Code ${figuresFile.claudeCode}`;
}

// The callouts a snapshot carries: [{ row, label }], `row` a 0-based screen row (0..29) of the
// 120x30 frame. Figures without any get none.
export function calloutsFor(manifest, name) {
  const callouts = figureByName(manifest, name).callouts ?? [];
  for (const c of callouts) {
    if (!Number.isInteger(c.row) || c.row < 0 || c.row >= 30 || !c.label) {
      throw new Error(`figure "${name}": callout row ${c.row} is not a screen row 0..29 with a label`);
    }
  }
  return callouts;
}
