# How the speccing session learns a Chart Remnant's exit and reads a respin Chart's two Charts

Status: Research (input to the Spec of Chart "A Forge merge that strands in-flight Chart work files a Remnant that asks the human how to recover it", mc-74yw1)
Date: 2026-11-25
Bead: mc-74yw1.4

## Purpose

The Survey settled (Chart Notes, Survey Q5) that the speccing session is told the
Remnant's exit and stranded range and treats a dropped or offshoot file as absent,
and left the mechanism to research. This doc establishes what the speccing session
reads today, which closed defog beads hold a decision whose files sit only in the
stranded `Tip..head`, how a respin Chart's speccing reaches the landed Chart's
beads, and recommends one mechanism for telling the session.

Paths are relative to `apps/mugicrew/`. Line numbers are from the Chart branch at
`3d5afd12` (`git rev-parse --short HEAD`), which is also its merge-base with
`main`. Where `main` (`e6076851`) differs on a cited line, the section says so.

## 1. What the speccing session reads today

1. **When it runs.** `reconcileChart` runs the session only after the Chart's land
   is on mainline and its one Spec successor exists with the placeholder body
   (`nami/nami.go:727-753`). The prompt is `speccingPrompt(chart.ID)`, composed
   from the Chart id and three constants, with no other input
   (`nami/nami.go:426-428`, `nami/nami.go:743`).
2. **What the prompt names as input** (`nami/prompts/speccing.md`):
   - the Chart body's five sections (`:16-18`);
   - every closed `kind:grilling`, `kind:research` and `kind:prototype` child and
     the closed `kind:survey` child's notes, found with
     `bd dep list <chart> --direction=up --json` (`:20-33`);
   - the prototype side-ref `refs/mugicrew/prototypes/<chart id>` (`:40-43`);
   - the code, "so the plan is grounded" (`:45-46`).
3. **The dependents read is not typed.** `bd dep list <chart> --direction=up
   --json` returns every dependent with a `dependency_type` field. Pinned output
   for this Chart (id, `dependency_type`, status, kind label):

   ```
   mc-74yw1.1 parent-child closed ['kind:survey']
   mc-74yw1.2 parent-child in_progress ['kind:research']
   ...
   ```

   A Remnant is `related` to its landed container (`bd/remnant.go:32`), and
   `RemnantOf` finds it with the same upward read filtered to `related`
   (`bd/remnant.go:13-23`). So the command the prompt already gives would return
   a Chart's Remnant as a `related` dependent. The prompt tells the session to
   "skip every other child" (`speccing.md:30`), so today it would ignore it.
4. **The close-reason filter.** The prompt says: synthesize only from defog
   children closed with `answered:`, `Wrote docs/research/` or `prototyped:`; a
   child closed `obsolete:`, `superseded:` or `withdrawn` "is skipped: it settled
   no decision"; any other reason is legacy and read as before
   (`speccing.md:35-38`; the two lists are `completedDefogReasons` and
   `skippedDefogReasons`, `nami/nami.go:382-385`; ADR 0417
   (mugicrew-every-defog-close-names-its-outcome…) §7 and §8). The filter is
   prompt prose applied by the session. No Go code filters the beads.
   On `main`, `ResearchedReason` is `"Wrote "` with an `IsResearchedReason`
   check, so the first list reads differently there
   (`git diff HEAD main -- apps/mugicrew/bd/succession.go`).
5. **A carried bead's answer is already skipped.** A child whose integrate is
   refused because its container landed closes
   `obsolete: container landed; carried by <carrier>`
   (`bd.ContainerLandedReason`, `bd.CarriedByReason`, `bd/succession.go:188-192`;
   written by `carryToRemnant` and `carryStranded`, `session/stranded.go:92-103`,
   `:149`, and by `remnant.SweepUnstarted`, `remnant/remnant.go:384-404`). The
   reason starts with `obsolete:` (`bd.ObsoleteReason`, `bd/succession.go:95`),
   which is the first skipped prefix. ADR 0201
   (mugicrew-a-landed-container-s-child-closes-obsolete…) §4 chose that prefix
   on purpose so the child "reads as swept". So under the prompt's rule a carried
   defog bead is skipped with no change.
6. **Two things a carried bead leaves behind that the filter does not cover.**
   - A grilling or prototype records its answer in its notes and appends its
     Decisions-so-far line *before* it runs integrate (crew doc
     `crewdocs/defog-session.md:84-88`; close only after exit 0, `:94`). When
     integrate exits 3 the bead is carried, but the notes and the Chart's
     Decisions-so-far line are already written. The bead is skipped; the Chart
     body line is not, and the prompt reads the Chart body (`speccing.md:16-18`).
   - A research bead appends its Chart line after integrate
     (`nami/prompts/research.md:46-47`, then the `chart append` step), and its
     prompt stops it at any exit but 0, so a carried research bead leaves no
     Chart line.
7. **The session's tree holds the stranded files.** A `chart:defogged` Chart
   routes to `Placement: Detached, Branch: chart/<id>` (`route/route.go:85-87`),
   and `CutTree` cuts that tree with `git worktree add --detach <wt> chart/<id>`
   (`session/session.go:61-72`, `git/git.go:338-340`). That is the Chart branch's
   **head**, not the landed pin. The prompt describes it as "the tree the Chart's
   land left" (`speccing.md:53-54`). After a stale-pin land the head is past the
   landed `Tip:`, and the branch is kept: `deleteLanded` deletes it only when the
   head equals the landed `Tip:` (`dispatch/dispatch.go:392-409`). So today the
   speccing session explores a tree that contains every ADR, glossary edit and
   research doc in `Tip..head`.

## 2. Which closed defog beads hold a decision that sits only in `Tip..head`

1. **Two groups of beads, told apart by close reason.**
   - *Refused at integrate, or swept unstarted.* Closed
     `obsolete: container landed; carried by <remnant>` and listed on the Remnant
     as a `Child:` line, with a `Kept:` line when an effort branch exists
     (`remnant/remnant.go:93-99`, `:366-378`; `session/stranded.go:92-99`). Their
     commits are on `effort/<id>`, never on the Chart branch. Section 1.5: already
     skipped.
   - *Integrated after the approved pin.* The bead ran integrate with exit 0 and
     closed with a completed reason, but its squash landed on `chart/<id>` after
     the pin the Forge merged. Its close reason is indistinguishable from a bead
     whose squash is on mainline. **This is the group the session cannot tell
     today.**
2. **What of an integrated-after-pin bead is on the graph and what is in git.**
   Its notes, its close reason and its Chart Decisions-so-far line are bd state
   (`crewdocs/defog-session.md:84-87`; `bd.EditChartBody`, `bd/chart.go:20-39`),
   so they survive the land untouched. Its ADR, glossary edit or research doc is
   one squash commit on `chart/<id>` (`route/route.go:114-132`,
   `session/integrate.go:86`).
3. **git names the bead on every squash.** A squash integrate's commit is
   `commit-tree … -m <subject> -m <trailer>` (`git/git.go:2615-2617`). The subject
   is `<type>(<context>): <title> [<bead id>]` (`git.IntegrateSubject`,
   `git/git.go:679-696`) and the trailer is `<Kind>: <bead id>`
   (`git.TrailerFor`, `git/git.go:670-672`, called with the bead's own kind at
   `session/integrate.go:86`). Pinned example,
   `git log --format='%h %s | %(trailers:separator=%x2C )' main..chart/mc-plef8`:

   ```
   db7540c1 docs(mugicrew): How the GitLab API tells that an environment's latest successful deployment contains an MR's landed commit [mc-plef8.2] | Research: mc-plef8.2
   ```

   So `git log <Tip>..<head> --format='%(trailers)'` lists exactly the beads
   whose work is stranded, and `git diff --name-only <Tip> <head>` lists the
   files.
4. **Mainline does not carry these trailers.** A Chart lands as one commit with
   `Tip:`, `Chart:` and `Graph:` trailers. Pinned:
   `git log -1 --format='%h parents=%p' de2d04cc` prints
   `de2d04cc parents=99d3c1ff`, and its trailer block is
   `Tip: d987c7c1… / Chart: mc-tn7ks / Graph: …`. The per-bead trailers exist
   only on the Chart branch, so the comparison needs `chart/<id>` (or the two
   shas still in the object store).
5. **What the Remnant body carries today.** The header names the landed container
   and sha, then `Landed-tip: <Tip>` and `Stranded: <Tip>..<head>`
   (`bd.FormatRemnantHeader`, `bd/remnantbody.go:163-177`;
   `jinbe/remnant.go:106-122`). `Child:` and `Kept:` lines name only children
   that were open at the land (`remnant.StrandedChildren`,
   `remnant/remnant.go:78-86`). **No line names an integrated-after-pin bead or a
   stranded file.** The parser reads only its known prefixes and ignores any
   other line (`bd/remnantbody.go:50-88`), and the body is "pure text, with no
   git" (`bd/remnantbody.go:10-12`).
6. **The Remnant's close reason is the exit.** `dropped`
   (`remnant/remnant.go:242`), `offshoot: <signal id>` (`remnant/remnant.go:280`),
   `respun: <checkpoint id>` (`remnant/respin.go:222`).
7. **Whether git can still answer at speccing time depends on the exit.**
   - Drop deletes the landed container's branch and every `Kept:` branch
     (`remnant/remnant.go:225-238`). After it, `Tip..head` is reachable from no
     ref. ADR 0201 (mugicrew-a-landed-container-s-child-closes-obsolete…),
     Considered Options, records that such commits "survive only in the reflog
     and `git gc` can prune" them.
   - Offshoot keeps every ref (`remnant/remnant.go:245-249`).
   - When the branch was rewritten after the pin, the `Stranded:` line is the
     range-diff note and carries no `Tip..head` range
     (`jinbe/remnant.go:118-121`; `RemnantBody.StrandedRange` returns `""`,
     `bd/remnantbody.go:113-115`). `git log Tip..head` would then list every
     rebased commit, the same trap `FlagStalePin` documents
     (`nami/nami.go:1158-1160`).
8. **Drop also removes the ref the speccing tree is cut from.** Section 1.7: the
   tree is cut at `chart/<id>`. `CutTree` has no fallback for a missing branch
   (`session/session.go:61-72`; `newTree` returns the `worktree add` error,
   `git/git.go:453-472`). With Drop written for a Chart as it is for a Checkpoint,
   the landed Chart's next dispatch would fail before the session starts.
9. **The three ways the session could tell, against the facts above.**

   | Source | Has the exit | Has the range | Has the stranded beads | Has the stranded files | Holds after drop |
   |---|---|---|---|---|---|
   | Remnant close reason and body today | yes (2.6) | yes, unless rewritten (2.5, 2.7) | only carried ones (2.5) | no | yes (bd) |
   | git at speccing time | no | from the Remnant | yes, by trailer (2.3) | yes | no (2.7) |
   | A line on the Chart body | only if a new writer adds it | same | same | same | yes (bd) |

   `mugicrew chart append` refuses any section outside the five map fields
   (`bd/chart.go:21-23`), so a Chart line would need a new section or a key line
   and a new writer on the Chart body.

## 3. A respin Chart's speccing

1. **The edges exist in the Checkpoint respin and the Survey reuses them.** A
   respin is spawned `caused-by` its Remnant
   (`bd.SpawnSuccessorIfAbsent(remnant, …)`, `remnant/respin.go:55-58`,
   `:168-177`), and the Remnant is `related` to the landed container
   (`bd/remnant.go:32`). ADR 0407
   (mugicrew-a-respin-checkpoint-is-caused-by-its-remnant…) §1 forbids a direct
   edge from the respin to the landed container. Survey Q1 makes the respin Chart
   "a new Chart caused by the Remnant". `bd.SpecOf` already walks this pair for a
   Checkpoint: respin → `caused-by` Remnant → `related` landed container
   (`bd/succession.go:491-517`).
2. **The walk, as bd commands the session can run.** `bd dep list` takes
   `--direction` and `-t <type>` (`bd dep list --help`), and the prompt already
   uses both forms (`speccing.md:27`, `:56`):

   ```
   bd dep list <respin Chart> --direction=down -t caused-by --json   # its Remnant
   bd dep list <remnant> --direction=down -t related --json          # the landed Chart
   bd dep list <landed Chart> --direction=up --json                  # its children, the Survey included
   bd dep list <respin Chart> --direction=up --json                  # the respin Chart's own children
   ```

   The first form is the downward read `kindAlong(id, Down, "related"|"caused-by",
   kind)` uses (`bd/pivot.go:208-215`, `bd/succession.go:472-474`).
3. **Go helpers that hard-code Checkpoint.** `bd.RemnantLanded` returns only a
   `KindCheckpoint` target (`bd/remnant.go:104-106`), `remnant.Real.HasRespin`
   asks for a `KindCheckpoint` successor (`remnant/remnant.go:62-65`), and `take`
   reports "related to no Checkpoint" (`remnant/remnant.go:131-137`). A Go-side
   walk for a Chart needs each to accept a Chart.
4. **The landed Chart's Survey must be read.** Survey Q7: a respin Chart has no
   Survey. The prompt reads "its closed Survey" as a decision source
   (`speccing.md:20-25`), and on a respin Chart there is none, so the landed
   Chart's Survey is reachable only through the walk in 3.2.
5. **The landed Chart's beads fall into the same groups as section 2.1, with the
   opposite reading for one of them.**
   - Completed and on mainline (squash at or before `Tip`): a decision.
   - Completed and integrated after the pin: under respin its files come back
     through the replay seed (`Replayed: <Tip>..<old head>`, ADR 0407 §4), so it
     is a decision again once the seed is on the respin Chart's branch.
   - Carried (`obsolete: container landed; carried by <remnant>`): skipped by the
     existing filter. Survey Q6 re-files it; the new bead decides.
6. **A re-filed bead and the bead it supersedes.** In the Checkpoint respin the
   new member is created, then `Supersede(old, new)` records the edge
   (`remnant/respin.go:254-271`; `bd supersede <old> --with=<new>`,
   `bd/core.go:317-320`). `SupersededBy(old)` reads it downward from the old bead
   (`bd/remnant.go:137-145`), so from the new bead it is
   `bd dep list <new> --direction=up -t supersedes`. The old bead keeps its close
   reason: `Supersede` on a closed bead adds the edge and leaves it closed
   (`bd/pivot.go:228-250`). So the old bead stays skipped by its `obsolete:`
   prefix, and the new bead is read when it closes with a completed reason. No
   new rule is needed for the pair.
7. **The re-file does not copy notes.** `memberFor` creates the new member from
   the old one's `Title` and `Description` only (`remnant/respin.go:295-299`). A
   finished grilling or prototype refused at integrate has its answer in the old
   bead's notes (1.6). If the Chart re-file copies the same two fields, a re-filed
   bead that adopts its kept branch and closes without a new session has empty
   notes, and the answer sits on a bead the filter skips.
8. **The prototype side-ref is keyed on the landed Chart's id.** A prototype's
   ref is `refs/mugicrew/prototypes/<parent Chart id>` (`route/route.go:176`),
   and the prompt reads `refs/mugicrew/prototypes/<the Chart being specced>`
   (`speccing.md:40-43`). A prototype closed under the landed Chart keeps its
   artifact under the landed id. Drop deletes only the container branch and
   `Kept:` branches (`remnant/remnant.go:225`), so that ref is not touched by an
   exit.
9. **The landed Chart is never specced under respin.** Survey Q2 and Q9: it
   closes `respun: <respin Chart id>` unspecced. So only the respin Chart's
   prompt needs the two-Chart reading; the landed Chart's prompt needs the exit
   only for drop and offshoot.

## 4. Recommendation: Go writes the stranded beads and files on the Remnant at the exit, and renders them into the speccing prompt

One mechanism, in two halves that share one source:

1. **At the exit, Go records what is absent on the Remnant.** Before drop deletes
   any ref, and at offshoot, Go reads `Tip..head` once and appends to the Remnant
   body one line per stranded squash (bead id, kind and title, from the
   `<Kind>: <id>` trailer, 2.3) and one line per stranded path
   (`git diff --name-only`). `bd.AppendLines` is the existing idempotent writer
   (`bd/remnant.go:44-60`), and the parser ignores prefixes it does not know
   (2.5). This is the only moment the answer is reliably computable (2.7).
2. **At dispatch, Go renders a Remnant paragraph into the speccing prompt.**
   `reconcileChart` already has the Chart (`nami/nami.go:743`); `bd.RemnantOf`
   finds the Remnant by one edge (`bd/remnant.go:13-23`). `speccingPrompt` gains
   the Remnant's exit (its close reason, 2.6), the `Stranded:` line, and the
   absent beads and paths from step 1, with the instruction: these beads' notes
   and Decisions-so-far lines are not decisions for this Spec, and these paths
   are not on mainline. With no Remnant the paragraph is empty and the prompt is
   unchanged.
3. **The same paragraph serves a respin Chart.** Rendered from the Remnant the
   respin Chart is `caused-by`, it names the landed Chart, tells the session to
   read the landed Chart's closed defog beads and Survey as its own (3.2, 3.4),
   and names `refs/mugicrew/prototypes/<landed id>` (3.8). Nothing is absent under
   respin (3.5), so the lists are empty.

Why this one and not the others:

- **Not git at speccing time.** The range is unreferenced after drop (2.7), the
  per-bead trailers are not on mainline (2.4), and a rewritten branch has no
  usable range (2.7). Speccing is described as a bd-only session after the land
  (`route/route.go:83`).
- **Not a line on the Chart.** It would duplicate what the Remnant holds, and it
  needs a new section or a second writer on the Chart body (2.9).
- **Not re-closing the stranded beads `obsolete: container landed; carried by
  <remnant>`.** It would reuse the existing filter with no prompt change (1.5),
  and `carryToRemnant` already reopens and re-closes a bead (`session/stranded.go:100-103`).
  But the bead did settle a decision, which contradicts what a skipped reason
  means (ADR 0417 (mugicrew-every-defog-close-names-its-outcome…) §7), it leaves
  the Chart's Decisions-so-far lines standing (1.6), it says nothing about files
  or about the Survey, and under respin the same beads must read as decisions
  (3.5).
- **Not prompt prose that tells the session to find the Remnant itself.** The
  session can find it (1.3), but it would then need git for the bead and file
  lists, with the limits above.

Two changes this mechanism does not cover and the Spec needs anyway:

- The speccing tree must not be cut at `chart/<id>` for a Chart with a Remnant:
  it holds the stranded files (1.7) and is gone after drop (2.8). Cutting at the
  landed sha, which `reconcileChart` already holds (`nami/nami.go:663-667`),
  makes a dropped or offshoot file absent from the tree itself.
- The Chart re-file should copy notes, or the respin paragraph must tell the
  session to read a superseded bead's notes for its successor (3.7).

## Open questions / gaps

- **Branch rewritten after the pin.** With no `Tip..head` range (2.7), step 4.1
  cannot list stranded beads by trailer. Whether Go compares patch-ids, lists
  every bead closed after the Approval, or records "unknown" and has the session
  treat every post-Approval decision as absent is not answered by any primary
  source.
- **Which defog beads can integrate after the approved pin in practice.**
  `route.Route` sends grilling, Survey, research, prototype and chart-conflict
  efforts onto the Chart branch (`route/route.go:114-132`). This doc did not trace
  which of them can be open on a stamped, approved Chart (for example a
  Merge Request thread's grilling, `nami/nami.go:309-319`).
- **A carried grilling's Decisions-so-far line** (1.6) stands on the Chart body
  under every exit. Whether the exit drops it with `mugicrew chart drop`, or the
  prompt paragraph names it absent, is a Spec choice. Under respin the respin
  Chart is born with the landed Chart's body (Survey Q7), so the line travels
  with it.
- **Whether the Survey's own squash can be in `Tip..head`.** The Survey
  integrates onto the Chart (`route/route.go:114`). No source read here rules out
  a Survey commit after the pin; if it can happen, the Survey's notes need the
  same absent marking as a defog bead.
- **How a re-filed defog bead closes and with what reason** when it adopts a kept
  branch and needs no new session (3.7) belongs to the sibling research "How a
  Chart's stranded defog beads are re-filed and adopt their kept branches, and
  how a replay chart-conflict seeds the respin Chart". Section 3.6 assumes it
  closes with a completed reason.
- **A conflicting replay.** Until the replay chart-conflict integrates the seed
  (Survey Q8), the integrated-after-pin beads' files are not on the respin Chart
  branch. The respin Chart cannot drain while that chart-conflict is open
  (`nami/nami.go:648-654`), so speccing should not run before it, but no test or
  ADR states that for a Chart.
- **`main` is ahead of the Chart branch** on `bd/succession.go`
  (`ResearchedReason`, `IsResearchedReason`) and on `nami/nami.go` and
  `jinbe/remnant.go` (serializer refactors). None of it changes a finding here;
  the line numbers will move when the Chart is rebased.
