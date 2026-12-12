import React, { useEffect, useState } from 'react';
import { Frame, Overlay, TextScreen } from './Snapshot';
import { canNext, canPrev, clampStep, nextStep, prevStep, stepCount, stepForKey } from './stepper-state.mjs';

function Controls({ steps, i, setI }) {
  const n = steps.length;
  return (
    <div className="stp-controls">
      <button onClick={() => setI(prevStep(i, n))} disabled={!canPrev(i)} aria-label="Previous step">← Prev</button>
      <span className="stp-dots">
        {steps.map((s, k) => (
          <button key={k} className={k === i ? 'on' : undefined} aria-pressed={k === i} onClick={() => setI(clampStep(k, n))}>
            {s.label}
          </button>
        ))}
      </span>
      <span className="stp-count">{stepCount(i, n)}</span>
      <button onClick={() => setI(nextStep(i, n))} disabled={!canNext(i, n)} aria-label="Next step">Next →</button>
    </div>
  );
}

// A run of stills that shows one thing changing (ADR 0491). steps: [{ label, still, caption }],
// `still` an ANSI string. Before hydration (and with no JavaScript) every step is its own
// numbered figure; hydration swaps in the single-frame stepper.
export default function Stepper({ steps, title, name }) {
  const n = steps.length;
  const [hydrated, setHydrated] = useState(false);
  const [i, setI] = useState(0);
  const [zoom, setZoom] = useState(false);
  useEffect(() => setHydrated(true), []);
  const step = (key) => {
    const k = stepForKey(key, i, n);
    if (k !== null) setI(k);
  };
  if (!hydrated) {
    return (
      <div className="stp-stacked" data-stepper={name}>
        {steps.map((s, k) => (
          <figure key={k} className="snap">
            <Frame title={title}><TextScreen ansi={s.still} /></Frame>
            <figcaption><span className="stp-num">{k + 1}/{n}</span> {s.caption}</figcaption>
          </figure>
        ))}
      </div>
    );
  }
  const s = steps[i];
  const controls = <Controls steps={steps} i={i} setI={setI} />;
  return (
    <figure
      className="snap stp"
      tabIndex={0}
      aria-roledescription="carousel"
      onKeyDown={(e) => {
        const k = stepForKey(e.key, i, n);
        if (k !== null) { e.preventDefault(); setI(k); }
      }}
    >
      <Frame title={title} onZoom={() => setZoom(true)}><TextScreen ansi={s.still} /></Frame>
      {controls}
      <figcaption aria-live="polite">{s.caption}</figcaption>
      {zoom && (
        <Overlay title={title} ansi={s.still} caption={s.caption} controls={controls} onStep={step} onClose={() => setZoom(false)} />
      )}
    </figure>
  );
}
