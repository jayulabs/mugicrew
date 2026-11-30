# ADR 0443: A Chart's local land is gated, and a failure files a gate-failed chart-conflict

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0152 (mugicrew-a-failed-gate-build-files-a-base-pinned-critique…) §1–§2 and
  §5–§7, which are written for a Checkpoint only;
- ADR 0011 (mugicrew-chart-conflict-policy), whose chart-conflict gains a variant;
- ADR 0388 (mugicrew-a-chart-lands-through-an-approval…), whose Landing now passes
  the land gate before it lands.

Chart "A Chart's local land is refused when its composed commit fails the
Workspace's land gate", settled by its Survey. Under `land_strategy = "local"`
only a Checkpoint's Landing ran the land gate; a Chart's went straight to the
land. The Spec "lineage scan verb, run by a land gate_command over every
Stock-bound app" listed gating Chart lands as out of scope. A Chart land then put
a research note with three denylisted host-path lines on mainline, and the next
Checkpoint's Landing closed `obsolete: build failed` on a file outside its diff.

## Decision

1. **A Chart's Landing under local runs the land gate.** It is the same gate a
   Checkpoint's runs (the Workspace's or the context's `gate_command` or nix gate
   key), on the Chart's composed commit, through the same compose, gate, same-base
   land sequence (ADR 0150 (mugicrew-the-land-gate-builds-the-composed-squash…)),
   with the same `gate.*` events, three-attempt bound and 15m timeout. There is no
   Chart-specific gate key, skip or timeout. No gate key in scope logs
   `gate.skipped`, as for a Checkpoint.
2. **A Chart that lands as a bead pin stays ungated.** It adds no commit to
   mainline (ADR 0358), so there is nothing to gate.
3. **A builder failure files a `gate-failed` chart-conflict.** The Landing closes
   `obsolete: build failed` and files a chart-conflict of a new variant,
   `gate-failed`, as a member of the Chart, discovered-from the Landing. Its body
   carries what the gate Critique carries (ADR 0152 §3, ADR 0361
   (mugicrew-a-command-gate-names-its-cmd…) §3): the `Base:` and `Tip:` pins, the
   exit code or failing `.drv`, the last 80 lines of the log, and the repro. An
   infra failure leaves the Landing open, as for a Checkpoint. Before it gates, the
   Landing looks for an open `gate-failed` chart-conflict at its own (pin, base)
   and, finding one, closes `obsolete: build failed` without running the gate.
4. **Nami resolves it AFK, in docs only.** The resolve session rebases the Chart
   branch onto the pinned base, runs the repro, and edits docs until the gate
   passes. It may edit any doc the gate names (docs, glossary, crew docs),
   including one already on mainline that the Chart never changed. There is no
   attribution to mainline, as in ADR 0152 §7. It never edits code.
5. **A failure docs can't fix escalates.** The session escalates through the
   chart-conflict's existing grilling, and the human's answer decides. The usual
   answer is a Signal that blocks the Chart until its fix lands; the chart-conflict
   then closes `moot:` and the Chart re-drains.
6. **The handler does not re-run the gate.** The existing post-resolve check is
   kept, with one assertion relaxed (§10). The proof that the fix worked is the next Landing's
   gate; a fix that did not work files a fresh `gate-failed` at the new pin.
7. **The fix moves the branch, so a fresh Approval follows** (ADR 0388 §3).
   Nothing new holds the re-land: an open chart-conflict already keeps the Chart
   undrained.
8. **The gate runs at the land only.** It does not run before the Approval spawns
   or at an integrate onto the chart branch. A failure therefore costs one extra
   Approval from the human.
9. **gitlab is unchanged.** The MR pipeline is the gate there, and a real failure
   on a Chart still holds it on an Errand (ADR 0188
   (mugicrew-jinbe-watches-the-merge-request-pipeline…) §5).

10. **The post-resolve check keeps its three assertions; the third is relaxed to
    Markdown paths for `gate-failed`.** §4 lets the resolver edit a doc the Chart
    never changed, but assertion 3 fails any changed path outside the Chart's own
    diff. For `gate-failed` only, a stray path that is a Markdown file passes; any
    other stray path fails as before, naming the path. Assertions 1 (no rebase in
    progress, clean tree, base an ancestor of HEAD) and 2 (no numbered-file clash)
    run unchanged, and the plain and replay checks are unchanged. The check is the
    coarse Go backstop for "docs only, never code"; the prompt carries the finer
    rule. Prompt templates are Markdown too: the prompt forbids editing them, the
    check does not catch them, and that is deliberate.

11. **`Moot: <why>` is the door for item 5's `moot:` close.** Nothing named one, and
    the backstop's off-pin moot does not fit. The chart-conflict session's outcome
    contract gains `Moot: <one-line why>`, valid only for a `gate-failed` chart-conflict
    with a closed `answered:` grilling blocker whose binding answer says the fix is
    someone else's. Go then runs no check and no integrate, restores the effort tree to
    its start and closes the bead `moot: <why>` on publish. The Chart branch does not
    move, so its Approval stands; the blocking Signal's open edge holds the land, and
    once that fix lands the next Landing gates afresh on a new base. For any other
    variant, or with no such grilling, `Moot:` is a failed run and the bead stays open.

12. **A `gate-failed` run that ends `Escalate:` publishes nothing.** §11 promises that
    `Moot:` leaves the Chart branch where the Approval saw it, but an earlier run that
    escalated had already rebased and committed docs, and the backstop's integrate
    published that onto the Chart branch (Replace) before the answer came. For this
    variant only, the `Escalate:` arm restores the effort tree to the session start
    before it files the grilling, as `Moot:` does, so the Chart branch stays at its
    `Tip:` pin until a run ends `Resolved:`, and the next run redoes the rebase. This
    departs from ADR 0079 (mugicrew-afk-chart-conflict-escalates…) §2, which keeps a
    finished rebase's progress; the other variants still do.

## Considered Options

- **A hold Errand, as under gitlab.** Rejected. The failure seen was a doc scrub a
  crewmate can make unattended. ADR 0188 §5 reasoned that a docs-only branch
  failing CI points at main or the CI config; the lineage scan in the gate shows a
  Chart's own docs can fail it.
- **Re-opening defog, as an Approval rework does.** Rejected. A gate failure is a
  defect in a doc, not an open decision.
- **A Critique on the Chart.** Rejected. A Chart has no Builds and no Franky; the
  chart-conflict already carries the pins, the AFK resolver, the escalation and
  the fresh Approval.
- **Letting the resolver edit code.** Rejected. It would land code with no Spec,
  Build or Review.
- **Limiting the resolver to files the Chart changed.** Rejected. A bad doc
  already on mainline would fail every later Chart until a human stepped in.
- **A mechanical gate re-run before the chart-conflict closes.** Rejected. The
  land gate re-runs in full on the new commit anyway, and it would put a second
  gate site in Nami.
- **Also gating before the Approval spawns.** Not taken here. It saves the human
  an Approval per failure at the cost of a second gate site outside Jinbe's land
  path, with one failure seen so far. It is filed as a follow-up Signal.
- **A scan-only or cheaper gate for Charts.** Rejected at triage and on cost.

## Consequences

- The mugicrew build's source excludes `apps/mugicrew/docs/` (bar
  `bead-lifecycle.md`) and `GLOSSARY.md`, so on a Chart that changes only those
  both nix builds of this Workspace's gate are cache hits and the lineage scan does
  the real work. Gate passes on an unchanged source took 3–35s in the event log. A
  Chart that changes a build input (crew docs, `bead-lifecycle.md`, anything under
  `apps/rtfd/`) pays a full run: 3–13 minutes observed, median about 4.
- More Landings are gated, so mainline moves under a running gate slightly more
  often (ADR 0362 (mugicrew-a-command-gate-re-runs-in-full…)).
- Local and gitlab now differ on a Chart's gate failure: a chart-conflict under
  local, an Errand under gitlab.
