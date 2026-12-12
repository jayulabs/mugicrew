import React from 'react';
import manifest from '@site/recording-kit/snapshots.json';
import figures from './figures.json';
import Snapshot from './Snapshot';
import Stepper from './Stepper';
import stills from '@site/recording-kit/stills.json';
import { calloutsFor, figureByName, sessionTitleFor, stepperSteps, titleFor } from './manifest.mjs';

// Every committed snapshot, keyed by file name (webpack reads each .ansi as text).
const ctx = require.context('@site/static/snapshots', false, /\.ansi$/);
const ansiOf = (file) => ctx(`./${file}`);

// <Fig name="doctor">caption</Fig>: one real TUI render, found by its manifest name.
export function Fig({ name, children }) {
  return (
    <Snapshot ansi={ansiOf(figureByName(manifest, name).file)} title={titleFor(figures)} callouts={calloutsFor(manifest, name)}>
      {children}
    </Snapshot>
  );
}

// <StepperFig name="grilling-row" />: the manifest's steps of that name, as one stepper.
export function StepperFig({ name }) {
  const steps = stepperSteps(manifest, name).map(({ file, ...s }) => ({ ...s, still: ansiOf(file) }));
  return <Stepper steps={steps} title={titleFor(figures)} name={name} />;
}

// A session still, cut from the reference run's capture (ADR 0490): <StillFig name="triage-question" />.
// Its caption is the manifest's, unless the page gives one.
export function StillFig({ name, children }) {
  const still = figureByName({ figures: stills.stills }, name);
  return (
    <Snapshot ansi={ansiOf(still.file)} title={sessionTitleFor(figures)}>
      {children ?? still.caption}
    </Snapshot>
  );
}

// <StillStepper name="grilling-session" />: a session's run of stills as one stepper (ADR 0491).
export function StillStepper({ name }) {
  const steps = stepperSteps({ figures: stills.stills }, name).map(({ file, ...s }) => ({ ...s, still: ansiOf(file) }));
  return <Stepper steps={steps} title={sessionTitleFor(figures)} name={name} />;
}

// The finished to-do app running, from the reference run: the app's own screen, not mugicrew's.
export function AppFig({ children }) {
  return <Snapshot ansi={ansiOf(stills.app.file)} title="go run .">{children}</Snapshot>;
}
