# ADR 0428: mugicrew jinbe's phase-5 Checkpoint stops short of its close-out ledger and ClearHolds

Status: Accepted
Date: 2026-11-05

## Context

Phase 5 of the Initiative "bd behind one bead-level interface" was charted to move all of
jinbe onto `bd.Core`. The inventories put that at about +4k / −3.3k, roughly 1.2–1.4× phase 3
(a0d9eb7e), with design fog phase 3 lacked: Serializers for about 11 description writes, and
claim gaps for post-close markers, container writes and overlapping claims
(docs/research/jinbe-tests-bd-stubs-and-bdtest-gaps.md,
docs/research/jinbe-spawn-sites-and-the-claims-that-serialize-them.md).

## Decision

The phase-5 Spec narrows to a per-file boundary. It deletes every bd re-export var in
`jinbe.go`, `remnant.go` and `mrwatch.go`, including Requested Conflict's `supersede`,
`blockedOn` and `addBlocks`. It moves their tests onto a seeded bdtest graph: the 239 on
`stubJinbeSeams`, `stubRollbackSeams` and `stubRenumber`, plus Requested Conflict's 6.
`closeout.go` (`signalsFrom`, `carriersFrom`, `pivotByID`, `appendNotes`) and `holds.go`
(`holdTargets`, `holdClose`) keep their vars. They pass to one offshoot Signal, together
with the new Core notes-append behaviour and the Serializer posture for ClearHolds.
`closeOutRun` changes only as far as deleting `updateBody` and `showBead` requires.
`appendNotes` stays a stubbable var, becoming a closure directly over `bd.Update`.

The cut follows the rigs, not the bead kinds. Checkpoint, Landing and MR Watch share
`stubJinbeSeams`, so a cut by kind (for example Checkpoint, Landing and Rollback only) would
leave that rig half-migrated on both sides. The cut removes the only new Core behaviour and
about 16% of the bd-stubbing tests, which brings the Checkpoint near phase 3's size. The
decision rests on the inventory estimate; no rig was converted to measure it first.

## Consequences

- Until the offshoot lands, jinbe still reaches the bd CLI through `appendNotes`
  (`--append-notes`). A seeded-graph test that reaches the close-out leg therefore has to
  keep `appendNotes` stubbed.
- ClearHolds leaves the scope of "Serializer posture for jinbe's writes under no held claim".
  The offshoot carries that question.
