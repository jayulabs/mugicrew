# ADR 0426: A History land or revert row falls back from its live title to its commit subject, then its id

Status: Accepted
Date: 2026-11-03

Chart mc-appcd (History rows show a title for every land and revert in the
window, however long ago it closed). Settles grilling mc-appcd.3 (which title a
History land or revert row shows when its subject, live title and Jira suffix
disagree). Input: `docs/research/history-row-titles-from-land-and-revert-commit-subjects.md`.

History took a land or revert row's title from the snapshot only, so a bead
closed more than about a day ago showed its bare id. Every land `LandSubject`
writes carries the bead's title as it was at land time, so History now falls
back to the commit subject before it falls back to the id.

## Decision

1. **Title chain.** A land or revert row's title is the first of these that is
   non-empty: the bead's **live title** when the bead is in the snapshot, else the
   **subject-derived title**, else nothing (the row shows the bare id, as before).
   A row that shows a title today keeps it. The subject is used only once the bead
   has left the snapshot.
2. **Strip rule.** The subject-derived title is the subject with
   `^(feat|docs)(\([^)]*\))?: ` removed. On a revert row, `^revert: ` is removed
   first. The pattern is generic, not built from the declared context names, so a
   row landed under a context that was later renamed or removed still matches.
3. **No match, no title.** A subject the pattern doesn't match (legacy
   `land <kind>/<id>`, legacy `revert <sha>`, `anchor Spec: <id>`) gives no title.
   The row falls through to the bare id, and the raw subject is never shown as the
   title.
4. **Jira suffix kept.** A trailing ` (<KEY>)` that `LandSubject` appended stays
   in the subject-derived title. Stripping it would need `bd.JiraKeyOf` for each
   row, which means bd reads on every tick.

## Considered options

- **Subject first, then live title** (the research's chain). It was rejected:
  rows that are right today would change, and every row would depend on the
  subject, which a gitlab land does not guarantee. The cost of the chosen order
  is that a title edited after land changes on the row when the bead leaves the
  snapshot. No such edit has been seen (0 of 159 rows).
- **A History claim under ADR 0232 (tui-on-demand-closed-beads-stay-loaded…), or
  a slow-tier lookup by id** (the Chart's triage options a and b). Both were
  ruled out in the Chart's Survey in favour of the subject.
- **A strip built from the declared context names.** It was rejected for the
  reason in §2. If odd context names ever matter, validating names in the config
  is the fix.

## Amends

- **ADR 0233 (the-history-tab-lists-every-mainline-commit…) §2**: "a land whose
  bead is missing from the snapshot still shows the bare id" now reads "falls back
  to its subject-derived title (§1–§3 here), else the bare id". Revert rows follow
  the same chain.
- **ADR 0233 §3**: enter on a row whose bead is missing from the snapshot fetches
  the bead on demand (`fetchReveal`). Only a bead that bd cannot find answers
  `<id>: not in the graph`.
- Whether a gitlab land's subject is trusted is settled by the grilling "Whether
  History trusts a gitlab land's mainline subject as its title, and whether
  ValidateSettings must require %{title} first": it is untrusted, used only when it
  matches §2, so it narrows nothing, and `forge.ValidateSettings` is unchanged.
