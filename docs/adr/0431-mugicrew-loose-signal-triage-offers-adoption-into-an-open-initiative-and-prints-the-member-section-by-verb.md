# ADR 0431: mugicrew loose-Signal triage offers adoption into an open Initiative and prints the member section by verb

Status: Accepted
Date: 2026-11-25
Amends: ADR 0255 (member-triage-places-the-signal-in-the-phases…) §1/§3.

From Chart mc-2ku6j (Loose-Signal triage offers placement into any open
Initiative, and parks a later-phase Signal as member triage does), settled by
its Survey mc-2ku6j.1.

## Context

ADR 0255 gave a member Signal's triage a Go-built member section: place the
Signal in the Phases before any outcome, and park a later-phase one by close.
The section is built once, at launch, and only for a Signal whose parent is
already an open Initiative. A plain loose Signal (no parent, not an offshoot of
a member, Require Initiatives off) is shown no Initiatives at all, so one that
belongs to an Initiative's later phase is charted instead of parked.

## Decision

1. **Loose triage lists the open Initiatives.** The prompt of a loose Signal
   gains a Go-built section listing every open Initiative that has a Done when,
   each by ID, title and Done when. A bodyless Initiative is not listed: there
   is no finish line to recommend against. The list is not filtered by context:
   an Initiative carries none, and the loose Signal's own is undecided at
   launch. With nothing to list, the section is absent.
2. **Luffy offers adoption only on a plausible fit.** He raises it only when he
   judges the Signal belongs to a listed Initiative against its Done when,
   after reading that Initiative's Phases with `bd show`; otherwise he says
   nothing about the list. He adopts (`mugicrew initiative adopt`) only on the
   human's explicit yes for one Initiative, before any reconcile.
3. **REROUTE and INITIATIVE are settled first.** Adoption is offered only once
   neither is the outcome: a member has no REROUTE, and Initiatives never nest.
4. **The member section reaches the adopted Signal through a read-only verb.**
   `mugicrew triage member <signal>` prints exactly the section launch would
   have built for that Signal as a member (ADR 0255 §1, with its sibling,
   park, Ordered and release-or-move rules) and writes nothing. For a Signal
   with no open Initiative parent it exits non-zero with a one-line reason.
   Luffy runs it right after the adopt and follows its output, so placement
   and park (ADR 0255 §3) apply in the same session. A human who changes their
   mind takes the section's own release offer back to loose triage.

No Go change to drain, StateOf, reconcile, adopt or release.

## Considered Options

- **Restate the placement rules statically in the loose section.** Rejected:
  two copies of the rules drift, and the sibling list, Ordered line and
  release offer are built from the graph for one chosen Initiative.
- **`initiative adopt` prints the section.** Rejected: adopt is also the
  human's TUI verb and the cut session's; triage text does not belong in its
  output.
- **Every Initiative's Phases inline in the list.** Rejected: about 10k
  characters across today's seven and growing, when only the one candidate's
  Phases matter and the verb prints them after adoption.
- **A yes/no recommendation on the list in every loose triage.** Rejected:
  noise on most triages. The offshoot Adoption offer differs because lineage
  already points at one Initiative.
- **Cover the Require Initiatives section and the offshoot Adoption offer
  too.** Left out: both have the same gap (adopt, then ACCEPT, with no
  placement), but ADR 0221 (require-initiatives-gates-surgery-release-and-reconcile…)
  is unchanged here; pointing them at the verb is the follow-up Signal
  "Signals adopted through the Require Initiatives section or the offshoot
  Adoption offer get the member placement and park rules".
