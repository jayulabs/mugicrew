# ADR 0508: The site has no /try page, and its header links Install to the install guide

Status: Accepted
Date: 2026-12-12
Amends: ADR 0366 (explainer-is-five-pages…) (the page list: `/try` goes). ADR 0427 (the-lens-pages-are-retired…) §6 (navigation). ADR 0506 (the-landing-page-is-a-crew-drafted-split-hero…) ("the navbar is unchanged"). ADR 0493 (learn-is-one-tui-only-tutorial…) §4 (the first-signal tape and stub-triage no longer stay). ADR 0365 (explainer-tui-recordings-are-hand-run-vhs-tapes…) (the tape set).

Chart mc-catqp.21 (the mugicrew site has no /try page and leads with Learn),
settled with the human in its Survey. `/` now leads to Learn (ADR 0506) and
links setup only at `/try/install`, so the `/try` page's three commands and
its first-Signal walk-through duplicate what Learn and the install guide
already say better.

## Decision

1. **`/try` is deleted.** The site's pages are `/`, Learn and `/try/install`,
   which still renders `docs/install.md` unedited. `/try` returns a plain 404,
   with no redirect: the site is not live yet, so nothing links to it from
   outside. The build check lists the routes it expects, so a `try.html`
   that comes back fails as an unexpected page.
2. **The header item is Install.** The left header is `Learn · Install`, and
   Install links `/try/install`. This replaces `Learn · Try it` from ADR 0427
   §6, which ADR 0506 kept.
3. **Recordings only `/try` showed are deleted.** These are the `install` and
   `first-signal` tapes, their MP4s and posters, and `stub-triage/claude`, the
   scripted stand-in that only the first-signal tape ran against. The
   recording kit's tape set is now hero-loop alone. The install recording
   cannot move to `/try/install` because that page renders `docs/install.md`
   unedited.
4. **Nothing on `/try` moves.** The install guide already covers its "Once
   per repo" section (`mugicrew init workspace` from a worktree). The footer
   carries the GitHub and npm links from "Where next".
5. **The checks follow.** The Try it page check goes. The style check's left
   header is `Learn, Install`. The hero check already fails on a `/try` link.

## Considered Options

- **Keeping the header item as Try it, or dropping it.** Rejected. Without a
  header item, `/try/install` is reachable only from `/` and two Learn pages.
  A Try it label would point at a page that is an install guide.
- **Redirecting `/try`.** Rejected: there are no outside links to keep working.
