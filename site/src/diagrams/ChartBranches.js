import React from 'react';
import Figure, { ArrowHead } from '../components/Figure';

// main, with chart/todo-… cut from it, collecting two commits, then landing back as one commit.
export default function ChartBranches() {
  return (
    <Figure
      title="Branch topology: main, with chart/todo-… cut from it, collecting the Grilling's and the Research's commits, then landing back on main as one commit"
      caption="The Chart's work gathers on chart/todo-… and reaches main as one commit."
      viewBox="0 0 720 220"
    >
      {(id) => (
        <>
          <ArrowHead id={`${id}-arrow`} />
          <path className="chart-figure__main" d="M30 60 L690 60" />
          <text className="chart-figure__text" x="30" y="40">main</text>
          <circle className="chart-figure__waypoint" cx="90" cy="60" r="7" />
          <circle className="chart-figure__waypoint" cx="600" cy="60" r="7" />
          <text className="chart-figure__small" x="600" y="40" textAnchor="middle">landed: one commit</text>
          <path className="chart-figure__edge" d="M90 60 C110 60 110 160 150 160 L450 160 C560 160 570 66 598 62" markerEnd={`url(#${id}-arrow)`} />
          <text className="chart-figure__text" x="150" y="190">chart/todo-…</text>
          <circle className="chart-figure__waypoint" cx="270" cy="160" r="7" />
          <text className="chart-figure__small" x="270" y="140" textAnchor="middle">Grilling's commit</text>
          <circle className="chart-figure__waypoint" cx="400" cy="160" r="7" />
          <text className="chart-figure__small" x="400" y="140" textAnchor="middle">Research's commit</text>
          <text className="chart-figure__small" x="90" y="88" textAnchor="middle">cut</text>
        </>
      )}
    </Figure>
  );
}
