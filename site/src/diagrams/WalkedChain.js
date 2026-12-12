import React from 'react';
import Figure, { ArrowHead } from '../components/Figure';

const BEADS = [
  ['Signal', 'HITL'],
  ['Triage', 'HITL'],
  ['Survey', 'HITL'],
  ['Defog', 'HITL + AFK'],
  ['Approval', 'HITL'],
  ['Spec', 'AFK'],
  ['Builds', 'AFK'],
  ['Review', 'AFK'],
  ['Approval', 'HITL'],
  ['Landing', 'AFK'],
];

// The beads the tutorial walked, each marked HITL or AFK.
export default function WalkedChain() {
  return (
    <Figure
      title="The walked chain: the beads this tutorial walked, each marked HITL (your turn) or AFK (the crew's)"
      caption="The chain you walked, in two rows: each bead is marked HITL (yours) or AFK (the crew's)."
      viewBox="0 0 760 210"
    >
      {(id) => (
        <>
          <ArrowHead id={`${id}-arrow`} />
          {BEADS.map(([name, who], i) => {
            const row = Math.floor(i / 5);
            const x = 10 + (i % 5) * 150;
            const y = 20 + row * 90;
            const afk = who === 'AFK';
            return (
              <g key={`${name}${i}`}>
                <rect className={`chart-figure__node${afk ? ' chart-figure__hot' : ''}`} x={x} y={y} width="120" height="54" rx="8" />
                <text className={afk ? 'chart-figure__on-hot' : 'chart-figure__text'} x={x + 60} y={y + 24} textAnchor="middle">{name}</text>
                <text className={afk ? 'chart-figure__on-hot' : 'chart-figure__small'} x={x + 60} y={y + 43} textAnchor="middle">{who}</text>
                {i % 5 < 4 && <path className="chart-figure__edge" d={`M${x + 120} ${y + 27} L${x + 148} ${y + 27}`} markerEnd={`url(#${id}-arrow)`} />}
              </g>
            );
          })}
          <text className="chart-figure__small" x="380" y="195" textAnchor="middle">HITL: your turn · AFK (filled): the crew works alone</text>
        </>
      )}
    </Figure>
  );
}
