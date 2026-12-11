package bddirect

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// Read names one of the five polling reads (Spec mc-f1ym4 D4).
type Read string

const (
	OpenSet    Read = "OpenSet"    // bd list -n 0 --status open,in_progress,blocked,deferred
	OpenList   Read = "OpenList"   // bd list -n 0 --status open,in_progress,deferred
	InProgress Read = "InProgress" // bd list -n 50 --status in_progress
	PausedList Read = "PausedList" // bd list --all -n 0 --label-pattern paused:*
	Ready      Read = "Ready"      // bd ready -n 0
	// OpenReady is the TUI's one fast-tier read: OpenSet's rows under Rows[OpenSet], and Ready
	// worked out in memory from the same step 1 under Rows[Ready] (FR8). It never wakes a defer.
	OpenReady Read = "OpenReady"
)

// The list exclusions are gate plus bd's default infra types, as bd's ready path hard-codes
// them (agent, role, message). Both assume bd's default config and an empty wisps table; the
// contract test pins those preconditions.
const (
	listFilter = `issue_type NOT IN ('gate','agent','role','message')
  AND (is_template = 0 OR is_template IS NULL)`
	listOrder = `ORDER BY priority ASC, created_at DESC, id ASC`
)

var idQueries = map[Read]string{
	OpenSet: `SELECT id FROM issues
WHERE status IN ('open','in_progress','blocked','deferred')
  AND (pinned = 0 OR pinned IS NULL) AND ` + listFilter + "\n" + listOrder,
	OpenList: `SELECT id FROM issues
WHERE status IN ('open','in_progress','deferred')
  AND (pinned = 0 OR pinned IS NULL) AND ` + listFilter + "\n" + listOrder,
	InProgress: `SELECT id FROM issues
WHERE status = 'in_progress'
  AND (pinned = 0 OR pinned IS NULL) AND ` + listFilter + "\n" + listOrder + "\nLIMIT 50",
	PausedList: `SELECT id FROM issues
WHERE id IN (SELECT issue_id FROM labels WHERE label LIKE 'paused:%' ESCAPE '|')
  AND ` + listFilter + "\n" + listOrder,
	Ready: `SELECT id FROM issues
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
ORDER BY priority ASC, created_at ASC, id ASC`,
}

// openReadySQL is OpenSet's step 1 keeping templates (bd ready keeps them, bd list drops them),
// with Ready's filter evaluated per row. The ready column is Ready's WHERE, minus the status
// and pin tests the open set already carries (status open is tested here).
const openReadySQL = `SELECT id, COALESCE(is_template, 0) AS tmpl,
  (status = 'open'
   AND is_blocked = 0
   AND (ephemeral = 0 OR ephemeral IS NULL)
   AND issue_type NOT IN ('merge-request','gate','molecule','rig','agent','role','message')
   AND (defer_until IS NULL OR defer_until <= UTC_TIMESTAMP())
   AND id NOT IN (
        SELECT d.issue_id FROM dependencies d
        JOIN issues p ON p.id = d.depends_on_issue_id
        WHERE d.type = 'parent-child'
          AND p.defer_until IS NOT NULL AND p.defer_until > UTC_TIMESTAMP())) AS ready
FROM issues
WHERE status IN ('open','in_progress','blocked','deferred')
  AND (pinned = 0 OR pinned IS NULL)
  AND issue_type NOT IN ('gate','agent','role','message')
` + listOrder

// openReady is step 1 of OpenReady: the open set's ids (templates dropped) in bd list's order,
// and the ids Ready holds, in memory order once hydrated.
func openReady(ctx context.Context, tx *sql.Tx) (open, ready, all []string, err error) {
	rs, err := tx.QueryContext(ctx, openReadySQL)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var id string
		var tmpl, rdy sql.NullInt64
		if err := rs.Scan(&id, &tmpl, &rdy); err != nil {
			return nil, nil, nil, err
		}
		all = append(all, id)
		if tmpl.Int64 == 0 {
			open = append(open, id)
		}
		if rdy.Int64 != 0 {
			ready = append(ready, id)
		}
	}
	return open, ready, all, rs.Err()
}

// hydrateChunk is bd's QueryBatchSize: an IN list is cut at this many ids.
const hydrateChunk = 200

// hydrateSQL is step 2: the columns parseBeadRows reads, scoped by one literal id list. It
// drops bd's dependent_count aggregate, which mugicrew never reads.
const hydrateSQL = `SELECT i.id, i.title, i.description, i.design, i.acceptance_criteria, i.notes,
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
WHERE i.id IN ({IDS})`

// Reads is the direct implementation of the polling reads over one read-only connection.
type Reads struct {
	db           *sql.DB
	betweenSteps func() // test seam: runs after every step 1 and before step 2
}

// NewReads wraps the process's one connection (see Open).
func NewReads(db *sql.DB) *Reads { return &Reads{db: db} }

// Cycle is one read cycle's result: the rows of each requested read, and the probe value
// taken inside the same snapshot as those rows (FR9, FR10). A caller stores Probe, so a write
// that lands during the cycle moves the next probe.
type Cycle struct {
	Probe string
	Rows  map[Read][]bd.Bead
}

// Cycle runs the requested reads in one START TRANSACTION READ ONLY, the probe first inside
// it, then step 1 (ids) of every read, then one step 2 (hydration) over their union. AS OF is
// not used: it misses uncommitted working-set writes that the probe sees.
func (r *Reads) Cycle(ctx context.Context, reads ...Read) (Cycle, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Cycle{}, err
	}
	defer tx.Rollback()
	probe, err := Probe(ctx, tx)
	if err != nil {
		return Cycle{}, err
	}
	order := make(map[Read][]string, len(reads))
	var union []string
	var openIDs, readyIDs []string
	for _, rd := range reads {
		if rd == OpenReady {
			var all []string
			var err error
			if openIDs, readyIDs, all, err = openReady(ctx, tx); err != nil {
				return Cycle{}, fmt.Errorf("%s: %w", rd, err)
			}
			order[OpenSet] = openIDs
			union = append(union, all...)
			continue
		}
		q, ok := idQueries[rd]
		if !ok {
			return Cycle{}, fmt.Errorf("bddirect: unknown read %q", rd)
		}
		ids, err := queryIDs(ctx, tx, q)
		if err != nil {
			return Cycle{}, fmt.Errorf("%s: %w", rd, err)
		}
		order[rd] = ids
		union = append(union, ids...)
	}
	if r.betweenSteps != nil {
		r.betweenSteps()
	}
	rows, err := hydrate(ctx, tx, union)
	if err != nil {
		return Cycle{}, err
	}
	out := Cycle{Probe: probe, Rows: make(map[Read][]bd.Bead, len(reads))}
	for rd, ids := range order {
		beads, err := assemble(ids, rows)
		if err != nil {
			return Cycle{}, fmt.Errorf("%s: %w", rd, err)
		}
		out.Rows[rd] = beads
	}
	if slices.Contains(reads, OpenReady) {
		ready, err := assemble(readyIDs, rows)
		if err != nil {
			return Cycle{}, fmt.Errorf("%s: %w", OpenReady, err)
		}
		// bd ready's order: priority, created_at ASC, id ASC.
		sort.SliceStable(ready, func(i, j int) bool {
			a, b := ready[i], ready[j]
			return listLess(a.Priority, b.Priority, a.Created, b.Created, a.ID, b.ID, false)
		})
		out.Rows[Ready] = ready
		out.Rows[OpenReady] = nil
	}
	return out, tx.Commit()
}

// Probe is the change probe on its own, for the Reads source.
func (r *Reads) Probe(ctx context.Context) (string, error) { return Probe(ctx, r.db) }

// ExpiredDefer is the ids of the dated defers that have passed their time and are still
// deferred. A dateless defer (a Draft) is never found.
func (r *Reads) ExpiredDefer(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM issues WHERE status = 'deferred'
AND defer_until IS NOT NULL AND defer_until <= UTC_TIMESTAMP() ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ByIDs is bd list --all --id for ids: step 1 keeps the ids the graph has that a list shows
// (no gate, infra type or template; any status, pinned too) in bd list's order, step 2 hydrates
// them. An id the graph lacks is absent.
func (r *Reads) ByIDs(ctx context.Context, ids []string) ([]bd.Bead, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return byIDs(ctx, tx, ids)
}

func byIDs(ctx context.Context, tx *sql.Tx, ids []string) ([]bd.Bead, error) {
	var order []string
	for chunk := range slices.Chunk(ids, hydrateChunk) {
		got, err := queryIDs(ctx, tx, "SELECT id FROM issues WHERE id IN ("+quoteIDs(chunk)+") AND "+listFilter)
		if err != nil {
			return nil, err
		}
		order = append(order, got...)
	}
	rows, err := hydrate(ctx, tx, order)
	if err != nil {
		return nil, err
	}
	picked := make([]*row, 0, len(order))
	for _, id := range order {
		if x, ok := rows[id]; ok { // a row gone between the steps cannot happen in one snapshot
			picked = append(picked, x)
		}
	}
	sort.Slice(picked, func(i, j int) bool {
		a, b := picked[i], picked[j]
		return listLess(a.Priority, b.Priority, a.Created, b.Created, a.ID, b.ID, true)
	})
	return parseRows(picked)
}

// listLess orders by priority, then created_at (newest first when createdDesc), then id.
func listLess(pa, pb int, ca, cb time.Time, ida, idb string, createdDesc bool) bool {
	if pa != pb {
		return pa < pb
	}
	if !ca.Equal(cb) {
		if createdDesc {
			return ca.After(cb)
		}
		return ca.Before(cb)
	}
	return ida < idb
}

// SlowCycle is the TUI's slow read: the skeleton, the beads its pick chose, and the probe taken
// inside the same snapshot (FR10).
type SlowCycle struct {
	Probe    string
	Skeleton bd.Skeleton
	Beads    []bd.Bead
}

// SlowCycle reads the skeleton in one read-only transaction (the probe first), lets pick choose
// the ids from it (DefaultIDs plus what the caller wants by id), and hydrates them in the same
// snapshot: bd sql plus bd list --all --id as one direct read.
func (r *Reads) SlowCycle(ctx context.Context, pick func(bd.Skeleton) []string) (SlowCycle, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SlowCycle{}, err
	}
	defer tx.Rollback()
	probe, err := Probe(ctx, tx)
	if err != nil {
		return SlowCycle{}, err
	}
	sk, err := skeleton(ctx, tx)
	if err != nil {
		return SlowCycle{}, err
	}
	beads, err := byIDs(ctx, tx, pick(sk))
	if err != nil {
		return SlowCycle{}, err
	}
	return SlowCycle{Probe: probe, Skeleton: sk, Beads: beads}, tx.Commit()
}

// skeleton is bd.SkeletonSQL run directly: its eight text columns through bd's own parse.
func skeleton(ctx context.Context, tx *sql.Tx) (bd.Skeleton, error) {
	rs, err := tx.QueryContext(ctx, bd.SkeletonSQL)
	if err != nil {
		return bd.Skeleton{}, err
	}
	defer rs.Close()
	var rows [][]string
	for rs.Next() {
		cols := make([]sql.NullString, 8)
		ptrs := make([]any, 8)
		for i := range cols {
			ptrs[i] = &cols[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return bd.Skeleton{}, err
		}
		row := make([]string, 8)
		for i, c := range cols {
			row[i] = c.String
		}
		rows = append(rows, row)
	}
	return bd.ParseSkeleton(rows), rs.Err()
}

var idEscaper = strings.NewReplacer(`\`, `\\`, `'`, `''`)

func quoteIDs(ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = "'" + idEscaper.Replace(id) + "'"
	}
	return strings.Join(quoted, ",")
}

func queryIDs(ctx context.Context, tx *sql.Tx, q string) ([]string, error) {
	rs, err := tx.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var ids []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rs.Err()
}

// row is one hydrated issue in the JSON shape bd list emits (the keys parseBeadRows reads).
type row struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Design      string          `json:"design"`
	Acceptance  string          `json:"acceptance_criteria"`
	Notes       string          `json:"notes"`
	Status      string          `json:"status"`
	Priority    int             `json:"priority"`
	IssueType   string          `json:"issue_type"`
	Assignee    string          `json:"assignee"`
	Created     time.Time       `json:"created_at"`
	CreatedBy   string          `json:"created_by"`
	Updated     time.Time       `json:"updated_at"`
	Started     time.Time       `json:"started_at,omitzero"`
	Closed      time.Time       `json:"closed_at,omitzero"`
	ExternalRef string          `json:"external_ref"`
	CloseReason string          `json:"close_reason"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	Labels      []string        `json:"labels,omitempty"`
	Comments    int             `json:"comment_count"`
	Parent      string          `json:"parent,omitempty"`
	Deps        json.RawMessage `json:"dependencies,omitempty"`
}

func hydrate(ctx context.Context, tx *sql.Tx, ids []string) (map[string]*row, error) {
	out := make(map[string]*row, len(ids))
	for chunk := range slices.Chunk(ids, hydrateChunk) {
		rs, err := tx.QueryContext(ctx, strings.ReplaceAll(hydrateSQL, "{IDS}", quoteIDs(chunk)))
		if err != nil {
			return nil, err
		}
		err = func() error {
			defer rs.Close()
			for rs.Next() {
				x, err := scanRow(rs)
				if err != nil {
					return err
				}
				out[x.ID] = x
			}
			return rs.Err()
		}()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanRow(rs *sql.Rows) (*row, error) {
	var (
		x                                                          row
		desc, design, acc, notes, assignee, createdBy, ext, reason sql.NullString
		meta, labels, parent, deps                                 sql.NullString
		created, updated, started, closed                          sql.NullTime
	)
	if err := rs.Scan(&x.ID, &x.Title, &desc, &design, &acc, &notes, &x.Status, &x.Priority, &x.IssueType, &assignee,
		&created, &createdBy, &updated, &started, &closed, &ext, &reason, &meta, &labels, &x.Comments, &parent, &deps); err != nil {
		return nil, err
	}
	x.Description, x.Design, x.Acceptance, x.Notes = desc.String, design.String, acc.String, notes.String
	x.Assignee, x.CreatedBy, x.ExternalRef, x.CloseReason = assignee.String, createdBy.String, ext.String, reason.String
	x.Created, x.Updated, x.Started, x.Closed = created.Time, updated.Time, started.Time, closed.Time
	x.Parent = parent.String
	if m := strings.TrimSpace(meta.String); m != "" && m != "{}" {
		x.Metadata = json.RawMessage(m)
	}
	if labels.Valid {
		if err := json.Unmarshal([]byte(labels.String), &x.Labels); err != nil {
			return nil, fmt.Errorf("%s labels: %w", x.ID, err)
		}
		slices.Sort(x.Labels)
	}
	if deps.Valid {
		x.Deps = json.RawMessage(deps.String)
	}
	return &x, nil
}

// assemble puts the hydrated rows in step 1's order.
func assemble(order []string, rows map[string]*row) ([]bd.Bead, error) {
	picked := make([]*row, 0, len(order))
	for _, id := range order {
		if x, ok := rows[id]; ok { // a row gone between the steps cannot happen in one snapshot
			picked = append(picked, x)
		}
	}
	return parseRows(picked)
}

func parseRows(rows []*row) ([]bd.Bead, error) {
	if len(rows) == 0 {
		return []bd.Bead{}, nil
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	return bd.ParseListJSON(raw)
}
