# ADR 0427: The lens pages are retired, and their diagrams move into Learn

Status: Accepted; §3 amended by ADR 0489 (tutorial-snapshots-are-real-tui-renders…): no diagram carries over into the tutorial
Date: 2026-11-03
Supersedes: ADR 0363 (explainer-is-pick-your-lens…) in full; ADR 0366 (explainer-is-five-pages-for-the-deciding-stranger…) §2 (pages) and §6 (navigation); ADR 0403 (the-site-gains-a-learn-section…) §2 (the three lenses stay) and §5's "the five explainer pages stay sidebar-less".

Chart mc-k6k1r.15 (lens pages retired from the mugicrew site), settled at its
Survey mc-k6k1r.15.1 with the human. The human dropped the lens doors from `/`
under ADR 0422 (the-landing-page-is-the-human-s-own-copy…) because the lenses
were "fighting the design too much". This ADR retires the lens pages from the
whole site.

## Decision

1. **The lens pages are gone.** `/workspace`, `/framework` and `/game` are
   deleted, along with their build routes, their check scripts and the test
   fixtures that assert them. `LensLinks` is deleted too. The site no longer
   frames mugicrew as three lenses.
2. **The old URLs return 404.** They get no redirect.
3. **Only diagrams move into Learn**, each with its caption unchanged. No lens
   prose moves.

   | Diagram | Goes to |
   |---|---|
   | FogChart | Working the spine, "3. Defog the Chart" |
   | CheckpointLifecycle | Working the spine, "6. The Checkpoint and its Builds" |
   | ChainDiagram | Basic concepts, "The spine" |
   | MembershipDiagram | Basic concepts, "Beads, kinds and crewmates" |
   | BranchTopology | Basic concepts, "Land" |
   | LoopDiagram | Deleted |

4. **The recordings shown only on the lens pages are deleted.** That covers
   `graph-map`, `loop-start-ps` and `tui-stats`, together with their VHS tapes.
5. **Learn's links to the lenses change.** Basic concepts drops its sentence
   about the three lenses. In Working the spine, the "flow as a picture" link
   now points to Basic concepts, "The spine".
6. **Navigation.** The header shows Learn · Try it on the left, with GitHub and
   npm on the right.

## Considered Options

- **Moving lens prose into Learn**, for example as a "How it works" guide built
  from the framework lens. Rejected because every page is to be rewritten in
  the human's own words, so crew prose moved now would only add to that rewrite.
- **Rescuing nothing.** Rejected because the diagrams explain mechanics that
  Learn's guides cover in text only.
- **Keeping the lens-only recordings.** Rejected because they have visual bugs
  and have to be re-recorded anyway.
- **Redirecting the old URLs** to `/learn` or to the guide that took each
  diagram. Rejected in favour of a plain 404.
- **Keeping LoopDiagram.** Rejected because its "chart, decide, land" framing
  belongs to the game lens and overlaps ChainDiagram.

## Consequences

The site's `/learn` is now the stranger's way in from the header as well as
from the landing page's Learn band. This ADR's Checkpoint has to land after
the landing-page Checkpoint removes the lens doors from `/`, or those doors
will link to pages that no longer exist.
