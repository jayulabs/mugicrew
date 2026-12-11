# Direct SQL that reproduces bd ready and the polled bd list reads

Status: Research (input to the Spec of "mugicrew's polling reads stop keeping the Bead Graph's dolt server busy", mc-84ply)
Date: 2026-12-10
Bead: mc-84ply.3

## Purpose

The Survey (decision D4, Survey notes) allows a direct read-only connection to bd's dolt sql-server for the probe
and the hot polling reads. It also requires a contract test, pinned to the bd version, showing those reads return
the same rows as `bd list` / `bd ready`. This doc gives, for bd 1.3.0 (the pinned build):

- the SQL for each polled read: OpenSet, OpenList, InProgress, PausedList and Ready. Each is two steps: ids first,
  then every aggregate scoped by a literal `IN` list, the shape the Signal measured at ~90 ms.
- the bd source lines each query mirrors.
- the table and column surface this binds mugicrew to, which is what the contract test must pin (D4).
- how to read the pinned version cheaply at process start (D7).

All bd citations are to the beads 1.3.0 source the devShell's `bd` was built from: `/nix/store/rsg0aksz51xvzxqfag1fxdzp7xzm8rjl-source`
(the `src` of derivation `beads-1.3.0`, read with `nix derivation show /nix/store/d8q57kjnhp8n3kqjkh7zs82snbxwngqv-beads-1.3.0`).
Paths below are relative to that root, prefixed `beads:`. Paths without a prefix are relative to `apps/mugicrew/`.

## 1. What mugicrew runs today, and which fields it reads

| Read | mugicrew helper | Exact bd argv | Callers |
|---|---|---|---|
| OpenSet | `bd/bd.go:688-690` | `bd list -n 0 --status open,in_progress,blocked,deferred --json` | TUI fast tier `tui/live.go:287`; `loop/config.go:710`; `triage_locate_verb.go:22` |
| OpenList | `bd/succession.go:1291-1293` | `bd list -n 0 --status open,in_progress,deferred --json` | loop tick `loop/loop.go:778`; `tui/actions_io.go:144` |
| InProgress | `bd/succession.go:1298-1300` | `bd list -n 50 --status in_progress --json` | loop tick `loop/loop.go:770`; `liveclaims/liveclaims.go:19`; `ps.go:42`; `doctor_sync.go:51`; `chopper/list.go:31` |
| PausedList | `bd/bd.go:1021-1023` | `bd list --all -n 0 --label-pattern 'paused:*' --json` | loop tick `loop/loop.go:774`; `chopper/list.go:35`; `tui/actions_io.go:164` |
| Ready | `bd/succession.go:1286` | `bd ready -n 0 --json` | TUI `tui/live.go:395`; loop tick `loop/loop.go:766`; `tui/actions_io.go:139` |

The argv comes from `cli.List`, `bd/core.go:270-306`. It always passes `-n <Limit>` (`core.go:282`), `--all` when
`Query.All` (`core.go:279-281`), `--label-pattern` (`core.go:292-294`), `--status` joined by commas (`core.go:298-300`)
and `--json`. `cli.Ready` is `bd ready -n 0 --json` (`bd/core.go:308-314`). `InProgress`'s 50 is
`defaultListCap` (`bd/core.go:527-529`), which equals bd's `workapi.DefaultListLimit = 50` (`beads:internal/workapi/list.go:20`).

All five parse through `parseBeadRows` (`bd/succession.go:1127-1196`). It reads these JSON keys, and only these:
`id, title, description, status, labels, parent, priority, created_at, updated_at, assignee, started_at, closed_at,
issue_type, close_reason, created_by, external_ref, metadata, notes, design, acceptance_criteria, comment_count`, plus
each `dependencies[]` element's `depends_on_id, type, created_at` (`succession.go:1128-1155`). (`dependency_type` is
read too, but only `bd dep list` rows carry it: `succession.go:1125-1126`.) It does **not** read `dependency_count`,
`dependent_count`, the lease fields or any other Issue field. That matters for §3: the reverse-blocker aggregate
bd computes for `dependent_count` can be dropped.

The key-to-column map is the bd JSON shape: `types.IssueWithCounts` embeds `*Issue` and adds `comment_count` and
`parent` (`beads:internal/types/types.go:1139-1145`). `Issue` carries `labels` and `dependencies`
(`types.go:137-138`). `Dependency` carries `depends_on_id`, `type`, `created_at` (`types.go:1105-1116`).

Order matters for Ready. The loop sorts candidates with `slices.SortedStableFunc` (`loop/loop.go:1535-1537`), so
when two candidates tie on effective priority, bd's row order decides. The direct query must reproduce that order
too, not just the row set.

## 2. How bd 1.3.0 answers these commands on this graph

**Route.** This graph runs `dolt_mode: "server"` (`$BEADS_DIR/metadata.json`). That is server mode, not proxied-server
mode (`beads:cmd/bd/main.go:560-568` sets `proxiedServerMode` from `cfg.IsDoltProxiedServerMode()`;
`beads:cmd/bd/store_factory.go:40-45`). So `bd list --json` takes the direct route: `reader.List(ctx, in.ListRequest)`
(`beads:cmd/bd/list.go:255-280`). The reader is `storereader.New(store)` (`beads:internal/storage/dolt/issue_reader.go:10-24`),
whose `List` runs `SearchIssuesWithCounts` (`beads:internal/workapi/storereader/reader.go:100-131`). `bd ready --json`
calls `activeStore.GetReadyWorkWithCounts(ctx, filter)` directly (`beads:cmd/bd/ready.go:166-167`). Both run inside one
read transaction (`beads:internal/storage/dolt/queries.go:40-48`, `109-118`).

**List limit.** mugicrew always passes `-n`, so `limitChanged` holds and `effectiveLimit = limit` (`beads:cmd/bd/list_input.go:55-56`, `303-306`).
For a limit above 0 the reader fetches one extra row (`WithFetchOneExtra`, `beads:internal/workapi/sort.go:136-144`;
`reader.go:111`). `FinishPageAt` then trims back to the page (`beads:internal/workapi/page.go:136-151`). With no
`--sort`, `SortRows` is a no-op (`page.go:42-45`), so storage order is the output order.

**Row cap.** `MaxRows` comes only from `--max-rows` or `BEADS_MAX_ROWS` (`beads:cmd/bd/max_rows.go:102-115`). With
neither set it is 0, and `EffectiveSearchLimit(limit, 0) = limit` (`beads:internal/storage/issueops/search.go:505-512`).

**List filter** (`workapi.BuildListFilter`, `beads:internal/workapi/list.go:186-407`) for these argv:

- `--status a,b,…` with more than one part becomes `Statuses` (`status IN (…)`); a single part becomes `Status`
  (`status = ?`) (`list.go:231-235`, `504-528`; SQL at `beads:internal/storage/sqlbuild/filter.go:105-116`).
- Default status exclusion (closed, pinned, custom done/frozen) applies only when no `--status` is given and `--all`
  is not set (`list.go:237-245`). None of the five reads hits it.
- `Pinned=false` unless the selector names `pinned`/`hooked` or `--all` is set (`list.go:346-352`) →
  `(pinned = 0 OR pinned IS NULL)` (`filter.go:226-232`). OpenSet, OpenList and InProgress get it; PausedList (`--all`) does not.
- `applyTypeSuppressions` (`list.go:418-448`): `IsTemplate=false` → `(is_template = 0 OR is_template IS NULL)`
  (`filter.go:253-259`); `gate` excluded; every infra type excluded (`issue_type NOT IN (…)`, `filter.go:130-137`);
  `SkipWisps=true`, so the `wisps` table is never read for a list (`beads:internal/storage/issueops/search_counts.go:51-53`).
- The infra types come from config key `types.infra`, then YAML, then the default `agent, role, message`
  (`beads:internal/storage/issueops/config_helpers.go:472-495`; `beads:internal/storage/domain/infra_types.go:5`).
  `bd sql "SELECT key, value FROM config"` on this graph lists no `types.infra` row (13 rows: compaction keys,
  `issue_prefix`, three `kv.memory.*`), and `$BEADS_DIR/config.yaml` has no uncommented keys. So the set is
  `agent, role, message`.
- `--label-pattern 'paused:*'` → `id IN (SELECT issue_id FROM labels WHERE label LIKE ? ESCAPE '|')` with
  `globToLikePattern("paused:*") = "paused:%"` (`filter.go:217-220`, `377-394`).
- Order: the empty sort key renders `ORDER BY i.priority ASC, i.created_at DESC, i.id ASC`
  (`beads:internal/storage/sqlbuild/sort.go:17-21`, `85-86`, `100-114`; `search_counts.go:132`).

**Ready filter** (`workapi.BuildReadyFilter`, `beads:internal/workapi/ready.go:42-103`; WHERE built by
`sqlbuild.BuildReadyWorkWhere`, `beads:internal/storage/sqlbuild/ready.go:93-215`):

- `Status: open` only, not `in_progress` (`workapi/ready.go:44-45`) → `status = ?` (`sqlbuild/ready.go:97-99`).
- Always added: `(pinned = 0 OR pinned IS NULL)` and `is_blocked = 0` (`sqlbuild/ready.go:107-111`).
- Without `--include-ephemeral`: `(ephemeral = 0 OR ephemeral IS NULL)` (`sqlbuild/ready.go:112-114`).
- With no `--type`: `issue_type NOT IN ('merge-request','gate','molecule','rig','agent','role','message')`
  (`sqlbuild/ready.go:16-38`, `120-127`). This uses the **default** infra list (`domain.DefaultInfraTypes()`), not
  the `types.infra` config. That differs from the list path.
- Ready has **no** `is_template` clause, unlike `bd list`.
- Without `--include-deferred`, two clauses are added:
  `(defer_until IS NULL OR defer_until <= UTC_TIMESTAMP())`, and `id NOT IN (<children of future-deferred parents>)`
  (`sqlbuild/ready.go:135-146`). The id set comes from `getChildrenOfDeferredParentsInTx`
  (`beads:internal/storage/issueops/ready_work.go:513-584`). It returns nothing unless some `issues`/`wisps` row has
  `defer_until > UTC_TIMESTAMP()` (`ready_work.go:514-538`). Otherwise it collects the direct parent-child children
  of those parents across `dependencies`/`wisp_dependencies` × `issues`/`wisps` (`ready_work.go:540-583`). Only
  direct children count, not grandchildren.
- Order: `--sort` defaults to `priority` (`beads:cmd/bd/ready.go:709`), which is
  `ORDER BY priority ASC, created_at ASC, id ASC` (`sqlbuild/ready.go:55-56`, via
  `ready_work.go:40-42`). The hybrid policy only applies when `--sort hybrid` (or an empty string) is passed
  (`sqlbuild/ready.go:57-65`). My first parity run used the hybrid order by mistake; it gave the right set in the
  wrong order (§5).
- `-n 0` → `Limit 0` → the predicate-form query with no `LIMIT` (`issueops/ready_work_counts.go:154-157`). The
  by-ids page form (`ready_work_counts.go:159-196`) only runs for a positive limit.
- Wisps: the `wisps` table is read and merged unless it is empty or `wisp_dependencies` is missing
  (`ready_work_counts.go:45-90`). On this graph `bd sql "SELECT COUNT(*) FROM wisps"` → `0`.

**Two bd-side effects a read-only connection does not reproduce:**

1. **`bd ready` writes before it reads.** `GetReadyWorkWithCounts` first runs `wakeExpiredDefers`
   (`beads:internal/storage/dolt/queries.go:109-110`, `57-80`). For every `status='deferred'` row whose non-null
   `defer_until` has passed, that sweep sets `status='open', defer_until=NULL, updated_at=now, row_lock=fresh`
   (`beads:internal/storage/issueops/wake_defers.go:53-72`, `80-84`, `115-120`). When it wakes issues it makes a Dolt
   version commit on `issues`, `events` (`queries.go:67-74`). A woken bead then shows in that same `bd ready`.
   A read-only direct Ready would see it as `deferred` and leave it out.

   For mugicrew's own beads the sweep is a no-op. mugicrew stores Drafts as dateless `deferred`
   (`bd/succession.go:277`, `bd/core.go:377`), and the sweep never touches a dateless defer (`wake_defers.go:40-41`).
   On the live graph, `bd sql "SELECT COUNT(*) AS n, SUM(defer_until IS NOT NULL) AS dated FROM issues WHERE status='deferred'"`
   → `0 | <nil>`. Only a human `bd defer --until` / `bd update --defer` makes a bead the sweep would wake.

2. **`is_blocked` is a stored column that bd's write path maintains.** Ready trusts it as-is (`sqlbuild/ready.go:110`).
   The write path recomputes it: `RecomputeIsBlockedInTx` (`beads:internal/storage/issueops/blocked_state.go:105-190`),
   the merge recompute (`issueops/blocked_merge.go:38-89`), and migrations `0046`/`0047`/`0059`
   (`beads:internal/storage/schema/migrations/`). So the direct read does not have to re-derive blocking rules. It
   inherits them by reading `is_blocked = 0`, and they stay bd's.

## 3. The queries

Notation: `{IDS}` is the literal, quoted, comma-joined id list returned by step 1 (`'mc-a','mc-b',…`). If step 1
returns no ids, skip step 2: bd returns `[]` (`page.go:147-149`). Run both steps in one read transaction (or at one
`AS OF` commit) so the id set and its hydration come from the same snapshot, as bd's single `withReadTx` does
(`dolt/queries.go:42`, `112`).

### 3.1 Step 1, the id queries

OpenSet (mirrors `filter.go:109-116`, `130-137`, `226-232`, `253-259`; order `sort.go:85-86`):

```sql
SELECT id FROM issues
WHERE status IN ('open','in_progress','blocked','deferred')
  AND issue_type NOT IN ('gate','agent','role','message')
  AND (pinned = 0 OR pinned IS NULL)
  AND (is_template = 0 OR is_template IS NULL)
ORDER BY priority ASC, created_at DESC, id ASC
```

OpenList: the same with `status IN ('open','in_progress','deferred')`.

InProgress (single status → `status = ?`, `filter.go:105-108`; page of 50, `list_input.go:303-306`):

```sql
SELECT id FROM issues
WHERE status = 'in_progress'
  AND issue_type NOT IN ('gate','agent','role','message')
  AND (pinned = 0 OR pinned IS NULL)
  AND (is_template = 0 OR is_template IS NULL)
ORDER BY priority ASC, created_at DESC, id ASC
LIMIT 50
```

PausedList (`--all`: no status, no pinned clause; `list.go:237`, `349`; label pattern `filter.go:217-220`):

```sql
SELECT id FROM issues
WHERE issue_type NOT IN ('gate','agent','role','message')
  AND id IN (SELECT issue_id FROM labels WHERE label LIKE 'paused:%' ESCAPE '|')
  AND (is_template = 0 OR is_template IS NULL)
ORDER BY priority ASC, created_at DESC, id ASC
```

Ready (`sqlbuild/ready.go:93-215`; order `ready.go:55-56`; deferred-parent children inlined as a subquery equal
to `ready_work.go:540-583` for the `dependencies`×`issues` leg):

```sql
SELECT id FROM issues
WHERE status = 'open'
  AND (pinned = 0 OR pinned IS NULL)
  AND is_blocked = 0
  AND (ephemeral = 0 OR ephemeral IS NULL)
  AND issue_type NOT IN ('merge-request','gate','molecule','rig','agent','role','message')
  AND (defer_until IS NULL OR defer_until <= UTC_TIMESTAMP())
  AND id NOT IN (
        SELECT d.issue_id FROM dependencies d
        JOIN issues p ON p.id = d.depends_on_issue_id
        WHERE d.type = 'parent-child'
          AND p.defer_until IS NOT NULL AND p.defer_until > UTC_TIMESTAMP())
ORDER BY priority ASC, created_at ASC, id ASC
```

bd computes the deferred-children set in Go as literal ids, and only when a future-deferred row exists
(`ready_work.go:514-538`). Inlining it as a subquery gives the same set. It also covers the
`wisp_dependencies`×`wisps` legs only if the wisp plane is added (§6).

### 3.2 Step 2, hydration by literal ids (all five reads)

This is bd's by-ids form of `SearchCountsSQL` (`beads:internal/storage/sqlbuild/counts.go:132-287`, the `byIDs`
branches at `139-148`, `223-225`), cut to the fields `parseBeadRows` reads (§1). It drops `dc` and `rc`, the
`dependency_count`/`dependent_count` aggregates (`counts.go:175-198`), and the `leases` overlay (`sqlbuild.go:79`,
`99-101`), because mugicrew reads none of them. `rc` is the costly reverse-blocker self-join (`counts.go:84-88`).

```sql
SELECT i.id, i.title, i.description, i.design, i.acceptance_criteria, i.notes,
       i.status, i.priority, i.issue_type, i.assignee,
       i.created_at, i.created_by, i.updated_at, i.started_at, i.closed_at,
       i.external_ref, i.close_reason, CAST(i.metadata AS CHAR) AS metadata,
       l.labels_json, COALESCE(cc.cnt, 0) AS comment_count, pc.parent_id, d.deps_json
FROM issues i
LEFT JOIN (SELECT issue_id, JSON_ARRAYAGG(label) AS labels_json
           FROM labels WHERE issue_id IN ({IDS}) GROUP BY issue_id) l ON l.issue_id = i.id
LEFT JOIN (SELECT issue_id, COUNT(*) AS cnt
           FROM comments WHERE issue_id IN ({IDS}) GROUP BY issue_id) cc ON cc.issue_id = i.id
LEFT JOIN (SELECT issue_id,
                  MIN(COALESCE(depends_on_issue_id, depends_on_wisp_id, depends_on_external)) AS parent_id
           FROM dependencies WHERE type = 'parent-child' AND issue_id IN ({IDS})
           GROUP BY issue_id) pc ON pc.issue_id = i.id
LEFT JOIN (SELECT issue_id, JSON_ARRAYAGG(JSON_OBJECT(
                    'depends_on_id', COALESCE(depends_on_issue_id, depends_on_wisp_id, depends_on_external),
                    'type', type,
                    'created_at', DATE_FORMAT(created_at, '%Y-%m-%dT%H:%i:%sZ'))) AS deps_json
           FROM dependencies WHERE issue_id IN ({IDS}) GROUP BY issue_id) d ON d.issue_id = i.id
WHERE i.id IN ({IDS})
```

Each piece and the bd source it mirrors:

- `labels_json` → `counts.go:162-169`. bd sorts the labels in Go (`issueops/ready_work_counts.go:348-355`), so the
  caller must `sort.Strings` them too.
- `comment_count` → `counts.go:190-195`, `175-177`.
- `parent_id` → `counts.go:237-243`. bd's `DepTargetExpr` is `COALESCE(depends_on_issue_id, depends_on_wisp_id, depends_on_external)`
  (`sqlbuild.go:40`).
- `deps_json` → `counts.go:244-249` with `DepJSONObject` (`counts.go:18-26`), cut to the three keys mugicrew reads.
  Element order inside `JSON_ARRAYAGG` is unspecified in bd too (`counts.go:95-98`). mugicrew already orders the
  discovered-from list itself (`bd/succession.go:1190-1192`) and keeps blocks/related in edge order.
- Issue columns are a subset of `IssueBaseColumns` (`sqlbuild.go:46-55`). They need the same conversions bd's
  `ScanIssueFrom` applies (`issueops/scan.go:70-243`): NULL → `""` for `assignee`, `created_by`, `external_ref`,
  `close_reason` (`scan.go:129-158`); NULL `started_at`/`closed_at` → zero time (`scan.go:119-124`); metadata `""` or
  `{}` → no metadata (`scan.go:219-222`). `created_at`/`updated_at` are `datetime` columns
  (`information_schema.COLUMNS`, §5) holding UTC, which is what bd emits with a `Z` (§5).
- Row order: the `IN` hydration does not preserve order. Reorder the rows to step 1's id order, as bd's own by-ids
  path does (`ready_work_counts.go:188-196`).
- For more than 200 ids, bd chunks the `IN` list at `sqlbuild.QueryBatchSize = 200` (`sqlbuild.go:105`,
  `ready_work_counts.go:171-186`). The live sets are 4–87 ids (§5), so a single statement is enough today.

## 4. The schema surface the contract test must pin (D4)

Tables: `issues`, `labels`, `comments`, `dependencies`, and `config` (only if `types.infra` is read rather than
hard-coded; see Open questions). If wisps are ever read: `wisps`, `wisp_dependencies`. `bd sql "SHOW TABLES"` on this
graph lists all of these among its 33 tables.

Columns:

- `issues`: `id, title, description, design, acceptance_criteria, notes, status, priority, issue_type, assignee,
  created_at, created_by, updated_at, started_at, closed_at, external_ref, close_reason, metadata` (hydration), plus
  `pinned, is_template, is_blocked, ephemeral, defer_until` (filters). Live types (`information_schema.COLUMNS`):
  the timestamps and `defer_until` are `datetime`; `pinned`, `is_template`, `is_blocked`, `ephemeral` are `tinyint`;
  `metadata` is `json`.
- `labels`: `issue_id, label`.
- `comments`: `issue_id`.
- `dependencies`: `issue_id, depends_on_issue_id, depends_on_wisp_id, depends_on_external, type, created_at`.
- Literal values the queries embed: statuses `open, in_progress, blocked, deferred`; dependency type `parent-child`;
  the list exclusion set `gate` + infra `agent, role, message`; the ready exclusion set
  `merge-request, gate, molecule, rig, agent, role, message` (`sqlbuild/ready.go:16-38`); the list order
  `priority ASC, created_at DESC, id ASC` and the ready order `priority ASC, created_at ASC, id ASC`.

Behaviours the contract test has to cover as well as the columns:

- `is_blocked` is kept current by bd's writes (§2). The test should seed a blocked bead with `bd dep add`, then
  check that Ready leaves it out.
- The defer-wake sweep (§2). Either seed a dated, already-expired defer and decide the expected result (see Open
  questions), or assert the precondition that mugicrew only writes dateless defers.
- A paused bead that is closed, to check `--all`; a `gate`/`agent` typed bead to check the type exclusions; a
  template, which `bd list` drops and `bd ready` keeps.

The same rows can only be expected under bd's default config:

- no `directory.labels` matching the cwd. Otherwise both commands add `LabelsAny`
  (`beads:cmd/bd/list_input.go:297-301`; `beads:cmd/bd/ready_input.go:204-212`; `beads:internal/config/config.go:898-913`).
- no contributor routing to another repo (`openRoutedReadStore`, `beads:cmd/bd/routing_read.go:162-175`, called at
  `list.go:232` and `ready.go:116`).
- no `BEADS_MAX_ROWS`.
- no `types.infra` override.

## 5. Parity check on the live graph

Throwaway script (outside the repo) compared, for each of the five reads, the ids, their order and every field
`parseBeadRows` reads between the exact mugicrew argv (§1) and the two-step SQL of §3 sent through
`bd sql --json`. It ran on the Workspace's live Bead Graph, 2026-12-10, bd 1.3.0 (`bd version` → `bd version 1.3.0 (dev)`):

```
OpenSet: bd=87 sql=87 same_set=True same_order=True
  field mismatches: 0
OpenList: bd=87 sql=87 same_set=True same_order=True
  field mismatches: 0
InProgress: bd=6 sql=6 same_set=True same_order=True
  field mismatches: 0
PausedList: bd=4 sql=4 same_set=True same_order=True
  field mismatches: 0
Ready: bd=70 sql=70 same_set=True same_order=True
  field mismatches: 0
```

Fields compared: title, description, notes, design, acceptance_criteria, status, priority, issue_type, assignee,
created_by, external_ref, close_reason, the sorted labels, comment_count, parent, metadata, and each dependency's
(depends_on_id, type, created_at) as a sorted multiset. Timestamp encoding was checked separately on one row:
`bd list` gave `created_at 2026-12-10T22:00:57Z`, and `bd sql --json` on `issues.created_at` gave
`"2026-12-10T22:00:57Z"`.

The first run ordered Ready by bd's hybrid policy and got `same_set=True same_order=False`. bd's output was in
`priority ASC, created_at ASC` order, and that led to the `--sort` default of `priority` (`ready.go:709`). The
corrected order matched.

On this graph OpenSet equals OpenList because no bead has status `blocked`. So the check does not tell the two
status sets apart; the seeded contract test has to.

## 6. Reading the pinned bd version at process start (D7)

Options, cheapest first:

- **Schema version over the direct connection**, with no process spawn:
  `SELECT COALESCE(MAX(version), 0) FROM schema_migrations` is the probe bd runs itself (it appears in
  `beads:internal/storage/schema/content_hash_test.go:113`). bd 1.3.0's latest embedded migration is `0066`
  (`beads:internal/storage/schema/migrations/0066_add_events_journal_actor.up.sql`, embedded by
  `schema.go:218-221`, `LatestVersion` at `schema.go:505-510`). The latest ignored migration is `0026`
  (`migrations/ignored/0026_dep_rekey_dedup_marker.up.sql`). Live: `schema_migrations` top row `66`,
  `ignored_schema_migrations` top row `26`. This pins what the queries actually bind to, the schema. It does not pin
  bd's query semantics (filters, ordering, the wake sweep), which can change in a bd release without a migration.
- **`bd version`**, one exec: it is in bd's no-database command list (`beads:cmd/bd/main.go:1167`). Timed here at
  `0.09 s` three runs in a row (`/usr/bin/time -f "%e s" bd version`), against `0.18–0.20 s` for `bd sql "select 1"`.
  `bd version --json` → `{"build":"dev","schema_version":1,"version":"1.3.0",…}`. The JSON's `schema_version` is 1,
  not the migration number, so it can't stand in for the schema check.

mugicrew already parses `bd version`'s third field against a floor in doctor
(`doctor_tools.go:65`, `name: "bd", verArgs: ["version"], field: 2, floor: "1.3.0"`). A D7 check can reuse that parse
with an exact match in place of the floor.

## Open questions / gaps

- **Defer-wake divergence (needs a decision in the Spec).** A read-only direct Ready cannot run bd's wake sweep.
  Three options, none decided here:
  - add `OR (status='deferred' AND defer_until IS NOT NULL AND defer_until <= UTC_TIMESTAMP())` to the Ready id
    query and report those rows as `open`;
  - rely on the 30 s forced bd read (D2) to wake them, if that forced read is `bd ready`;
  - assert mugicrew only writes dateless defers and accept the gap for human-dated ones.

  The wake also makes a Dolt commit (`dolt/queries.go:67-74`), which the change probe of
  "Which cheap probe changes on every write the polled bead sets can see" will see.
- **Infra types: config or constant.** The list path honours `types.infra` from the `config` table
  (`config_helpers.go:472-495`); the ready path ignores it (`sqlbuild/ready.go:23-25`). Hard-coding
  `agent, role, message` matches this graph today. Reading `config.types.infra` would follow an override.
- **Wisps.** The list reads skip the wisp plane (`SkipWisps`). Ready merges non-ephemeral, unblocked wisps when the
  `wisps` table is non-empty (`ready_work_counts.go:45-90`). The live table is empty, and no non-test Go file under `apps/mugicrew/`
  mentions wisps at all (`grep -rl -i wisp apps/mugicrew`, filtered to non-test `.go` files, returns nothing). The queries above are
  issues-only. Whether the contract test should pin "wisps empty" or the direct path should add the wisp leg is open.
- **Snapshot consistency.** bd reads in one transaction. The direct path needs step 1 and step 2 in one transaction
  (or `AS OF` one commit), or a write between them can drop a row or hydrate a stale one. The Go driver's isolation
  behaviour against Dolt was not tested here.
- **Driver details not checked:** `parseTime`/`loc=UTC` for `datetime` columns under `CGO_ENABLED=0`. The Chart
  lists this under Not-yet-specified.
- **Timing.** This doc did not re-measure the trimmed hydration, which drops `rc`. The Signal's ~90 ms was measured
  for the full by-ids form.
