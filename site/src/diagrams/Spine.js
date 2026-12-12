import React from 'react';
import Figure, { ArrowHead } from '../components/Figure';

const STAGES = [
  ['Signal', 'section 1'],
  ['Chart', 'sections 2–5'],
  ['Spec', 'section 6'],
  ['Checkpoint', 'sections 6–9'],
  ['Build', 'sections 6–7'],
];

// The spine for the to-do example, each stage labelled with the tutorial section where the reader meets it.
export default function Spine() {
  return (
    <Figure
      title="The spine: Signal, Chart, Spec, Checkpoint and Build, each labelled with the tutorial section where you meet it"
      caption="The spine, with the section where you meet each stage."
      viewBox="0 0 760 130"
    >
      {(id) => (
        <>
          <ArrowHead id={`${id}-arrow`} />
          {STAGES.map(([name, where], i) => {
            const x = 10 + i * 152;
            return (
              <g key={name}>
                <rect className="chart-figure__node" x={x} y="25" width="120" height="56" rx="8" />
                <text className="chart-figure__text" x={x + 60} y="50" textAnchor="middle">{name}</text>
                <text className="chart-figure__small" x={x + 60} y="69" textAnchor="middle">{where}</text>
                {i < STAGES.length - 1 && <path className="chart-figure__edge" d={`M${x + 120} 53 L${x + 150} 53`} markerEnd={`url(#${id}-arrow)`} />}
              </g>
            );
          })}
          <text className="chart-figure__small" x="380" y="112" textAnchor="middle">your to-do Signal travels left to right until it lands on main</text>
        </>
      )}
    </Figure>
  );
}
