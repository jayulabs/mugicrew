import React from 'react';
import Figure, { ArrowHead } from '../components/Figure';

const STEPS = ['Spec', 'Checkpoint cut', 'Builds integrate', 'Review', 'Approval', 'Landing', 'main'];

// The to-do Checkpoint from Spec to main.
export default function CheckpointLifecycle() {
  return (
    <Figure
      title="Checkpoint lifecycle for the to-do Checkpoint: Spec, Checkpoint cut, Builds integrate, Review, Approval, Landing, main"
      caption="The to-do Checkpoint's life: nothing reaches main until you approve and the Landing runs."
      viewBox="0 0 760 130"
    >
      {(id) => (
        <>
          <ArrowHead id={`${id}-arrow`} />
          {STEPS.map((s, i) => {
            const x = 6 + i * 108;
            const hot = s === 'main';
            return (
              <g key={s}>
                <rect className={`chart-figure__node${hot ? ' chart-figure__hot' : ''}`} x={x} y="35" width="86" height="54" rx="8" />
                <text className={hot ? 'chart-figure__on-hot' : 'chart-figure__small'} x={x + 43} y="66" textAnchor="middle">{s.length > 12 ? s.split(' ')[0] : s}</text>
                {s.length > 12 && <text className="chart-figure__small" x={x + 43} y="80" textAnchor="middle">{s.split(' ').slice(1).join(' ')}</text>}
                {i < STEPS.length - 1 && <path className="chart-figure__edge" d={`M${x + 86} 62 L${x + 106} 62`} markerEnd={`url(#${id}-arrow)`} />}
              </g>
            );
          })}
          <text className="chart-figure__small" x="380" y="115" textAnchor="middle">you approve at Approval · Franky integrates Builds · Jinbe lands</text>
        </>
      )}
    </Figure>
  );
}
