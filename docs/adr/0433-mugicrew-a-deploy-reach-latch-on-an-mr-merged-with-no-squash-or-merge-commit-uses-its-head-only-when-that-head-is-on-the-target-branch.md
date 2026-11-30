# ADR 0433: A deploy-reach Latch on an MR merged with no squash or merge commit uses its head only when that head is on the target branch

Status: Accepted
Date: 2026-11-25

Extends: ADR 0389 (mugicrew-a-latch-whose-mr-is-closed-or-missing…) §1, which
lists what pauses a Latch unmet.

Chart mc-plef8 (Latch watch model), settled by its grilling mc-plef8.4. The
Survey fixed an MR's landed commit as its squash commit, else its merge commit.
The research in
docs/research/gitlab-environment-deploy-reach-of-an-mr-landed-commit.md §3
found a third case: an MR fast-forward merged without squash has
`squash_commit_sha` and `merge_commit_sha` both null. REST then offers only the
MR's `sha` (its source head). That is the landed commit after a plain
fast-forward, but not after GitLab's automatic rebase, whose rebased tip no API
exposes. mugicrew's own landings always squash, so only a Latch on an outside
MR meets this.

## Decision

1. **Verified fallback.** When a merged MR has neither SHA, the landed commit
   is the MR's `sha`, but only if
   `repository/merge_base(sha, <MR target_branch>).id == sha`, that is, only if
   the head is on the target branch. The check then tests deploy containment
   with `sha` as it would with a squash or merge commit.
2. **Not on the target branch pauses unmet.** When that read succeeds and
   returns another commit, the landed commit cannot be named. Brook pauses the
   Latch `paused:unmet` at once, with no 3-count, as ADR 0389 §1 does for a
   closed or missing MR. This is the third unmet case for an MR Latch. The
   note reads: `mr <path>!<iid> was fast-forward merged without a squash or
   merge commit, and its head <short sha> is not on <target branch>: mugicrew
   can't tell which commit it landed; withdraw this Latch`.
3. **Filing refuses the same case.** `mugicrew latch mr <ref> --until
   deployed:<env>` on an already-merged MR of this kind runs the same
   verification. Verified, it carries on as for any merged MR, including
   `already in <env>; no latch filed`. Not verified, it exits non-zero with the
   sentence of §2 (without the withdraw clause) and files no Latch.
4. **Verified on every check.** Brook records nothing: for such an MR each
   check reads `merge_base(sha, target_branch)` first, then containment. A
   target branch later rewritten so the head leaves it pauses a waiting Latch
   unmet.
5. **A failed verification read is a read error.** `merge_base`'s 400 (a
   deleted target branch, an unknown SHA) and 404 on this read count toward
   the failing pause, as they do on the containment read; at filing they are a
   plain error and no Latch is filed.

## Considered Options

- Refusing every deploy-reach Latch on a both-null MR: shuts out every
  fast-forward-without-squash project, though `sha` is exact for a plain
  fast-forward.
- Falling back to `sha` unverified: after an automatic rebase the old head
  most likely still exists in the repository (inferred from how GitLab keeps MR
  head commits, not observed), so `merge_base` would answer 200 with another
  id and the Latch would wait forever with no error and no pause.
- Finding the rebased tip another way (for example
  `repository/commits/:sha/merge_requests` on the target branch): a research
  bead to rescue only the auto-rebase-without-squash corner on outside MRs.
- The failing pause for the unnameable case: three wasted intervals under a
  cause that reads as flaky, for an answer no re-read changes.
- Verifying once and recording it: Brook never rewrites a Latch body (ADR 0432
  (mugicrew-a-latchs-watches-line…) §4), so it would need new state on the
  bead to save one cheap read on a rare MR shape.
- An unmet pause when the target branch itself cannot be read: a second
  carve-out from "any other read error counts toward the failing pause".

## Consequences

The MR read must decode `target_branch`, which `forge.MR` does not read today.
A both-null MR costs one more `merge_base` per check than other MRs. The
glossary's Latch entry (its unmet list) is left to the Build.
