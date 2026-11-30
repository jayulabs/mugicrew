# ADR 0442: tui's five SQL reads become Go over one Core skeleton read, and the test floor is not a graph

Status: Accepted
Date: 2026-11-29

Amends:
- ADR 0441 (mugicrew-tui-tests-run-on-a-per-test-bdtest-fake…) item 1, whose
  floor was "one empty fake", and item 9, whose "restore that bd exports for
  tests" is not added;
- ADR 0232 (mugicrew-tui-on-demand-closed-beads-stay-loaded…) §3 and ADR 0286
  (mugicrew-stats-filter-takes-a-resolved-scope-map…) §3, whose `bd sql` reads
  are replaced by the one read of §1 below. Their load tiers and their walk
  stay as they are.

Complements ADR 0395 (mugicrew-bd-core-and-its-process-default…) and ADR 0438
(mugicrew-tui-keypress-writes-are-ruled-per-site…).

Chart mc-5bg93.26 (tui reaches bd only through bd.Core, each keypress write
naming its write class, its tests seeding a bdtest graph), settled by its
grilling mc-5bg93.26.8.

## Context

`docs/research/bd-helpers-tui-cli-paths-and-core-wrappers.md` §3.3 left six
reads with no Core form. Five run `bd sql` over bd's internal tables
(`DefaultIDs`, `ListSubtree`, `LoadLineage`, `Kinds`, `Spine`) and one runs
`bd search` (`SearchClosed`). The rig prototype stubbed them with throwaway
branches on `sealed`. It also needed three things from bdtest: a constructor
with no `testing.TB` for the floor, a replace-all for `send`'s mirror, and a way
for one test to put the CLI back.

Measured on the live graph on 2026-11-29 (8,094 beads, 8,009 closed; bd 1.3.0;
each read run two to five times):

| Read | Time |
|---|---|
| `DefaultIDs`' SQL (a 14-arm UNION) | 0.6–1.0 s |
| `LoadLineage`'s SQL | 0.3–0.5 s |
| `Kinds`' SQL | 0.2–0.25 s |
| the root half of `ListSubtree`'s SQL | 0.3–0.5 s |
| a bare `bd sql "select 1"` | 0.2 s |
| `bd list --all` | 1.4–2.1 s |
| `bd list -s closed` | 1.5–2.0 s |
| `bd search checkpoint -s closed` (1,596 hits) | 0.9–1.1 s |
| one flat dump of every edge and every bead's kind, status, type, created time, closed time and close reason | 0.5–0.8 s |

`bd search` matched a case-insensitive substring of title or id: six probes
(`checkpoint`, `heckpoin`, `CHECKPOINT`, `mc-5bg93.2`, `5bg93`, `bg93.2`) each
returned the count a `LIKE '%word%'` over title and id gives.

## Decision

1. **One skeleton read on `bd.Core`.** It returns every edge, and every bead's
   id, kind, status, type, created time, closed time and close reason. It
   carries no title and no body. The cli answers it with one flat `bd sql`; the
   fake answers it from its beads. One contract row pins it.
2. **The five reads are pure Go over the skeleton.** `DefaultIDs`,
   `ListSubtree`, `LoadLineage`, `Kinds` and `Spine` keep their signatures and
   lose their SQL. That Go is the production code, so the fake runs the same
   walk as real bd and there is no reference to keep in step with a query.
   `ListSubtree` is on the skeleton with the other four.
3. **The 24-hour windows of the default set read the process clock**, not
   Dolt's.
4. **Each read dumps for itself.** No memo shares one skeleton between them in
   this Spec.
5. **One closed-bead search on `bd.Core`**, by one word. The cli runs today's
   `bd search <word> -s closed`. The fake matches a case-insensitive substring
   of title or id. One contract row pins "a closed bead whose title or id
   contains the word, in any case, and no open bead". `SearchClosed` keeps its
   longest-word choice and its client-side filter over it.
6. **`readReady` moves onto `bd.Ready`**, and `bd.ReadyAll` is deleted. Both
   ran `bd ready -n 0 --json`.
7. **`SetFields` is one multi-field write on `bd.Core`** that takes the
   Serializer. The cli runs one `bd update` with every flag, as the edit form
   does today. The fake applies all the fields or none. One contract row pins
   it. `SetField` stays.
8. **The floor is not a graph.** `TestMain` installs a Core whose reads answer
   empty and whose writes return an error that names the rig. It takes no
   `testing.TB`, has no place where a test would fail, and holds no state
   between tests.
9. **`Fake.Replace(beads...)`** makes the graph exactly those beads. Comments,
   supersedes edges and the created-by-run and closed-by-run lists go. `FailOn`
   faults and `Calls` stay. There is no `Reset`.
10. **No `bd.UseCLI`.** The one test whose subject is the bd process writes
    `t.Cleanup(bd.Use(bd.CLI()))`.
11. **The fake has a close time.** Its `Close` stamps `Closed`. When it answers
    the skeleton, a closed bead whose `Closed` is zero is reported as closed
    just now. A test about a window sets `Closed` itself.

## Considered options

- **A Core method per SQL read, the fake running a Go reference of each.**
  Rejected: two implementations of each read, the 14-arm default set included,
  compared only on the opt-in real-bd leg.
- **A rewrite over `List` and `Edges`, with no new method.** Rejected: each
  read becomes a `bd list --all` at 1.4–2.1 s, and the default load stops being
  bounded (ADR 0232).
- **`Kinds` and `SearchClosed` from `List` alone**, as the prototype answered
  them. Rejected for the same cost: `bd list -s closed` is 1.5–2.0 s on every
  search and grows with closed history.
- **A targeted Core method for `ListSubtree`.** Not taken: a Goto pays at most
  about 0.3 s more on the skeleton.
- **A real fake as the floor, built without a `testing.TB`.** Rejected: it
  panics the binary where a test would fail, and a write that reaches it stays
  for every later test. The prototype's floor took 17 reads and no write.
- **Three `SetField` calls for the edit form.** Rejected: a failure after the
  first leaves a partial edit, and the retry then refuses with "title changed
  elsewhere" because the live value no longer equals the form's snapshot.
- **The fake reports a zero close time as it is.** Rejected: every fixture
  that needs a recently closed bead would gain a `Closed` field, to model a
  state real bd cannot hold.
- **A memo of the skeleton across the five reads.** Out of this Spec: it adds
  a staleness rule and an invalidation after the TUI's own writes.

## Consequences

- `Kinds` and `LoadLineage` each get about 0.3 s slower. `DefaultIDs` is no
  slower than today. `mugicrew stats` reads its lineage through the same
  skeleton.
- The skeleton grows with the graph, as the lineage dump already does.
- Five SQLs and their row parsing leave `bd/`. The tests in `bd/` that feed
  those reads SQL rows through `run` are rewritten onto the skeleton.
- A write made by a test that never asked the rig for its graph now fails that
  test with the floor's error.
- **Estimated, not built:** `bd/` comes to roughly +600 to +900 / −250 to −400
  lines, against the earlier +700 to +1,100 / −150 to −300.
- Not verified: that `bd update` with several flags is one store transaction
  in bd 1.3.0. It is one process call, as it is today.
- Not measured: `ListSubtree`'s whole SQL (only its root half), and
  `Spine`'s SQL.
- Not worked out: which of the six tests that lean on closed beads in the
  default set lean on a windowed arm. Item 11 keeps their fixtures either way.
