# ADR 0475: mugicrew an Approval's mode is decided by ordered rules with auto-approve as the fallthrough

Status: Accepted
Date: 2026-12-09

Amends: ADR 0346 (mugicrew-an-approval-is-afk-while-workspace-auto-approve-is-on) §3
(the live mode is derived from the failed marker, the Approval rules, then the bool,
resolved per stamp into an ID-keyed snapshot), and ADR 0353
(mugicrew-auto-approve-is-a-layered-setting-with-a-machine-local-override) §1 (the bool
becomes the fallthrough of a first-match rule list; local rules first; unusable rules →
all HITL, not fall-through).
Builds on: ADR 0341 (mugicrew-a-failing-afk-approval-falls-back…) without changing it:
the `auto-approve:failed` marker still forces HITL before any rule. ADR 0382
(mugicrew-under-gitlab-the-un-draft…) keeps the gitlab dispatch override.

Spec: Approval mode decided by ordered predicate rules over its container and changed
paths. Sources: the Chart's Survey (rule language), the research doc
`apps/mugicrew/docs/research/approval-live-mode-changed-paths-and-container-facts.md`
(snapshot and cache), and the grilling on the wording of a rule-decided mode.

## Context

One Workspace-wide bool trusts the crew with every change or none. A maintainer wants,
say, every Approval touching `**/*.rs` kept HITL while the rest auto-approve.

## Decision

1. **The rule language.** `[[approvals.rule]]` entries in either config layer (the
   machine-local `<git-common-dir>/mugicrew/config.toml` and the checked-in
   `.mugicrew/config.toml`). Each carries `mode = "hitl" | "afk"` and at least one of
   `context`, `priority` (P0–P4), `container` (`chart` | `checkpoint`) and `paths`
   (doublestar globs against the files changed between merge-base(mainline, pin) and the
   pin, both sides of a rename counting). Fields AND; a list matches on any element. Any
   other key, a bad glob, a bad value or a rule with no match field is unusable.
2. **First match decides; the bool is the fallthrough.** Order: the `auto-approve:failed`
   marker (HITL), unusable rules (HITL), local rules in file order, shared rules in file
   order, then the layered `auto_approve` bool exactly as ADR 0353 reads it. This amends
   ADR 0353 §1. Unlike the bool's layers (ADR 0353 §2), an unusable rules layer does not
   fall through: it warns `config.unusable` and makes every Approval HITL, so a typo
   never approves anything. An unreadable path set, reached only when a `paths` field is
   evaluated, is HITL too; so is an Approval absent from the snapshot.
3. **The mode is still live and stamped nowhere on the bead.** This amends ADR 0346 §3:
   once per stamp, each process reads the rules and the bool once and resolves every open
   Approval into a Decision snapshot keyed by bead ID. Container facts (`context:` label,
   priority, kind) are read live through Parent from the caller's bead list. Changed paths
   come from an in-process cache keyed by (repo, pin), computed from local refs with no
   fetch, never expiring, errors not cached. ADR 0346 §4's accepted misreport window
   stands; Luffy re-resolves at run start and its History line records a flip.
4. **Under gitlab** the dispatch mode of an unmarked Approval stays AFK (ADR 0382); the
   Decision's mode chooses the Draft MR (hitl) or the ready MR Go closes (afk).
5. **The wording** is one function of the Decision shared by the TUI and Luffy: a rule's
   label is its whole match in the order paths · context · priority · container; rows
   qualify the mode `HITL · rule 2 local (**/*.rs)`, numbered within its layer with the
   layer named; the drawer's `mode by` field gives the full reason; the AFK History line
   names the rule, or keeps ADR 0346's three lines verbatim on a fallthrough.

## Consequences

- A Workspace with no rules behaves exactly as before.
- Rules are edited in TOML; Settings lists them read-only, and only the bool keeps its
  staged edit.
- A new module dependency, `github.com/bmatcuk/doublestar/v4`, matches the globs.
- `registry.ModeOf` takes the bead ID.

## Considered Options

- **Stamp the mode, rule or path set on the bead:** rejected. It goes stale on a rule
  edit, contradicts ADR 0346 §4, is lost when the Packet rewrites the body, and is
  missing on reused or pre-existing Approvals.
- **Inline git in `ModeOf`:** rejected. The registry is read on hot paths and imports
  neither config nor git; a git call per read would pay for every refresh and tick.
- **A rule-less second bool, or free-form label matching:** rejected. Four fields are
  the language, and the bool is the only catch-all.
