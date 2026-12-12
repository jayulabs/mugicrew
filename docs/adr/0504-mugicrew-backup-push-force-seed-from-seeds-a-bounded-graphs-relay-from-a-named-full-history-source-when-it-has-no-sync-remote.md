# ADR 0504: `backup push --force --seed-from <url>` seeds a bounded graph's relay from a named full-history source when the graph has no sync remote

Status: Accepted
Date: 2026-12-11
Amends ADR 0503 (backup-push-force-seeds-a-destination-whose-main-is-only…) §3, and resolves its Considered Option "A `--seed-from <url>` option".

Chart "backup push --force seeds a bounded graph's fresh backup destination from a
named full-history source when the graph has no sync remote". Decided with the
human in its Survey. Rests on
docs/research/backup-relay-seeded-from-a-whole-clone-of-the-sync-database.md and
docs/research/backup-relay-seed-from-a-destination-holding-only-dolts-empty-starting-commit.md
(§6, case D: a `file://` full-history remote works as the relay's source too).

## Context

ADR 0503 §3 seeds a bounded Device's backup relay from a whole clone of the sync
database. With no sync remote it refuses, and the human must make a fresh
destination's first push before the graph's first Bounding. Once the graph is
bounded, that refusal has no way out. The case is real: ADR 0496 §4 moves a
diverged backup to a fresh destination and keeps the old database as evidence.
That old database holds the full history the relay needs.

## Decision

1. **`--seed-from <url>` names the relay's seed source.** It accepts any URL
   `dolt clone` accepts: remotesapi http(s) or `file://`. The relay is seeded
   from a whole clone of it, the same way ADR 0503 §3 seeds from the sync
   database, and only the first server push to the relay in that run is forced.
2. **The source is cloned as the backup.env user.** No new credential is added.
   A `file://` source ignores the credential. A source that needs other
   credentials is first cloned by hand to a `file://` copy.
3. **Two guards run on the scratch clone, before it is adopted and before any
   push.** The clone must be whole (not shallow), and its `main` history must
   contain the live store's boundary commit (the oldest commit `main` holds on
   the live server). Each refusal is one sentence naming the redacted source and
   what is missing. Without these guards, Dolt would still fail the relay push
   ("shallow repository missing chunks") before the destination push. The guards
   only make the refusal clear. Like ADR 0503 §2, they protect against our own
   mistakes, not against tampering.
4. **`--seed-from` applies only to a bounded graph with no sync remote.** When
   the graph has a sync remote, `--seed-from` is refused, because `--force`
   seeds from the sync database. One source per case.
5. **`--seed-from` is refused whenever it would not be used.** Without `--force`
   it is a usage error, raised before anything runs. With `--force`, it is
   refused before any push when no seed is needed: the relay already holds
   chunks, the live store is whole, or the destination already holds data. A
   human who named a source expected it to be used.
6. **The no-sync-remote refusal names the way out.** `NoSyncRemoteSentence`
   tells the human to run `mugicrew backup push --force --seed-from <url>`,
   naming a full-history copy of the graph such as the backup database it moved
   from, and keeps its pointer to install.md "First push". That section gains a
   short `--seed-from` paragraph.
7. **ADR 0503 §4's disk exception covers this seed unchanged.** The relay
   stays whole until the next idle Bounding re-cuts it.
8. **The one printed line (ADR 0503 §6) also names the redacted seed source.**
   No event field is added.
9. **The loop never passes `--seed-from`.** ADR 0503 §5 stands.

## Considered Options

- **A separate credential for the source** (a `seed.env` file or an env var).
  Rejected: the expected source sits on the destination's Dolt server, and a
  hand-made `file://` copy covers any other source.
- **No relatedness guard, relying on Dolt's push error.** Rejected: that error
  is cryptic. A local check costs nothing.
- **Letting `--seed-from` win over the sync database.** Rejected for now as a
  wider scope. It could come as its own Signal if it is ever wanted.
- **Ignoring an unused `--seed-from`, or printing a note and carrying on.**
  Rejected: either one hides the human's wrong picture of the run.

## Consequences

- ADR 0503 keeps its text as history, with an Amended-by line for §3.
