# ADR 0436: A split number's tokens resolve per file by slug, and a bare token follows the references above it

Status: Accepted
Date: 2026-11-25

Amends: ADR 0397 (mugicrew-a-renumber-only-head-is-the-approved…) points 1, 3
and 5.

Chart "The renumber-only check carries a lap that moves one of two files a
branch added under one number". ADR 0397's check maps each old number to one
new number, so a lap that moves one of two files a branch added under one
number, as ADR 0424 (mugicrew-the-clash-guard-also-flags-two-files…) §2 asks,
was rejected at point sweep: the file that keeps the number reads as a missed
sweep. The incident was the Chart "jinbe reaches bd only through bd.Core, its
tests seeding a bdtest graph", whose approved pin `e5c94129` became head
`cb89994a` (0428 → 0430 for one of two ADRs added as 0428) and went through a
second Approval.

This ADR fixes the rule for such a number. It was measured by a throwaway
verifier (side ref `refs/mugicrew/prototypes/mc-8e4hr`, a patched
`VerifyRenumber` run under six candidate rules) over the incident lap, 16 wrong
or ambiguous sweeps of it, ADR 0397's own laps and negatives, a synthetic
three-file split, and a survey of mainline's own writing.

## Decision

A **split number** is an old number that at least one paired file leaves (a
**mover**) and at least one paired file keeps (the **keeper**). Every other
number keeps ADR 0397's rule unchanged.

1. **Pairing (amends point 1).** A number with a keeper may have several movers,
   each to its own new number. A number every file leaves, to different numbers,
   stays a pair reject.
2. **Each token resolves to one file (amends points 3 and 5).** Each token of a
   split number on a line the approved squash added resolves to one of the
   files under that number. A token resolved to a mover must arrive as that
   mover's new number; a token resolved to the keeper must arrive unchanged.
3. **A slug decides.** A token followed by a slug, as `NNNN (slug…)` or the path
   form `NNNN-slug`, resolves to the one file whose name stem the slug
   prefixes. The parenthesis may open the next line when the number ends its
   own. A slug that prefixes several of the files, or none, resolves to no file.
4. **A bare token follows the references above it.** A token with no slug
   resolves only when every slug-qualified reference to that number above it in
   the same file, in the approved text, names one file; it resolves to that
   file. With no such reference above it, or with two files named above it, it
   resolves to no file.
5. **The title line is the one exception.** A bare token on the first line of a
   mover or the keeper means that file. Below the title, a bare token in a mover
   or the keeper follows point 4 like any other file's.
6. **A token that resolves to no file is a reject at a new point, `split`,**
   whether the new head swept it or not. A resolved token keeps ADR 0397's
   points: `sweep` when a mover's token is left at the old number, `compare`
   when a line is not its per-file substitution.

Measured outcome, 44 laps. Accepted: the incident lap; the same lap with the
keeper's slug wrapped onto the next line; the same lap with a path-form mover
reference; the three-file split; ADR 0397's three laps. Rejected: every wrong
sweep, namely

- a slug-qualified mover reference left, and a slug-qualified keeper reference
  swept;
- the keeper's title swept, and the mover's title left;
- the bare mover reference left;
- a bare token in a third file with nothing above it, swept or left;
- a bare token below references to both files, swept or left;
- a slug cut so short it prefixes both files, swept or left;
- a wrapped keeper reference swept, and a path-form mover reference left;
- a reference swept to another mover's number;
- every negative ADR 0397 lists.

The existing `renumber_test.go` cases pass unchanged.

## Considered Options

The survey took the 88 landed commits that added two or more ADRs to one
directory, read each as if it had been handed one number for all of them, and
compared the rule's reading of every token with the file its real number named.
A misread is a place where the rule would reject the right sweep and carry the
wrong one.

- **Slug on the same line only.** Rejected: 54 of the survey's 377
  slug-qualified references open the slug on the next line. Read as bare, a
  wrapped keeper reference swept to the mover's number was accepted.
- **A bare token takes the nearest slug-qualified reference above it; a bare
  token in a mover or the keeper is that file** (the reading settled at
  charting). Rejected: it misread 47 of 232 tokens in commits from ADR 0300 on,
  and 16 of those 25 commits would carry a wrong sweep. Most misreads are a bare
  token inside one file that means its sibling.
- **Point 4, with a bare token anywhere in a mover or the keeper meaning that
  file unless a sibling is cited above.** Rejected: no misread from ADR 0300 on,
  but 589 before it, where ADRs cite each other without slugs.
- **No reading of bare tokens outside a title line.** Rejected: no misread
  anywhere, but the incident lap is not carried (its bare reference at ADR 0429
  line 29), so the rule would not do what the Chart is for.
- **Skip the keeper's lines and require every other token substituted** (the
  Signal's other mechanism). Rejected at charting: it reads every bare reference
  as the mover's.

## Consequences

- The rule as decided misread 2 of about 2,200 surveyed tokens, both in one
  bulk commit before ADR 0300 and none after: a file cites one sibling with its
  slug and then mentions another bare for the first time. A lap written that
  way, swept to match the misreading, would carry. The one accept among the
  ambiguous laps is the same shape: inside the mover, a slug-qualified
  reference to the keeper and then a bare token, left unswept. The slug
  convention for ADR citations is what keeps this rare.
- These cost one Review and carry nothing wrong: a mover or keeper whose body
  names itself with a bare token below the title; a slug written without its
  context prefix (it prefixes no file name); a bare token below references to
  both files.
- The check does not look at which file moved. ADR 0424
  (mugicrew-the-clash-guard-also-flags-two-files…) §2 decides that, and either
  file moving is still a pure renumber.
