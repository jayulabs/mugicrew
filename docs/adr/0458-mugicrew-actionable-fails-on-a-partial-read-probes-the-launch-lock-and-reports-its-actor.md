# mugicrew actionable fails on a partial read, probes the launch lock and reports its actor

Status: Accepted
Date: 2026-11-29

Chart mc-gufqi.9 ("A CLI verb prints the beads waiting on the human that the
Ideate, Defog and Execute tabs show"), grilling bead mc-gufqi.9.4. The Chart
settled that `mugicrew actionable` reaches its rows through the tabs' own band
functions. The research `docs/research/actionable-bands-seam-for-the-cli-verb.md`
(§3.4, §5, §6.1) found three cases where a fresh CLI process, calling those
functions, prints a row its consumer would act on wrongly. A TUI's wrong hint
is redrawn at the next refresh; the verb's consumer (the mugicrew-driver
skill's Survey step) acts on one read. So the verb is stricter than a TUI in
the three places below.

## Decision

1. **A launch in flight prints no row.** Package `session` gains a
   non-blocking probe of the per-bead launch lock (ADR 0440
   (mugicrew-every-hitl-launch…)): it opens the lock file without creating it
   and tries the flock once; a missing file is "not held". The verb probes only
   the beads that are `in_progress`, HITL and without a session, and puts the
   held ones in the snapshot's existing `launching` field. Every band site then
   reads the bead as the launching TUI does: it is in no Actionable band, so
   the verb prints no row for it. No band rule is added.
2. **The verb's Checkpoint lands after the launch lock does.** It is ordered
   after the Checkpoint "mugicrew session launch starts, reattaches to or
   resumes a bead's HITL session through a launch path shared with the TUI,
   under a per-bead launch lock and with the launcher's CLAUDE* variables
   scrubbed" (mc-gufqi.8) has landed; until then no launcher takes the lock.
3. **The tmux read is part of the read.** When `session.Sessions` returns an
   error the verb prints no rows, writes the error to stderr and exits
   non-zero. tmux absent, or its server not running, is a successful read of an
   empty table: exit 0, and the rows print as the bands give them, `session
   gone` included, because those sessions really are gone.
4. **The verb reports the bd actor it read.** `--json` carries a top-level
   `actor` field beside the four arrays, and the text output one header line.
   The actor is read on every run, not only when a bead reaches the gone test.
   A degraded actor read fails the verb as any failed read does.

## Considered options

- **Print what a second TUI shows, and document it** (for §1). Rejected: a
  `session gone` row tells the consumer to recover a bead that is being
  launched. ADR 0440 (mugicrew-every-hitl-launch…) §7 accepts the lag for a
  TUI's hints because they are advisory and refresh.
- **A `launching` band in the verb's output** (for §1). Rejected: it widens the
  band set the Chart settled (waiting, dead, ready, paused) with a band no tab
  has.
- **Print rows over an empty session table after a failed tmux read, as the
  TUI draws them** (for §3). Rejected: every claimed strandable HITL bead would
  read `session gone`. The TUI must draw something; the verb need not.
- **Say nothing about the actor** (for §4). Rejected: a caller with another
  `BEADS_ACTOR` reads every bead the human's launches claimed as claimed
  elsewhere, so a gone session reads `ready`, `blocked` or `paused`, and
  nothing in the output says why.
- **Mark each row claimed by another actor** (for §4). Rejected: it is a
  derivation outside the band functions, which the Chart ruled out.

## Consequences

- The probe takes the flock for an instant, so a real launcher polling the
  same bead can sleep one more 50 ms poll. It cannot fail a launch.
- The verb costs one more `bd` call than the research's minimal set on every
  run (the actor read, about 94 ms on this Workspace).
- A second TUI still shows `session gone` for a bead another launcher is
  launching; this decision changes nothing in the TUI.
