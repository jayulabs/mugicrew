# ADR 0425: mugicrew bd core's Create carries Metadata and one reversed form, an incoming blocks Dep

Status: Accepted
Date: 2026-11-02

Amends ADR 0413 (mugicrew-create-is-a-single-insert-or-a-read-then-create…).

## Context

ADR 0413 §3 kept every reversed dep, and every create that sets metadata, on the CLI
argv builder (`successorCreateArgs`). Reroute and raise Drafts need metadata at birth,
and the hold Errand must block its Chart in the same insert that creates it, or a crash
between Create and AddEdge leaves an Errand that blocks nothing. Neither was expressible
as a `CreateSpec`, so nami and luffy could not reach only `bd.Core`.

## Decision

1. **`CreateSpec.Metadata` (`Meta`; nil is unset)** is set at birth. The cli renders it as
   `--metadata <json>`; the fake stores it on the bead. `Successor.Metadata` is copied onto
   the CreateSpec instead of being refused.
2. **`CreateSpec.Incoming []Edge`** holds edges *to* the new bead: `To` empty, `From` and
   `Type` naming the source. Only `blocks` is accepted; any other type, or a set `To`, is
   refused before any write. The cli renders each as one `--deps` entry `blocks:<from>`
   (bd's reversed form: `<from>` depends on the new bead), joined with the forward Deps
   into the one `--deps` argument, so the create stays a single insert. This is the one
   reversed form §3 now allows; it never becomes Create-then-AddEdge.
3. **The fake lays each Incoming edge** as `from -> new (blocks)` through the edge rules
   `AddEdge` runs (cycle, type clash, ancestor/descendant), minus the dotted-ID pre-check.
   A refused edge leaves no bead.
4. `successorSpec` (no priority stamp) builds non-succession Drafts; `stampedSpec` stays
   limited to the succession seam. `NewErrand`, `NewLatch` and `NewOffshoot` stay on
   `successorCreateArgs` until a phase whose callers reach them moves them.

## Consequences

- ADR 0413's "no Metadata field" consequence is lifted.
- Contract rows pin create-with-metadata and create-with-incoming-blocks against real bd
  1.3.0 and the fake.
