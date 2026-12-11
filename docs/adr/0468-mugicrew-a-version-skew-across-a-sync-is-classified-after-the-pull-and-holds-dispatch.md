# ADR 0468: A version skew across a sync is classified after the pull, and holds dispatch

Status: Accepted
Date: 2026-12-04

Chart mc-wuaek.2 (a Bead Graph cloned and synced between Devices through a
named Dolt remote). Decided with the human in the grilling session
mc-wuaek.2.12, from the findings in
`docs/research/bd-and-mugicrew-version-skew-across-a-sync-pull.md`. Amends
ADR 0446 (mugicrew-a-sync-hold-stops-dispatch-only…) §1, §6 and §8, and
ADR 0437 (mugicrew-a-second-device-clones-the-sync-database…) step 5.

## Context

The research found that no skew case damages the graph. bd already halts clean
when its binary and the graph's schema differ: an older bd refuses every command
once the pull has brought a newer schema, and a newer bd refuses every write on
a remote-backed graph and never migrates unasked. Two Devices that ran the same
migrations merge clean, and a schema fork rolls back clean. Under ADR 0446,
though, three outcomes read wrong:

- A bd refusal after the pull fails `bd recompute-blocked`, so it is class
  `repair`. The bar says only "sync repair failed", and the loop keeps
  dispatching into a bd that refuses every write.
- A schema fork (a `schema_migrations` row both sides wrote with different
  hashes, or a `dolt_schema_conflicts` row) is class `conflict`, but the sync
  hold lists no bead and `--ours`/`--theirs` has nothing to pick.
- A merge error such as a new non-nullable column with no default is class
  `transient`. It retries on every tick and never clears.

mugicrew keeps no version in the graph, and bd 1.3.0 does not print its latest
embedded migration.

## Decision

1. **No version check before the pull.** `mugicrew sync` pulls as ADR 0445
   decided and classifies what comes back. It recognises bd's two refusals by
   their text (`schema version mismatch…` and `refusing to auto-apply … to a
   remote-backed database`) and the schema-fork results of the merge.
2. **A new `sync.failed` class, `skew`.** It applies when either bd refusal
   follows the pull. It holds dispatch, withholds the push and retries on every
   sync. The sync hold of ADR 0446 §1 is now the latest `sync.failed` having
   class `conflict` or `skew`. A skew hold lifts on the next sync that comes
   back without a skew refusal. The why names the side and the fix:
   `sync held: bd <older|newer> than the graph's schema (v<a> vs v<b>) · <fix>`,
   the fix being "upgrade bd", or "migrate on one Device (install.md)".
3. **A schema fork is a conflict of a schema kind.** That covers a
   `schema_migrations` row conflict, a `dolt_schema_conflicts` row, and the
   schema merge errors (a non-nullable column with no default, or differing
   primary keys), which leave class `transient`. `mugicrew sync --conflicts`
   shows the table and both sides' definitions. `--ours`/`--theirs` refuses,
   because there is no whole bead row to pick. install.md gives the recovery:
   re-clone the Device whose schema is wrong by the procedure of ADR 0437, after
   recovering any of its unpushed beads by hand.
4. **One Device migrates, and install.md gives the order.** There is no verb.
   The Device that runs the loop upgrades bd, runs `bd migrate schema --force`,
   then `mugicrew sync`. Every other Device upgrades bd and runs
   `mugicrew sync`, never `--force`. A Device that is between steps sits in a
   skew hold, halted clean.
5. **Clone step 5 gains a precondition.** ADR 0437's step 5
   (`bd migrate schema`) works only when the joining Device's bd has the same
   latest migration as the cloned database. install.md states that before the
   step.
6. **mugicrew versions leave nothing in the graph.** Any future change to the
   format of a label or body line that mugicrew writes ships the refusal of
   ADR 0355 (mugicrew-task-beads-are-relabelled-errand-by-doctor-fix…): no
   version flag; the newer binary's loop refuses to start while an old-format
   bead remains, until `mugicrew doctor fix` rewrites it. ADR 0411's unattended
   npm upgrade is unchanged.
7. **Doctor.** The Sync row of ADR 0446 §8 words the `skew` class and the schema
   kind of conflict. On a graph with a sync remote, doctor also checks this
   Device's bd against the database's schema cursor before any sync runs. How
   it detects that, given bd prints no latest migration, is for the Spec.
8. **The same Dolt version on every Device.** install.md says so. Dolt refuses
   to read a root written at a higher feature version, so a Dolt skew halts
   clean; mugicrew builds nothing for it in this phase.

## Considered Options

- **A version check before the pull,** comparing the remote's
  `MAX(schema_migrations.version)` with this bd's latest migration and refusing
  to pull or push. Rejected: bd already refuses before any damage, bd prints no
  latest migration to compare against, and the check would block the very pull
  that clears a newer bd's refusal.
- **Document the upgrade order only.** Rejected: the three outcomes in Context
  would still be misread, and one of them retries forever.
- **Keep class `repair` for a bd refusal, with better wording.** Rejected:
  `repair` does not hold dispatch, and every write the loop dispatches would
  fail.
- **A `mugicrew sync --migrate` verb** that forces the migration and syncs.
  Rejected: an upgrade is rare and done by a human at the keyboard. A fork
  arises only when someone breaks the one-migrator rule.
- **A minimum mugicrew version recorded in the graph.** Rejected: a mugicrew
  upgrade never moves the bd schema, and the ADR 0355 precedent leaves both
  Devices halted clean or idle without one.

## Consequences

- Detection depends on bd's error text. A bd upgrade that rewords either
  refusal turns a skew into class `repair` until mugicrew matches the new text.
- A skew hold repeats a `skew` event every timer tick until the Device's bd and
  the graph agree.
- A Device that broke the one-migrator rule loses any beads it cannot push
  before it re-clones, unless the human copies them by hand.
- Whether a real later bd migration merges against the other Device's unpulled
  edits is untested: the research simulated skew on bd 1.3.0 only.
