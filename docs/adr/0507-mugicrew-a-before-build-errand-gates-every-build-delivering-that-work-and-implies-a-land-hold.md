# ADR 0507: An Errand ordered `before: build` gates every Build that delivers that work and implies a land hold

Status: Accepted
Date: 2026-12-12
Amends ADR 0113 (mugicrew-task-production-and-ordering-against-checkpoint-lands) §6 and the ordering-lines row of ADR 0354 (mugicrew-the-task-kind-is-renamed-errand)'s vocabulary table. Builds on ADR 0499 (mugicrew-an-errand-ordered-after-build…).

Spec "A Spec's Errand can be ordered before: build, so every Build delivering that work waits for the Errand's external step".

## Context

An Errand entry could say what it waits for (`after: build`), but not that a Build's work needs the Errand's external step first. A Build needing a minted token or a recorded run was released as soon as its other blockers cleared, and the only ordering was an edge added by hand that no slice or corrected Spec could reproduce.

## Decision

1. **Vocabulary.** An Errand entry may carry `before: build <work>`, the mirror of `after: build <work>`; `<work>` names one of the Spec's Build-sliceable Implementation Decisions by heading or clear gist. It may repeat, combines with `before: land`, `after: <Errand title>` and `after: build`, and is allowed on an adopted `errand: <id>` entry. It is stripped from the filed description. `mugicrew errand new` gains no flag.
2. **Resolution.** Zoro maps each line to every planned Build that delivers any part of the work, not only the first in a chain.
3. **Implied land hold.** `before: build` implies `before: land`: a filed entry gets `--before <checkpointID>` even with no explicit line, and an adopted entry gets `bd dep add <checkpointID> <errand>` if missing. The Errand so joins the Initiative, shows in the pivot's held-Errands read and is carried by strand like any before-land Errand.
4. **The edge rides the Build's create.** Each resolved Build is laid with `--deps blocked-by:<errandID>` in its own `bd create`, once per gating Errand, beside any `blocks:<errandID>` from an `after: build` line. A closed adopted Errand is skipped and gets no edge. Errands are still filed before Builds; a re-run's guards hold.
5. **Plan first, then check cycles.** Zoro plans the whole slice (Builds and `blocks` edges) before filing any Errand. For an Errand E gating the Builds G, with W what E waits for (its own `after:` lines plus those of every Errand it reaches through `after: <Errand>`), the slice fails loudly, naming the entries and lines and filing nothing, when (a) W includes `after: land`, because the land waits for G through membership, which `bd dep add` does not catch; or (b) W includes `after: build X` and some Build of G equals, or transitively comes before, some Build of X.
6. **Loud failure.** A `before: build` line that resolves to no planned Build fails the slice, naming the entry and the line, before anything is filed.
7. **No-Builds slice.** Every `before: build` line is dropped with its implied `before: land`; an entry left with no flags is filed `--after <checkpointID>`; the cycle and no-resolution checks do not apply.
8. **Pivot.** An adopted held Errand that gated Builds keeps `before: build <work>` beside `before: land` in the corrected Spec, so the corrected slice re-adds the edges.
9. **Strand needs no new case.** The Errand is before-land, so strand handles it as such; respin carries only the land hold and the refiled Builds get no Errand edge.
10. **Close.** An Errand closed without its step (withdrawn, cancelled, left out of a corrected Spec) releases its Builds. No close path changes.

## Consequences

A gated Build stays unready until the Errand closes. Abandoning an external step remains the human's explicit act.
