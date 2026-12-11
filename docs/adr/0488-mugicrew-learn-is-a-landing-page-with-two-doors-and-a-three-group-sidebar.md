# ADR 0488: Learn is a landing page with two doors and a three-group sidebar

Status: Accepted
Date: 2026-12-10
Amends: ADR 0403 (the-site-gains-a-learn-section…) §5 (navigation): the `/learn/*` sidebar is now the three groups below. The header item stays 'Learn' at `/learn`.

Chart mc-catqp.2 (TUI tutorial replaces the mugicrew docs' narrative guides),
settled at its prototype mc-catqp.2.3 with the human. The prototype is kept on
refs/mugicrew/prototypes/mc-catqp.2.

## Decision

1. **The sidebar shows three groups, all expanded:** Tutorial (its sections
   numbered 0–10), Going further, and Reference, under a top item for
   `/learn`. Reference shows Bead glossary, CLI verbs, Troubleshooting,
   Customization, and a Third-party support category holding GitLab and Jira.
2. **`/learn` is a landing page, not the tutorial's first section.** It says
   what the reader will build and explains following along versus reading.
   It has two doors: **Follow along**, which goes to section 0, and **Just
   read**, which goes to section 1. Below the doors it lists every page in
   three columns, one per group.
3. **Section 0 is "Set up to follow along" and holds only setup:** the
   prerequisites, the token and time note, the empty repo,
   `mugicrew init workspace` and `doctor`. Its title tells a reader from the
   sidebar alone that they can skip it. What you'll build and the choice
   between following and reading move up to the landing page.
4. **Previous and next links** run from the landing page through sections
   0–10 and on into Going further. Reference pages have no previous or next
   links: they are for looking things up, not for reading in order.

## Considered Options

- **The tutorial starts at `/learn`**, with section 0 as the index and a box
  inside it for readers to skip ahead. Rejected: reference readers land on
  setup steps, and a reader learns they can skip it only once they are on the
  page.
- **Two sidebars, one for Tutorial and one for Reference, behind a toggle**,
  with the tutorial grouped into parts and a list of the sections already
  read. Rejected: the toggle hides one half of Learn from each page, and the
  parts add a layer that eleven sections don't need.
