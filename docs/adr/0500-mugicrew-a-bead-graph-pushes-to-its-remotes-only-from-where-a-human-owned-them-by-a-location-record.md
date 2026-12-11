# ADR 0500: A Bead Graph pushes to its backup and sync remotes only from where a human owned them, by a location record

Status: Accepted
Date: 2026-12-11
Cites: ADR 0367 (mugicrew-a-bead-graph-backs-up-off-machine…), ADR 0437 (mugicrew-a-second-device-clones-the-sync-database…), ADR 0455 (mugicrew-a-backup-push-reads-backup-env-itself…), ADR 0471 (mugicrew-a-sync-dials-its-remote-through-a-sync-relay…), ADR 0486 (mugicrew-a-claim-is-one-sync-cycle-won-by-its-push…), ADR 0492 (mugicrew-another-device-s-claim-on-a-bead-with-no-branch…), ADR 0496 (mugicrew-backup-push-force-only-seeds…). Supersedes none.

Checkpoint mc-69ygd, Spec mc-di986. A scratch copy of the graph once pushed to the live backup remote and diverged it, because a copy carries the remotes and credentials of the original.

## Decision

1. **The record's home and form.** A **location record**, `mugicrew-location.json`, lives in `<BEADS_DIR>/dolt/<dolt_database>/.dolt/`, beside `repo_state.json` where the remotes live, so any copy that can push holds the original's record and neither sanctioned clone path inherits it. It holds `path` (`filepath.Abs` plus `EvalSymlinks` of the database dir), `device` and `owned_at` (informational, never compared), and is written atomically (temp file, rename). Rejected: a `.beads/` file (misses a database dir moved alone, can be git-tracked), a `dolt_ignore`d table (lost on every re-cut, needs the server), a committed row (rides sync, so clones inherit it).
2. **The Device is in the record.** A real path is unique on one host only; the Device name from the Bead actor's `@<device>` (ADR 0376) closes the same-path copy on another machine. An actor with no `@<device>` cannot own and reads as foreign.
3. **No record means refused.** A missing, unreadable or corrupt record is Unowned and fails closed. The live graph, second Devices, restored graphs and earlier copies are refused until a human owns them once.
4. **A refusal is a skip, not a hold.** It is not a failure and not a Sync hold: the scratch loop keeps running locally, and a refused sync cycle writes neither `sync.done` nor `sync.failed`.
5. **Refereed verbs read a refusal as NoRemote.** Claim, release and handover map it to their NoRemote arm, so claims fall back to bd's local CAS, as on a graph with no sync remote. Mapping it to failed would stall dispatch.
6. **A refused sync cycle is refused whole, with no pull.** It takes no lock, reads no credentials and touches no relay.
7. **Bind mounts: own and run through one path.** One dir reached through two mount points has two real paths, so the graph is owned through one and refused through the other. Comparing device/inode was rejected: copies and the re-cut mint new inodes and inodes are reused.
8. **No silent own.** Only `mugicrew remotes own`, after a y/N, writes the record: not on first push, not by `doctor --fix`, not by Bounding. Bounding's live-store swap carries the record across (the database dir is replaced at the same path).
9. **sync.refused is recorded only for the triggers a person or the schedule runs.** The SyncCLI, SyncTimer and SyncLoopStart triggers record `sync.refused`; every other trigger (claim, release, handover, launch, publish, verb, loop-stop) is refused silently, so a busy scratch loop writes about one refusal per interval, not one per claim (`graphsync/sync.go` `refusalRecorded`).
10. **Bounding refuses on a refused backup push, before any re-cut.** A copy never re-cuts its stores on the strength of a backup it did not push (`history/bound.go`).
11. **Accepted gap: a shared Bead actor.** A same-machine copy that shares the Bead actor `user@device` has local claims that look like the live Device's own. They never leave the copy once its pushes are refused, so this is noted and not solved.

## Consequences

The record is checked by the owner module (`location`: `Check`, `Own`, `Carry`).

- The live graph and every second Device are refused until a human owns each clone once (the "Own the live Bead Graph's remotes on each Device" Errand).
- A refused graph reads as having no sync remote, so it loses its tab-bar sync mark. The signal is doctor's remotes owner row plus the `backup.refused` and `sync.refused` events.
- The guard covers mugicrew's own push paths only: a hand-run Dolt push goes around it.
