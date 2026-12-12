<!-- hand-kept · summarises ADR 0035 (a fast-laned Spec takes the standard template), ADR 0088 (one Spec template), ADR 0113 (a Spec's Errands section), ADR 0499 (an Errand ordered after: build), ADR 0507 (an Errand ordered before: build) -->

# The Spec template

A Spec is a decision record naming WHAT to build and what's in and out. Its
body carries these seven sections, in exactly this order, so it slices into
Builds like any other Spec, then an optional Errands section last:

## Problem Statement

The problem being solved, from the perspective of whoever the Spec is for.

## Solution

The solution to that problem, at low resolution: what gets built, in and out.

## Functional Requirements

A LONG, exhaustive, numbered list of functional requirements in user-story form:

1. As an <actor>, I want <feature>, so that <benefit>

Actors are drawn from the *target Spec's own domain*: an actor may be an end
user, an external system, a developer consuming a library, a CLI caller, or a
crewmate. Cover every aspect of the feature; this section preserves the *why*
behind each unit a later slicing turns into a Build.

## Build-sliceable Implementation Decisions

The decisions that were settled, framed so they slice cleanly into independent
Builds. This can include:

- The modules built/modified and the interfaces of those modules
- Architectural decisions and technical clarifications
- Schema changes, API contracts, specific interactions

Do NOT include specific file paths: they go stale fast. Exception: where a
prototype produced a snippet that encodes a decision more precisely than prose
can (state machine, reducer, schema, type shape), inline it within the relevant
decision and note briefly that it came from a prototype. Trim to the
decision-rich parts, not a working demo: just the important bits.

## Testing Decisions

The testing decisions that were settled. Include:

- What makes a good test (test external behavior, not implementation details)
- Which modules will be tested
- Prior art for the tests (similar types of tests already in the codebase)

## Out of Scope

The things ruled beyond this Spec, each with the gist plus why it is out.

## Further Notes

Any further notes about the feature.

## Errands (optional)

Omit it when the Spec needs no step in the external world (anything outside the
bead graph and the code). Otherwise list each Errand the slicing files beside the
Builds:

### <Errand title>

after: land

<its ## Steps body, in crew doc errand-body.md's format>

Each entry carries one or more ordering lines: `after: land` (the Errand waits
for this Spec's Checkpoint to land), `before: land` (the land waits for the
Errand), `after: <Errand title>` (another Errand in this section) or
`after: build <work>` (the Errand needs the work of one of this Spec's
Build-sliceable Implementation Decisions, named by heading or clear gist; it may
repeat, and slicing makes each Build delivering that work block the Errand) or
`before: build <work>` (the named work needs the Errand's step: slicing lays each
Build delivering it blocked by the Errand; it may repeat, and implies `before: land`,
so the Errand also holds the land). Slicing fails loudly on a `before: build` line that
resolves to no Build, and on a cycle: the Errand (or an Errand it follows) is
`after: land`, or waits for `after: build X` while gating a Build that is, or comes
before, a Build of X. The
ordering lines become blocks edges; the Errand's own body never carries them.

An entry may also carry `on: checkpoint`, beside any mix of ordering lines or none: it
binds the Errand to the Checkpoint this Spec is sliced into, so its guide runs in a
tree of that Checkpoint's branch. It takes no id (it always means this Spec's own
Checkpoint) and is no edge; slicing turns it into a `checkpoint:<id>` label, and the
Errand's own body never carries it.

An entry may instead adopt an existing open Errand by id, so a corrected Spec holds
an Errand rather than filing a duplicate:

### <Errand title>

errand: <id>
before: land

An adopted entry has an `errand: <id>` line, its ordering lines (`after: build <work>` and `before: build <work>` included; the latter implies `before: land`), an optional `on: checkpoint` and no Steps body.
Slicing files nothing for it and only adds its missing ordering edges; the Errand
keeps its own body and origin.
