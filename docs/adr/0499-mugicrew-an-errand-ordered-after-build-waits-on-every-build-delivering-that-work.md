# ADR 0499: An Errand ordered `after: build` waits on every Build that delivers that work

Status: Accepted
Date: 2026-12-11
Amends ADR 0113 (mugicrew-task-production-and-ordering-against-checkpoint-lands) §6, the ordering-lines row of ADR 0354 (mugicrew-the-task-kind-is-renamed-errand)'s vocabulary table, and ADR 0402 (mugicrew-a-remnant-s-respin-carries-builds-and-critiques-and-leaves-every-other-stranded-child-closed) §3.

Chart "An Errand can be ordered after a Build's work, so it is not released before that work integrates".

## Context

A Spec's `## Errands` entry could be ordered only against its own Checkpoint's land or against another Errand. Zoro files Errands before any Build, so the Spec author has no Build id to name. An Errand that needs a Build's work was released as soon as its other blockers cleared, and a human could walk it while that Build was unstarted. The same gap reopens when a Build closes without being built (a pivot sweep, a strand, a Build withdraw).

## Decision

1. **Vocabulary.** An Errand entry may carry `after: build <work>`, where `<work>` names one of the Spec's Build-sliceable Implementation Decisions by heading or clear gist. It may repeat, combines with `before: land`, `after: land` and `after: <Errand title>`, and is allowed on an adopted `errand: <id>` entry. The line is stripped from the filed description like every other ordering line. `mugicrew errand new` gains no flag.
2. **Resolution.** Slicing order is unchanged: Errands are filed first, Builds after. Before laying any Build, Zoro maps each line to every planned Build that delivers any part of the work, not only the last in a chain.
3. **The edge rides the Build's create.** Each resolved Build is laid with `--deps blocks:<errandID>` in its own `bd create`, once per Errand it gates; `<errandID>` is the id `mugicrew errand new` printed, or the adopted entry's id. A closed adopted Errand is skipped and gets no edge. A Build closes built only after it integrates on the Checkpoint branch, so the Errand is released only once the work is there. Re-run guards are unchanged: a Build already laid already carries its edge.
4. **Loud failure.** A line that maps to no planned Build fails the slice, naming the entry and the line, and lays no Build.
5. **No-Builds exception.** In a slice that lays no Builds every `after: build` line is dropped, and an entry left with no flags is filed `--after <checkpointID>` as today.
6. **Pivot (confirm or escalate).** The pivot session reads, beside the Errands blocking the Checkpoint, every open Errand blocked by one of the Checkpoint's Builds, and puts each to the human. An adopted one is re-declared in the corrected Spec as `errand: <id>`, an `after: build <work>` line naming the corrected Spec's decision, and `before: land` if it held the old Checkpoint. Nothing holds the Errand in the gap between the sweep and the corrected slice: only a human launches an Errand, and that human has just decided on it.
7. **Strand.** Strand records each open Errand blocked by an unstarted Build it sweeps as an `Errand: <id> <title> (an after-build hold: …)` line on the Remnant, and adds a Remnant blocks edge to the Errand, both before the force-close and each only if missing. An Errand that is also before-land is recorded once, as before-land, and still gets the edge. Respin blocks each such Errand on the respin Checkpoint; offshoot blocks it on the offshoot Signal (Carry moves the edge along the succession); drop leaves it open, released, and names it in the drop's result and event. Before-land Errands keep ADR 0402 §3's handling.
8. **Build withdraw.** A withdraw keeps releasing such an Errand rather than closing it, but the plan lists it apart from released Builds, marked as an Errand whose work is dropped, not toggleable; the CLI output and the event name it distinctly.
9. **Initiative cancel** is unchanged: it already withdraws member Errands.

## Consequences

An `after: build` Errand stays unready until every delivering Build closes built. A deliberate simplification: an Errand both before-land and after-build is carried by respin as the land hold only, since carrying both would make a cycle.
