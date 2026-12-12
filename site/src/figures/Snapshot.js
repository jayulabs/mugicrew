import React, { useEffect, useRef, useState } from 'react';
import { parseAnsi, runStyle } from './ansi.mjs';

export const COLS = 120;
export const ROWS = 30;
const NARROW = 700;

// A 120x30 screen as text, its font sized from the block's width so 120 columns fill it
// (ADR 0489). Under 700px the font is floored and the block scrolls sideways.
export function TextScreen({ ansi, callouts = [] }) {
  const ref = useRef(null);
  const [fs, setFs] = useState(8);
  useEffect(() => {
    const el = ref.current;
    const probe = el.querySelector('.snap-probe');
    const fit = () => {
      probe.style.fontSize = '100px';
      const cw = probe.getBoundingClientRect().width / 100;
      const f = ((el.clientWidth - 24) / (COLS * cw)) * 100;
      setFs(window.innerWidth < NARROW ? Math.max(f, 7.5) : Math.max(f, 5));
    };
    fit();
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const callout = new Map(callouts.map((c, n) => [c.row, { ...c, n: n + 1 }]));
  const lines = parseAnsi(ansi).slice(0, ROWS);
  while (lines.length < ROWS) lines.push([]);
  return (
    <div ref={ref} className="snap-real" style={{ fontSize: `${fs}px` }}>
      <span className="snap-probe" aria-hidden>{'─'.repeat(100)}</span>
      {lines.map((l, i) => (
        <div key={i} className="snap-real__line">
          {l.map(([st, t], j) => <span key={j} style={runStyle(st)}>{t}</span>)}{'​'}
          {callout.has(i) && (
            <span className="snap-callout" data-callout={callout.get(i).label} aria-hidden>
              ◀ {callout.get(i).n} {callout.get(i).label}
            </span>
          )}
        </div>
      ))}
    </div>
  );
}

export function Frame({ title, children, onZoom }) {
  const zoomKey = (e) => {
    if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onZoom(); }
  };
  return (
    <div className="snap-frame">
      <div className="snap-titlebar"><span aria-hidden>● ● ●</span><span>{title}</span></div>
      <div
        className={onZoom ? 'snap-zoomable' : undefined}
        onClick={onZoom}
        onKeyDown={onZoom ? zoomKey : undefined}
        role={onZoom ? 'button' : undefined}
        tabIndex={onZoom ? 0 : undefined}
        title={onZoom ? 'Click to enlarge' : undefined}
      >
        {children}
      </div>
    </div>
  );
}

// The enlarged view. `controls` (the Stepper's) stays in it; ← and → step through `onStep`,
// Esc closes. Focus moves into the dialog on open and back to what had it on close.
export function Overlay({ title, ansi, callouts, caption, controls, onStep, onClose }) {
  const box = useRef(null);
  useEffect(() => {
    const before = document.activeElement;
    box.current?.focus();
    return () => before?.focus?.();
  }, []);
  useEffect(() => {
    const h = (e) => {
      if (e.key === 'Escape') onClose();
      else if (onStep) onStep(e.key);
    };
    window.addEventListener('keydown', h);
    return () => window.removeEventListener('keydown', h);
  });
  return (
    <div className="snap-overlay" onClick={onClose}>
      <div className="snap-overlay__box" ref={box} tabIndex={-1} role="dialog" aria-modal onClick={(e) => e.stopPropagation()}>
        <Frame title={title}><TextScreen ansi={ansi} callouts={callouts} /></Frame>
        {controls}
        {caption && <p className="snap-overlay__cap">{caption}</p>}
        <button className="snap-overlay__close" onClick={onClose} aria-label="Close">✕ Esc</button>
      </div>
    </div>
  );
}

// One real TUI render (or session still). `title` is the title bar text:
// "mugicrew <v>" or "mugicrew <v> · Claude Code <v>".
export default function Snapshot({ ansi, title, callouts, children }) {
  const [zoom, setZoom] = useState(false);
  return (
    <figure className="snap">
      <Frame title={title} onZoom={() => setZoom(true)}><TextScreen ansi={ansi} callouts={callouts} /></Frame>
      {children && <figcaption>{children}</figcaption>}
      {zoom && <Overlay title={title} ansi={ansi} callouts={callouts} caption={children} onClose={() => setZoom(false)} />}
    </figure>
  );
}
