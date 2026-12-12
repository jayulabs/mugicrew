# `mugicrew session launch` is one verb for launch, reattach and resume, and attaches unless told to detach

Status: Accepted
Date: 2026-11-29

Chart mc-gufqi.2 ("A CLI verb launches, reattaches to or resumes a bead's HITL
session on mugicrew's tmux server, with or without attaching, with a clean
environment for the crew session"). A driver session had to start a whole TUI to
launch one bead's session; a human at a shell had the same gap. The only CLI
launch was `mugicrew signal triage`, Signals only and without tmux.

## Decision

1. **Name and family.** `mugicrew session launch <bead> [--detach]
   [--allow-blocked] [--drop-orphan] [--takeover] [--json]`. `session` is a new verb family;
   `launch` is its only subcommand. Listing, dropping and finishing sessions,
   AFK run-now, and moving `mugicrew checkup` or `signal triage` onto the shared
   path are out of scope.
2. **One verb for launch, reattach and resume.** The caller need not know the
   session's state. Under the launch lock the shared gate chooses: an alive
   session is reattached, an exited one is resumed on the Agent Profile it
   recorded, otherwise a fresh session is launched with the TUI's gates, claim,
   Agent Profile, owner routing and worktree handling. This is the choice the
   TUI's enter makes (ADR 0165 (mugicrew-tui-v2-b-is-enters-background-twin…)).
3. **Attach by default, `--detach` to leave it.** As `mugicrew checkup` does (ADR
   0274 (mugicrew-a-checkup-launches-from…)), attaching is a client switch
   inside mugicrew's private server and a blocking attach outside it, after the
   lock is released (ADR 0440 (mugicrew-every-hitl-launch-holds-a-per-bead-
   launch-lock…) §2). `--detach` starts or resumes and returns, as the TUI's b
   does. Without `--detach` and with no terminal on stdin the verb refuses,
   naming `--detach`, and starts nothing: a session is never launched that the
   caller cannot attach to as asked.
4. **Idempotent, with one report.** Calling it twice with `--detach` exits 0
   both times; the second reports "already running". The report goes to stdout
   once the session is started, resumed or found alive, before the terminal is
   handed over: one line, or with `--json` an object of the bead id, what
   happened (launched, resumed, reattached or already running), the tmux
   session name and the socket path. A publish-only resume of a closed bound
   Errand starts no session: it reports "published" (with `--json`, only the
   bead id and that result, no session or socket), never attaches, and exits 0
   with or without `--detach`. Exit is 0 on success and 1 on every refusal
   or failure, the reason on stderr; there is no `--force`.
5. **Three flags, never one.** `--allow-blocked` is the yes of the TUI's
   blocked-or-paused confirm; `--drop-orphan` is the yes of "Drop orphaned
   worktree?" (ADR 0041 (mugicrew-gone-session…) §3) and goes through the shared
   drop under the lock. Only the flag that discards work can discard work, so
   `--takeover` is the yes of the TUI's "press enter again to take
   over" for another Device's idle claim (a third yes, so a third flag: the claim
   is theirs, not a gate on this bead). None implies another. A branch held by a live AFK effort or another
   session is never dropped. A flag whose case does not arise is ignored. Reattach
   and resume skip the blocked and paused gate.
6. **Refused from inside a crew session**, before the arguments are read, by the
   test `mugicrew rebase` uses. A driver session is no crew session and may call
   it.
7. **The shared launch package.** The verb and the TUI both call package
   `launch`; the y/n prompts stay in the TUI and the verb answers the same
   questions with flags. It words its own refusals, one line each, the gate's and the flag-driven
   ones ending "— not launched" and the rest (a takeover, a graph-sync or a lock
   failure) a plain reason, naming no TUI key.

## Considered options

- **Separate verbs for launch, attach and resume.** Rejected: the caller would
  have to read the session's state first and race the answer.
- **One flag for both confirms.** Rejected: a caller who only meant to start a
  blocked bead could discard an orphaned worktree's uncommitted work.
- **`--force`.** Rejected: ADR 0240 (mugicrew-a-claim-held-elsewhere…) keeps
  another actor's claim theirs.

## Consequences

- A driver session launches a bead with one call instead of scraping a TUI.
- The TUI and the verb cannot drift: the gate and the launch are one code path.
