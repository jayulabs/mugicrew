import React from 'react';
import Figure, { ArrowHead } from '../components/Figure';

const BEADS = [
  ['Research', 'AFK', 'the crew answers'],
  ['Grilling', 'HITL', 'you answer'],
  ['Prototype', 'HITL', 'you look and pick'],
];

// The to-do Chart with its three defog beads beside it, each labelled with its kind and who answers it.
export default function TodoFog() {
  return (
    <Figure
      title="Fog on the to-do Chart: the Chart with three defog beads, Research (AFK), Grilling (HITL) and Prototype (HITL)"
      caption="The to-do Chart and its three defog beads: each is labelled with its kind and who answers it."
      viewBox="0 0 720 230"
    >
      {(id) => (
        <>
          <ArrowHead id={`${id}-arrow`} />
          <rect className="chart-figure__node chart-figure__hot" x="20" y="85" width="170" height="60" rx="8" />
          <text className="chart-figure__on-hot" x="105" y="112" textAnchor="middle">Chart</text>
          <text className="chart-figure__on-hot" x="105" y="132" textAnchor="middle">to-do list</text>
          {BEADS.map(([kind, who, note], i) => {
            const y = 15 + i * 72;
            return (
              <g key={kind}>
                <path className="chart-figure__route" d={`M190 115 C260 115 270 ${y + 28} 330 ${y + 28}`} markerEnd={`url(#${id}-arrow)`} />
                <ellipse className="chart-figure__fog" cx="500" cy={y + 28} rx="165" ry="34" opacity=".85" />
                <text className="chart-figure__text" x="500" y={y + 24} textAnchor="middle">{kind} · {who}</text>
                <text className="chart-figure__small" x="500" y={y + 43} textAnchor="middle">{note}</text>
              </g>
            );
          })}
        </>
      )}
    </Figure>
  );
}
