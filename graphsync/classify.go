package graphsync

import (
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/eventlog"
)

// Conflict kinds: sync.failed's kind for a conflict (ADR 0446 §7, ADR 0468 §3).
const (
	KindEdit      = "edit"
	KindCollision = "collision"
	KindSchema    = "schema"
	KindTable     = "table" // rows of a table no bead keys (bd's config), edited on both Devices
)

// Flags the conflict query puts on a row.
const (
	flagEdit      = "edit"
	flagCollision = "collision"
	flagSame      = "same" // a dependency added identically on both sides
	flagSchema    = "schema"
	flagTable     = "table" // a conflict in a table outside the bead tables; the row's bead is the table
)

// crow is one row of the rolled-back merge's conflict tables, reduced to its table,
// its bead (the table's bead column) and the shape the query saw.
type crow struct{ Table, Bead, Flag string }

// verdict is what the conflict rows of one merge mean (Spec D3).
type verdict struct {
	Transient  bool     // only child_counters conflicted, or nothing could be read
	Settle     bool     // only identical dependency rows conflicted: keep ours, no hold
	Kind       string   // KindSchema, then KindCollision, then KindEdit, then KindTable
	Collisions int      // how many of Beads are ids minted on both sides
	Beads      []string // sorted, unique; the settled dependency rows are not listed
	Tables     []string // sorted, unique; tables no bead keys that conflicted, never counted as beads
}

// classify decides what the conflict rows are. A conflict in child_counters alone is
// transient (the next sync takes the remote's counters first). Rows that are the same
// dependency added on both sides settle by keeping ours. Anything else holds: a
// schema row (schema_migrations, dolt_schema_conflicts) is schema, an issues row added
// on both sides with no base is a collision, and the rest are edits keyed by bead.
func classify(rows []crow) verdict {
	var v verdict
	var counters, same, real int
	set, coll, tables := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		switch {
		case r.Flag == flagSame:
			same++
			continue
		case r.Flag == flagTable:
			real++
			tables[r.Bead] = true
			continue
		case r.Table == "child_counters":
			counters++
		default:
			real++
		}
		kind := KindEdit
		switch {
		case r.Flag == flagSchema || r.Table == "schema_migrations" || r.Table == "dolt_schema_conflicts":
			kind = KindSchema
		case r.Flag == flagCollision && r.Table == "issues":
			kind = KindCollision
		}
		if r.Table == "child_counters" {
			set[r.Bead] = true
			continue
		}
		if kind == KindSchema {
			v.Kind = KindSchema
			if r.Bead != "" {
				set[r.Bead] = true
			}
			continue
		}
		if kind == KindCollision {
			coll[r.Bead] = true
		}
		if v.Kind != KindSchema && (v.Kind == "" || kind == KindCollision) {
			v.Kind = kind
		}
		set[r.Bead] = true
	}
	switch {
	case real == 0 && same > 0 && counters == 0:
		v.Settle = true
		return v
	case real == 0:
		return verdict{Transient: true}
	}
	for b := range set {
		v.Beads = append(v.Beads, b)
	}
	slices.Sort(v.Beads)
	for t := range tables {
		v.Tables = append(v.Tables, t)
	}
	slices.Sort(v.Tables)
	if v.Kind == "" {
		v.Kind = KindTable
	}
	v.Collisions = len(coll)
	return v
}

// conflictQuery is the one SELECT that reads every conflict table of a merge left
// open, one row per conflict: table, bead and shape. A dependency is "the same" when
// both sides added it (no base) with one type; its key already fixes bead and target.
// Fixed at init (it reads beadTableList()), not a seam.
var conflictQuery = `SELECT 'issues' AS tbl, coalesce(our_id, their_id, base_id) AS bead,
  IF(base_id IS NULL AND our_diff_type = 'added' AND their_diff_type = 'added', 'collision', 'edit') AS flag
  FROM dolt_conflicts_issues
UNION ALL SELECT 'dependencies', coalesce(our_issue_id, their_issue_id, base_issue_id),
  IF(` + sameDep + `, 'same', 'edit') FROM dolt_conflicts_dependencies
UNION ALL SELECT 'labels', coalesce(our_issue_id, their_issue_id, base_issue_id), 'edit' FROM dolt_conflicts_labels
UNION ALL SELECT 'comments', coalesce(our_issue_id, their_issue_id, base_issue_id), 'edit' FROM dolt_conflicts_comments
UNION ALL SELECT 'child_counters', coalesce(our_parent_id, their_parent_id, base_parent_id), 'edit' FROM dolt_conflicts_child_counters
UNION ALL SELECT 'schema_migrations', '', 'schema' FROM dolt_conflicts_schema_migrations
UNION ALL SELECT 'dolt_schema_conflicts', table_name, 'schema' FROM dolt_schema_conflicts
UNION ALL SELECT 'other', c.` + "`table`" + `, 'table' FROM dolt_conflicts c WHERE c.` + "`table`" + ` NOT IN
  (` + beadTableList("schema_migrations") + `)`

const sameDep = `base_issue_id IS NULL AND our_diff_type = 'added' AND their_diff_type = 'added' AND our_type <=> their_type`

// listBatch is the merge re-run with autocommit off, the conflict tables read, and the
// merge rolled back (ADR 0454 §4): the set never touches the working set.
// Fixed at init, not a seam.
var listBatch = `SET autocommit = 0;
CALL DOLT_MERGE('` + remoteMain + `');
` + conflictQuery + `;
ROLLBACK`

// settleBatch merges again with autocommit off, drops the identical dependency
// conflicts (ours stays), and commits. DOLT_COMMIT refuses while any conflict is left,
// so a conflict of another kind rolls the whole transaction back.
const settleBatch = `SET autocommit = 0;
CALL DOLT_MERGE('` + remoteMain + `');
DELETE FROM dolt_conflicts_dependencies WHERE ` + sameDep + `;
CALL DOLT_COMMIT('-A', '-m', 'sync: merge, keeping ours for identical dependencies');
SET autocommit = 1`

// parseConflicts reads the conflict query's rows out of listBatch's output, which
// also carries the merge's own status row ahead of them.
func parseConflicts(out string) ([]crow, error) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("sync: unreadable conflict list: %w", err)
	}
	var rows []crow
	in := false
	for _, rec := range recs {
		if len(rec) == 3 && rec[0] == "tbl" && rec[1] == "bead" && rec[2] == "flag" {
			in = true
			continue
		}
		if in && len(rec) == 3 {
			rows = append(rows, crow{rec[0], rec[1], rec[2]})
		}
	}
	return rows, nil
}

// isSchemaErr reports a merge refused over the schema itself: such a merge never
// reaches the conflict tables (ADR 0468 §3).
func isSchemaErr(err error) bool {
	s := strings.ToLower(err.Error())
	for _, m := range []string{"non-nullable", "no default", "primary key sets differ", "different primary keys",
		"differing primary key", "schema conflict", "can't be automatically merged", "added in 2 commits can't be merged"} {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// isSkew reports one of bd's two refusals after a pull (ADR 0468 §1).
func isSkew(err error) bool { return eventlog.IsSkewText(err.Error()) }

// conflictInfo is what a failed merge turned out to be.
type conflictInfo struct {
	Kind       string
	Beads      []string // bead ids; for KindTable the names of the tables
	Collisions int
}

// meetConflict classifies a merge that failed with mergeErr. settled is true when the
// conflict was only identical dependencies and the merge was committed keeping ours.
// A nil info with a non-nil error is a transient failure; a non-nil info is a conflict.
func meetConflict(beadsDir string, mergeErr error) (settled bool, info *conflictInfo, err error) {
	if isSchemaErr(mergeErr) {
		return false, &conflictInfo{Kind: KindSchema}, nil
	}
	if !isConflict(mergeErr) {
		return false, nil, mergeErr
	}
	out, err := backup.SQL(beadsDir, listBatch)
	if err != nil {
		if isSchemaErr(err) {
			return false, &conflictInfo{Kind: KindSchema}, nil
		}
		return false, nil, err
	}
	rows, err := parseConflicts(out)
	if err != nil {
		return false, nil, err
	}
	v := classify(rows)
	switch {
	case v.Settle:
		if _, err := backup.SQL(beadsDir, settleBatch); err != nil {
			return false, nil, fmt.Errorf("sync: settling identical dependencies: %w", err)
		}
		return true, nil, nil
	case v.Transient:
		return false, nil, errors.New("sync: only child counters conflicted; the next sync takes the remote's first")
	}
	if v.Kind == KindTable {
		return false, &conflictInfo{Kind: v.Kind, Beads: v.Tables}, nil
	}
	return false, &conflictInfo{Kind: v.Kind, Beads: v.Beads, Collisions: v.Collisions}, nil
}
