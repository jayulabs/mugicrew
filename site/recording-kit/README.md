# Recording kit

Re-records the site's TUI demos (ADR 0365). Run by hand, in the devShell
(podman); never in CI, which needs no VHS, Chromium, ttyd or bd.

```bash
apps/mugicrew/site/recording-kit/record.sh
```

It builds `containers/fresh-install/fedora.Containerfile`, layers `Containerfile`
on it (tmux, dolt, bd, mugicrew from npm, claude, vhs, ttyd, ffmpeg with H.264,
Chromium), then runs `inside.sh` in the image: for each `tapes/*.tape` it seeds
a fresh fixture with `seed.sh` at `/tmp/demo` (with a Stats event log) and records it; a tape marked `# fixture: none` runs unseeded. MP4s and poster
JPGs land in `site/static/recordings/`; commit them.

`record.sh [tape…]` takes optional tape names: `record.sh hero-loop` records only
`tapes/hero-loop.tape` (its MP4 and poster) and leaves every other file in
`site/static/recordings/` untouched. With no arguments it records every tape. An unknown
name fails, naming the tape, before anything is built or recorded.

**The glyph guard.** Before the first tape of any recording run (whichever tapes are named),
`inside.sh` runs `glyph-guard.tape` through the real stack (VHS, ttyd/xterm.js, headless
Chromium, `settings.tape`'s font): it prints every glyph in `glyphs.txt` in a fixed grid, one
per cell, plus one reference cell for a codepoint no font provides (U+E000), and takes a
screenshot. `glyph-guard.mjs check` crops each cell and fails a glyph whose pixels are blank
or equal to the reference cell's (the `_` the stack draws when it cannot render a glyph), so
it tests real rendering, not fontconfig coverage. A failure exits non-zero before any tape
records and prints each failing glyph as `U+XXXX <char>` (e.g. `U+256D ╭`). The fix for a new
failing glyph is in the recording image (`Containerfile`: a font that draws it), not in the
tapes or the list (the image carries Noto Sans Symbols2, Noto Sans Math and Noto Color Emoji as fallbacks for what DejaVu Sans Mono lacks, such as U+27F3 and U+1F512). The snapshots and reference runs never go through VHS, so the guard does
not run there. The cell comparison is covered by `scripts/glyph-guard.test.mjs` (synthetic
images; no VHS or podman).

Tapes navigate by keys and position, never by bead id: ids are random on every
seed. Watch each new MP4 for host paths or real plan usage before committing.

The tape that stays is the landing page's: hero-loop alone. The Learn tutorial no longer has tapes (ADR 0490): its
sessions are stills cut from the reference run below.

## The to-do snapshots

The Learn tutorial's TUI snapshots (ADR 0489) are real renders of the real `mugicrew`
at 120×30, shot from a to-do Workspace seeded one stage at a time. No `claude` runs, so
a remake costs no plan usage.

```bash
apps/mugicrew/site/recording-kit/snapshots.sh
```

It is the one command that remakes every TUI snapshot, and it also re-cuts the session
stills (below). It builds the same image as `record.sh` and runs `inside.sh snapshots`,
which runs `todo-snap.mjs` and then `cut-stills.mjs`. To shoot from your own build instead, put its `mugicrew`, `bd`, `dolt`
and `tmux` on PATH and run `node todo-snap.mjs [--only <name>,…]`.

- **`todo-seed.sh <dir> <stage>`** is the to-do fixture beside `seed.sh`'s demo one.
  One `seed_<stage>` function per stage, each building on the one before: `empty` (the
  repo after `mugicrew init --prefix todo --mouse off`), `signal` (the to-do Signal under
  No Initiative), `charted` (triaged: the Chart and its Survey), `surveyed` (the three
  defog beads), `researching` (loop on, the Research live), `grilling-turn` (the Grilling's
  session waiting on you), `grilling-closed`, `approval` (the Chart's Approval) and
  `landed` (the Chart's land on `main`); then the Checkpoint's stages, one per rollup word: `spec-cut`, `in-build`, `review-due`, `in-review`, `fixing`, `round-2`, `awaiting-approval`, `approved`, `landing` and `cp-landed` (its land commit); then Going further: `due-dates`, `initiative`, `drained`, `jira-latch` (a `[jira]` site and the sync Signal behind its Latch) and `gitlab-mr` (`land_strategy = "gitlab"` and an open merge request). Live and `your turn` are faked with a process
  named `claude`, a held loop lock and a tmux session carrying `@waiting`; they are
  stopped after each shot. Ids are random, so stages are reached by keys, never by id.
- **`snapshots.json`** is the manifest. Each figure names its `stage`, the `keys` to press
  (a tmux key name, `type:<text>` to paste, `wait:<ms>`), or a shell `run` command, and its
  output `file`. A figure that is a step of a stepper adds `stepper`, `step`, `label` and
  `caption`: each step is a stage of its own. `measures` read a value off a screen
  (the Chart's counts line). Pages cite figures by manifest name: `<Fig name="…">` and
  `<StepperFig name="…" />`.
- **`glyphs.txt`** lists every non-ASCII glyph the mugicrew TUI draws, one per line as
  `U+XXXX <char>` (e.g. `U+256D ╭`). It is the list a glyph guard checks the recording stack
  renders, so a glyph missing from it goes unchecked. It is seeded from the non-ASCII
  characters in the TUI snapshots the manifest names (not the Claude Code session stills,
  whose glyphs are Claude Code's) plus the glyphs in the TUI source (`tui/`) no snapshot shows
  yet, such as the status marks. A site test (`scripts/glyphs.test.mjs`, part of `npm test`,
  no VHS or podman) fails naming each snapshot glyph missing from the list. To add one, append
  a `U+XXXX <char>` line (keep codepoint order) and re-run `npm run unit`. When you add a glyph
  to the TUI source, add it here too, even before a snapshot shows it.
- **`todo-snap.mjs`** seeds each stage afresh, drives the binary in tmux, writes
  `tmux capture-pane -e -p` to `static/snapshots/<file>` (host paths scrubbed), and records
  `mugicrew --version` (as `mugicrew`) and any seeded `measures` in `src/figures/figures.json`,
  which drives every snapshot's title bar. It never touches the reference run's keys
  (`sessionMugicrew`, `chartCountsSurveyed`, …). Commit the outputs.

A shot from a build with no release stamp reads `mugicrew dev`. Re-run `snapshots.sh`,
which installs the release from npm, before publishing.

## The reference run and the session stills

A Claude session in the tutorial (a Grilling, triage, an approval) is shown as text stills
cut from one real session, recorded once (ADR 0490). The stills are never re-recorded by a
normal run, so realism costs plan usage only when you re-record.

**Re-record trigger:** Claude Code's screen changed noticeably (a new welcome box, a new
input box or spacing). Otherwise leave the capture alone. The human runs it, as the Errand
"Record the tutorial's reference run in the recording kit".

```bash
apps/mugicrew/site/recording-kit/reference.sh
```

This spends plan usage. It runs `reference-run.mjs` in the fresh-install container with
your Claude Code sign-in mounted, and walks the tutorial with real agents from the empty
repo to the land. Each step comes from **`answers.json`**: keys for the TUI (pressed only once the TUI is on
screen, rows chosen by their bead), or, for a session, its opening `reply` and a round cap. One
responder (`responder.mjs`) answers every session: until the session's bead closes (or the session
is gone after auto-exit) it waits for the crewmate's turn to end and answers whatever is pending, a
question form with the recommended option on each tab then Submit, or a plain-text turn with the
`reply` first and "Take your recommended option for the rest." after, in any mix and order. Past the
cap it fails naming the session, its bead, the round count and the last screen. Every wait checks state (bead state through
`bd`, the TUI on screen, a running or finished turn), never a word that may appear anywhere.
It never scripts Claude's replies.

A failed run (a step throws) or an interrupted one (Ctrl+C, a stopped container: SIGINT or SIGTERM, which also kill both tmux servers and exit non-zero) leaves its scrubbed frames per session, `tui-last.ansi`, `waited-last.ansi` (the session it was waiting on, if any), `figures.partial.json` and `error.txt` in `failed-run/` beside `capture/`, replaced on each failure and never committed, and names that folder's host path in the error. It never touches `capture/` or the figures file.

- **Frames.** Every 0.2 s it runs `tmux capture-pane -e -p` on each of the Workspace's
  tmux sessions and keeps only the distinct frames, committed as numbered ANSI files in
  `capture/<session>/NNNN.ansi`.
- **Scrub.** Before a frame is written (`session.mjs`, `scrubFrame`) the plan name in the
  welcome header, host paths, any personal status line (the context gauge, the
  permission-mode line), Claude Code's "Tip:" lines and the TUI header's "↑ v<version> · "
  Release notice are replaced or removed (the image also sets `MUGICREW_RELEASE_NOTICE=off`,
  so a new capture never draws the notice; `check-learn` fails on either in `capture/` or `static/snapshots/`). Every other character is what Claude
  Code drew. The denylist scan (`npm test`) covers `capture/`, and a test asserts the
  committed frames hold no plan name or host path. Read the new frames anyway before you
  commit.
- **Figures.** The run records into `src/figures/figures.json` the mugicrew, Claude Code
  and Go versions, elapsed seconds per AFK stretch (`afkSeconds`), `planUsage` (read off
  Claude Code's `/usage`) and the Chart's counts line. Pages cite them by name; they never
  hard-code a measured number.
- **Also kept.** `capture/critique.txt` (section 7's Critique text) and
  `capture/todo-app.ansi` (the finished to-do app running).
- **Stills.** `stills.json` lists the stills: each names a session, a frame index and an
  output file. `cut-stills.mjs` writes them to `static/snapshots/` and runs on every
  `snapshots.sh`. A still must lie after the crewmate's long opening prompt has scrolled
  off the screen: it is never folded or edited, and `cut-stills.mjs` and a test refuse an
  earlier frame. After a re-record, read the frames and pick new indexes.

### The dry run

A paid run can only fail at run time, and each failure spent plan usage. So `reference.sh` runs a
dry run first, with no sign-in mounted and no plan usage, and stops before any signed-in session
if it fails:

```bash
apps/mugicrew/site/recording-kit/reference.sh --dry-run       # the dry run alone
apps/mugicrew/site/recording-kit/reference.sh                 # dry run, then the paid run
apps/mugicrew/site/recording-kit/reference.sh --skip-dry-run  # the paid run alone
```

It runs `reference-run.mjs --dry-run` in the same recorder image, against the same to-do
Workspace and the real `mugicrew`, `bd`, `dolt` and `tmux`, with **`stub-claude/claude`** first on
PATH. It draws
Claude Code 2.1.345's screens from the captured fixtures in `stub-claude/fixtures/` (the
folder-trust menu, a busy turn, an idle turn with dim ghost text), reads its bead and kind from
mugicrew's launch (`--name <bead>`), and makes the bd, mugicrew and git writes of a crewmate of that
kind once the kit has answered its questions (`stub-claude/behaviours.mjs`). Each stub crewmate asks
every round through a question form or in plain text, by a seeded coin, and may ask one more round
than its kind needs: the dry run prints `stub seed <n>`, and `--seed <n>` replays it. Triage files the Chart, a Survey
files its Grilling, Research and Prototype, a Build commits a trivial change. The stub Prototype also files a follow-up Grilling, as the real crew did in paid run 20, so the
dry run walks a stretch that answers one. Every stub crewmate prints the session-finished banner after its last answer, and the responder ends the step on it. A session ends as
mugicrew's auto-exit ends it, except that by seed the stub triage finishes without closing its bead and waits for the `/exit` (as paid run 23's did); so a `/exit` step's `when` names only the state that holds before the exit, and `then` the state the exit brings. Whether the to-do app is any good does not matter: every `when`,
`then` and `until` predicate and every `select:` and `expectLoop` in `answers.json` only has to
come true, in the order the tutorial walks.

A dry run writes to `recording-kit/dry-run/` (git-ignored) and never to `capture/` or
`src/figures/figures.json`; the directory is removed when the run passes and kept, with its
failed-run evidence under `dry-run/failed-run/` (not `capture/`), when it fails. A `node --test` case
(`scripts/stub-claude.test.mjs`) fails `npm test` when a step in `answers.json` has no stub
behaviour for its session kind, so add one to `behaviours.mjs` with each new step.

The committed `capture/grilling/` is the prototype's sample capture (Claude Code 2.1.341,
32 distinct frames) until the first reference run replaces it.
