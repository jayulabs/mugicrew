# ADR 0457: a mugicrew actionable --json row names its container, an Initiative row takes its state word from its band arm, and the Merge Requests status word reads the event log

Status: Accepted; §5 corrected for ADR 0456 (mugicrew-push-is-a-third-land-strategy…): push reads as local
Date: 2026-11-29

Chart mc-gufqi.9 (a CLI verb prints the beads waiting on the human that the
Ideate, Defog and Execute tabs show), settled by its Grilling mc-gufqi.9.3.
Input: `docs/research/actionable-bands-seam-for-the-cli-verb.md` §1.4, §7 and
Open questions 5 and 6. Settled earlier at charting and not changed here:
`--json` is one object with `ideate`, `defog`, `execute` and `merge_requests`
arrays, and each Actionable row has the bead id, title, kind, band, state word
and, when one exists, the session name.

## Decision

### 1. Every row carries one nullable `container`

`container` is `{id, title, kind}` or `null`. It is what the tab row sits
under, not the bead's bd parent as such:

| Row | `container` |
|---|---|
| Defog row | its Chart |
| Execute row | its Checkpoint |
| Ideate Signal row | its parent Initiative |
| Merge Requests row | the MR Watch's Chart or Checkpoint |

It is `null` for a row that is itself the container (an Initiative, a paused
Chart, a paused Checkpoint), a Defog row whose parent is not a Chart, an Errand
outside every listed Checkpoint, and a Signal with no Initiative.

An Execute row also carries `relation`: `member`, `gates`, `before land`,
`after land` or `stranded`; `null` when `container` is. No other array has it.

### 2. An Initiative row and the non-leaf paused rows get a state word

An Initiative row has the same fields as any row (`kind` is `initiative`). The
tabs give it no state word, so the verb maps the band arm that placed it:

| Band | State word |
|---|---|
| waiting | `your turn` or `needs approval`, from the cut session's wait |
| dead | `exited` or `session gone` |
| ready | `drained` |
| paused | `paused` |

`drained` is the one new state word; it is the glossary's Drained. An
Initiative row carries one extra boolean, `drained`, because a waiting or dead
cut session can sit on a drained or an undrained Initiative. The tab row's
`cut` and `dead` booleans are not printed: the session name being present says
the first and the band says the second.

Every paused-band row that is not a HITL leaf (an AFK child, a Chart, a
Checkpoint or its member) reads `paused`.

### 3. A Merge Requests row

| Field | Value |
|---|---|
| `id`, `title`, `kind` | the MR Watch bead |
| `mr` | the ref as the tab prints it (`!12`, or path-qualified for a nested repo) |
| `url` | the MR link when the Watch records one, else `null` |
| `container` | as §1 |
| `status` | the tab's status word, `null` when the tab prints none |
| `due`, `failing` | the close-out counts, only when `status` is `closing out` |

It has no `band` and no `state`: these rows are not Actionable. The array
holds Defog's rows, then Execute's, each in its tab's order; `container.kind`
(`chart` or `checkpoint`) tells them apart, since no MR is on both tabs. The
causes behind `stabilizing` are not printed.

### 4. `status` always equals the tab's word, so the verb reads the event log

One cause of `stabilizing`, an open Landing that is retrying, is known only
from the event log. Without it such an MR would read `all green` or `awaiting
merge`, the words that tell a driver the MR is the human's to merge. So under
the gitlab land strategy, and only when some listed MR's container has an open
unpaused Landing, the verb reads the event log filtered to those Landing ids.
A failed log read fails the verb. Under the local strategy the log is never
read.

### 5. `merge_requests` is always an array

Two top-level fields sit beside the four arrays: `land_strategy` (`local`,
`push`, `gitlab`, or `null` when unusable) and `land_error` (the error text
when unusable, else `null`). Under local or push `merge_requests` is `[]`,
because neither strategy opens a Merge Request. The event log is read only under
gitlab, and only for the open Landings of Merge Requests rows; never under local
or push. Under an unusable strategy `merge_requests` is `[]`, `land_error` is
set and the verb still exits 0, because the Actionable rows were read and the
tabs print them too. Text output follows the tabs: no Merge Requests section
under local or push, the section with the error line under an unusable
strategy.

Under push, a Landing whose push the remote refuses (ADR 0456 §3) shows as its
`Push refused: <remote>` Hold Errand, an Execute row related `before land` to
the held Checkpoint. A Landing whose remote gives no answer (ADR 0456 §2) does
not show in the verb: it waits on no human, and shows only as the rollup
qualifier `remote not answering` and as doctor's WARN.

## Considered options

- **Flat per-tab container fields (`chart`, `checkpoint`, `initiative`), or no
  container at all.** Rejected: one shape reads the same in all four arrays,
  and without it the consumer runs `bd show` per row.
- **Print `status` without the retrying cause, or print no status word.**
  Rejected: the first prints a word that differs from the tab's exactly when
  acting on it is wrong; the second sends the consumer back to a TUI.
- **`merge_requests: null` under local.** Rejected: the field's type would
  change with the strategy; `land_strategy` says why the array is empty.
