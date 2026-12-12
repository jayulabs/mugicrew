import React from 'react';

// An aside box in a tutorial page: a plain "Aside" for an alternative path, or
// "Aside · rarely happens" (`rare`) for a rare failure. `title` names the aside.
export default function Aside({ rare = false, title, children }) {
  const label = rare ? 'Aside · rarely happens' : 'Aside';
  return (
    <aside className={`aside-box${rare ? ' aside-box--rare' : ''}`}>
      <p className="aside-box__label">
        <strong>{title ? `${label}: ${title}` : label}</strong>
      </p>
      {children}
    </aside>
  );
}
