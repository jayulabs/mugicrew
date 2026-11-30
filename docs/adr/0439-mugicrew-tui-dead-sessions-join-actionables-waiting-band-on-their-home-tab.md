# ADR 0439: Dead sessions join Actionable's waiting band on their bead's home tab

Status: Accepted
Date: 2026-11-29

Chart "Exited and gone sessions show in Actionable's waiting band on their
bead's home tab" (mc-oatlc), settled by its Survey (mc-oatlc.1) and finished in
place (ADR 0357). Amends ADR 0179 §1 and ADR 0180 §1. ADR 0171 §5, ADR 0170 §9
and ADR 0314 stand unchanged.

A Dead session (GLOSSARY) was easy to miss. An exited one showed only on its
tree row. A gone one left Ideate entirely, and on Defog and Execute it sat in
the frontier band looking ready while `enter` refused it. Each needs the human
and nothing else can clear it, so it is listed where the human looks first.

## Decision

1. **Gone.** A bead's session is gone when the bead is an in_progress HITL leaf
   or Initiative with no session, is not launching or held, is claimed by this
   device's actor or by nobody, and is not of a kind that rests claimed
   (Surgery, Errand, Discussion, Checkup: ADR 0170 §9). This is where `x`
   already offers recover for a missing session. A bead claimed by another
   device's actor is not gone.
2. **Band** (amends ADR 0179 §1). On Ideate, Defog and Execute, a bead with a
   Dead session whose home tab is that tab is listed in Actionable's waiting
   band, after the alive waiting rows, exited and gone mixed in beadCmp order.
   Dead wins over blocked and paused. A gone row therefore leaves the frontier
   band on Defog and Execute. There is no fourth band.
3. **Badge** (ADR 0171 §5 unchanged). A dead row does not count toward amber
   `●N`, which still means an agent waits on your reply. It counts toward the
   Actionable header and the light-blue badge.
4. **Row and keys.** Both read with the red `✕`. Exited: suffix
   `exited — enter resumes`; `enter` resumes, `x` drops. Gone: suffix
   `session gone — x recovers`; `enter` keeps its refusal line, `x` recovers.
   The tree twin keeps its row, and the two shade each other (ADR 0179 §5).
5. **Ideate's tree.** A Signal whose triage session is gone is listed in
   Ideate's tree again, under its Initiative or No Initiative. It counts as in
   triage, so it holds a P3 or P4 Initiative's group out of the Backlog.
6. **Initiatives** (amends ADR 0180 §1). An Initiative whose cut session is
   exited or gone joins Ideate's waiting band as its combined row, at any
   priority, drained or not. The drained one with an exited cut session moves
   there from the frontier band.
7. **Backlog** (ADR 0314 unchanged). A dead cut session still counts as none:
   a P3 or P4 Initiative's group stays in the Backlog, and its twin is the
   Backlog's header row for it.

## Considered Options

- **A fourth band between waiting and frontier.** Rejected: one more band for
  rows that share the waiting band's meaning, "this session needs you".
- **Count dead rows in amber.** Rejected: ADR 0171's objection holds. Amber
  means someone waits on a reply, and no agent waits behind a dead session.
- **Leave ADR 0180 §1 as it was.** Rejected: a dead cut session holds the
  Initiative's claim (ADR 0239 §5), the same stuck work a dead triage session
  is.
- **A dead cut session pulls a P3 or P4 group out of the Backlog.** Rejected:
  the waiting-band row alone makes it visible.

## Consequences

Out of scope: Discussion and Checkup sessions, whose home tab is Graph, which
has no Actionable; a closed bead's exited session; orphaned AFK claims, which
are not sessions (ADR 0391).
