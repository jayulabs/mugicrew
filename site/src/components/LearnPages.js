import React from 'react';
import Link from '@docusaurus/Link';
import {useDocsSidebar} from '@docusaurus/plugin-content-docs/client';

// Every Learn page under the doors, in three columns: one per top-level
// sidebar group (Tutorial, Going further, Reference).
function pages(items) {
  return items.flatMap((item) => (item.type === 'category' ? pages(item.items) : [item]));
}

export default function LearnPages() {
  const sidebar = useDocsSidebar();
  const groups = (sidebar?.items ?? []).filter((item) => item.type === 'category');
  return (
    <div className="learn-columns">
      {groups.map((group) => (
        <section key={group.label} className="learn-columns__col">
          <h3>{group.label}</h3>
          <ul>
            {pages(group.items).map((page) => (
              <li key={page.href}>
                <Link to={page.href}>{page.label}</Link>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
