package bd

import (
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
	"time"

	"jayulabs.org/mugicrew/contract"
)

// Skeleton is the whole graph's shape with no prose: every edge, and every bead's id, kind,
// status, type, created time, closed time and close reason (ADR 0442 (mugicrew-tui-s-five-sql-
// reads…) §1). It carries no title and no body. DefaultIDs, ListSubtree, LoadLineage, Kinds and
// Spine are pure Go walks over it, so the bdtest fake runs the walk real bd does.
type Skeleton struct {
	Beads []SkeletonBead
	Edges []SkeletonEdge
}

// SkeletonBead is one bead of the skeleton.
type SkeletonBead struct {
	ID          string
	Kind        contract.Kind // "" when the bead has no kind: label
	Status      string
	Type        string // bd issue_type: task, epic, event
	Created     time.Time
	Closed      time.Time // zero while open
	CloseReason string
}

// SkeletonEdge is one dependency: From depends on To, via Type.
type SkeletonEdge struct{ From, To, Type string }

// skeletonSQL is the one flat read behind Core.Skeleton: every edge (tagged 'e': issue_id,
// depends_on_issue_id, type), then every bead (tagged 'b': id, its first kind: label, status,
// issue_type, created_at, closed_at, close_reason). Eight columns each, no recursive CTE (Dolt
// fails them). It reads bd's internal tables, so column names are the table names.
const skeletonSQL = "SELECT 'e' AS t, issue_id AS a, depends_on_issue_id AS b, type AS c, '' AS d, '' AS e, '' AS f, '' AS g FROM dependencies WHERE depends_on_issue_id IS NOT NULL " +
	"UNION ALL SELECT 'b', i.id, COALESCE((SELECT MIN(l.label) FROM labels l WHERE l.issue_id = i.id AND l.label LIKE 'kind:%'), ''), i.status, i.issue_type, " +
	"CAST(i.created_at AS CHAR), COALESCE(CAST(i.closed_at AS CHAR), ''), COALESCE(i.close_reason, '') FROM issues i"

// SkeletonSQL is skeletonSQL for a direct read, which scans its eight columns as text and hands
// the rows to ParseSkeleton.
const SkeletonSQL = skeletonSQL

// ParseSkeleton reads SkeletonSQL's rows (no header): the one parse behind bd sql and a direct read.
func ParseSkeleton(rows [][]string) Skeleton { return parseSkeleton(rows) }

func (cli) Skeleton() (Skeleton, error) {
	out, err := run("sql", "--csv", skeletonSQL)
	if err != nil {
		return Skeleton{}, fmt.Errorf("bd: read skeleton: %w", err)
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return Skeleton{}, fmt.Errorf("bd: read skeleton: %w", err)
	}
	return parseSkeleton(rows[min(1, len(rows)):]), nil
}

// parseSkeleton reads skeletonSQL's rows (header already dropped), skipping malformed ones.
func parseSkeleton(rows [][]string) Skeleton {
	var sk Skeleton
	for _, r := range rows {
		if len(r) < 8 {
			continue
		}
		switch r[0] {
		case "e":
			sk.Edges = append(sk.Edges, SkeletonEdge{From: r[1], To: r[2], Type: r[3]})
		case "b":
			sk.Beads = append(sk.Beads, SkeletonBead{ID: r[1], Kind: contract.Kind(strings.TrimPrefix(r[2], "kind:")), Status: r[3], Type: r[4],
				Created: parseSQLTime(r[5]), Closed: parseSQLTime(r[6]), CloseReason: r[7]})
		}
	}
	return sk
}

// parseSQLTime reads a Dolt datetime (UTC) as bd sql prints it; "" and NULL are the zero time.
func parseSQLTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

// sqlTimeText is a time as bd sql prints it, the form Lineage compares created times in.
func sqlTimeText(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }

// beadMap indexes the skeleton's beads by id.
func (sk Skeleton) beadMap() map[string]SkeletonBead {
	m := make(map[string]SkeletonBead, len(sk.Beads))
	for _, b := range sk.Beads {
		m[b.ID] = b
	}
	return m
}

// defaultWindow is how long a finished Chart or landed Landing stays in the default set.
const defaultWindow = 24 * time.Hour

// now is the process clock the default set's windows read; a var so a test can pin it.
var now = time.Now

// DefaultIDs is the ids of the default set (ADR 0232): the first of the slow tier's two bd
// calls, ListByID the second. It is every arm of the TUI's default load over one skeleton:
//   - every non-closed bead (any status but closed, so bd's pinned and hooked still load);
//   - the children of an open Chart, Checkpoint or Initiative, of a closed Initiative, and of
//     a closed non-event Chart finished within 24 h; those closed Initiatives and Charts too;
//   - the Specs and other beads caused-by such a recent Chart;
//   - a Landing closed "landed: …" within 24 h, and its closed parent Checkpoint;
//   - the closed parent of an open MR Watch, and the closed target of an open Remnant's
//     related edge;
//   - a respin's lineage: the closed caused-by Remnant of an open Checkpoint, its related
//     landed Checkpoint and that one's caused-by Spec; of an open Chart, the Remnant's parent
//     landed Chart and that one's caused-by Signal.
//
// The 24-hour windows read the process clock, not Dolt's; a closed bead with no close time
// is outside them.
func DefaultIDs() ([]string, error) {
	sk, err := core.Skeleton()
	if err != nil {
		return nil, err
	}
	return defaultIDsOf(sk, now()), nil
}

// DefaultIDsAt is the default set's ids over sk with the 24 h windows read at the given
// instant: the TUI's age-out runs it over its last skeleton on its own clock (ADR 0497).
func DefaultIDsAt(sk Skeleton, at time.Time) []string { return defaultIDsOf(sk, at) }

func defaultIDsOf(sk Skeleton, at time.Time) []string {
	by := sk.beadMap()
	cutoff := at.Add(-defaultWindow)
	closed := func(b SkeletonBead) bool { return b.Status == "closed" }
	within := func(b SkeletonBead) bool { return !b.Closed.Before(cutoff) }
	// recentChart: a closed non-event Chart inside the window.
	recentChart := func(b SkeletonBead) bool {
		return closed(b) && b.Kind == contract.KindChart && b.Type != "event" && within(b)
	}
	landed := func(b SkeletonBead) bool {
		return closed(b) && b.Kind == contract.KindLanding && strings.HasPrefix(b.CloseReason, "landed: ") && within(b)
	}
	set := map[string]bool{}
	add := func(id string) {
		if _, ok := by[id]; ok {
			set[id] = true
		}
	}
	for _, b := range sk.Beads {
		if !closed(b) {
			add(b.ID)
		}
		if (b.Kind == contract.KindInitiative && closed(b)) || recentChart(b) || landed(b) {
			add(b.ID)
		}
	}
	// from lists the typ edge targets of id.
	from := func(id, typ string) (out []string) {
		for _, e := range sk.Edges {
			if e.From == id && e.Type == typ {
				out = append(out, e.To)
			}
		}
		return
	}
	for _, e := range sk.Edges {
		c, cok := by[e.From]
		p, pok := by[e.To]
		if !cok || !pok {
			continue
		}
		switch e.Type {
		case "parent-child":
			switch {
			case !closed(p) && (p.Kind == contract.KindChart || p.Kind == contract.KindCheckpoint || p.Kind == contract.KindInitiative),
				closed(p) && p.Kind == contract.KindInitiative,
				recentChart(p):
				add(c.ID)
			}
			if landed(c) && p.Kind == contract.KindCheckpoint && closed(p) {
				add(p.ID)
			}
			if c.Kind == contract.KindMRWatch && !closed(c) && closed(p) {
				add(p.ID)
			}
		case "caused-by":
			if recentChart(p) {
				add(c.ID)
			}
			if !closed(c) && closed(p) && p.Kind == contract.KindRemnant && (c.Kind == contract.KindCheckpoint || c.Kind == contract.KindChart) {
				add(p.ID) // the respin's closed Remnant
			}
			if !closed(c) && p.Kind == contract.KindRemnant {
				switch c.Kind {
				case contract.KindCheckpoint: // the Remnant's related landed Checkpoint, and that one's cause
					for _, t := range from(p.ID, "related") {
						add(t)
						for _, s := range from(t, "caused-by") {
							add(s)
						}
					}
				case contract.KindChart: // the Remnant's parent landed Chart, and that one's cause
					for _, t := range from(p.ID, "parent-child") {
						add(t)
						for _, s := range from(t, "caused-by") {
							add(s)
						}
					}
				}
			}
		case "related":
			if c.Kind == contract.KindRemnant && !closed(c) && closed(p) {
				add(p.ID)
			}
		}
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Kinds maps every bead id to its kind, read from the skeleton: a bead with no kind: label is absent.
func Kinds() (map[string]contract.Kind, error) {
	sk, err := core.Skeleton()
	if err != nil {
		return nil, fmt.Errorf("bd: read kinds: %w", err)
	}
	ks := make(map[string]contract.Kind, len(sk.Beads))
	for _, b := range sk.Beads {
		if b.Kind != "" {
			ks[b.ID] = b.Kind
		}
	}
	return ks, nil
}

// LoadLineage reads the lineage from the skeleton.
func LoadLineage() (*Lineage, error) {
	sk, err := core.Skeleton()
	if err != nil {
		return nil, fmt.Errorf("bd: read lineage: %w", err)
	}
	return NewLineage(lineageRows(sk)), nil
}

// lineageRows are NewLineage's rows for the skeleton: the five edge types Subtree and Spine walk,
// then each bead's kind label and created time.
func lineageRows(sk Skeleton) [][]string {
	rows := make([][]string, 0, len(sk.Edges)+len(sk.Beads))
	for _, e := range sk.Edges {
		switch e.Type {
		case "parent-child", "caused-by", "supersedes", "related", "blocks":
			rows = append(rows, []string{"e", e.From, e.To, e.Type})
		}
	}
	for _, b := range sk.Beads {
		rows = append(rows, []string{"b", b.ID, b.kindLabel(), sqlTimeText(b.Created)})
	}
	return rows
}

// spineRows are spineOf's rows for target: every spine-candidate edge with both ends' status and
// kind, plus target's own 'self' row (its status when it has no edge).
func spineRows(sk Skeleton, target string) []spineRow {
	by := sk.beadMap()
	label := SkeletonBead.kindLabel
	var rows []spineRow
	for _, e := range sk.Edges {
		switch e.Type {
		case "caused-by", "parent-child", "related", "discovered-from":
		default:
			continue
		}
		a, aok := by[e.From]
		b, bok := by[e.To]
		if aok && bok {
			rows = append(rows, spineRow{e.From, e.To, e.Type, a.Status, b.Status, label(a), label(b)})
		}
	}
	if t, ok := by[target]; ok {
		rows = append(rows, spineRow{target, target, "self", t.Status, t.Status, label(t), label(t)})
	}
	return rows
}

// subtreeRows are buildSubtree's rows for id: R = coalesce(grandparent, parent, id) over
// parent-child edges, then R with its issue_type, its children and its grandchildren (second
// column ”). No rows when R is not in the graph.
func subtreeRows(sk Skeleton, id string) [][]string {
	by := sk.beadMap()
	parent := map[string]string{}
	kids := map[string][]string{}
	for _, e := range sk.Edges {
		if e.Type == "parent-child" {
			parent[e.From] = e.To
			kids[e.To] = append(kids[e.To], e.From)
		}
	}
	root := id
	if p := parent[id]; p != "" {
		root = p
		if g := parent[p]; g != "" {
			root = g
		}
	}
	r, ok := by[root]
	if !ok {
		return nil
	}
	rows := [][]string{{root, r.Type}}
	for _, k := range kids[root] {
		rows = append(rows, []string{k, ""})
	}
	for _, k := range kids[root] {
		for _, g := range kids[k] {
			rows = append(rows, []string{g, ""})
		}
	}
	return rows
}

// kindLabel is b's 'kind:<kind>' label, empty when it has no kind.
func (b SkeletonBead) kindLabel() string {
	if b.Kind == "" {
		return ""
	}
	return "kind:" + string(b.Kind)
}

// SQLRows runs q through bd sql and returns its data rows, the header dropped: a read-only
// query over the Graph's tables, for a mugicrew-owned table bd has no verb for.
func SQLRows(q string) ([][]string, error) {
	out, err := run("sql", "--csv", q)
	if err != nil {
		return nil, fmt.Errorf("bd: sql: %w", err)
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("bd: sql: %w", err)
	}
	return rows[min(1, len(rows)):], nil
}

// ParseSQLTime reads a Dolt datetime (UTC) as bd sql prints it, fractional seconds
// included; "" and NULL are the zero time.
func ParseSQLTime(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}
