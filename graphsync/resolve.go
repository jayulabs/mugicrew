package graphsync

import (
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/eventlog"
)

// Listing is what a rolled-back merge says the two Devices conflict on (Spec
// mc-wuaek.10 D5, ADR 0454 §4): edits, collisions and schema conflicts, each its own kind.
type Listing struct {
	Edits      []Edit
	Collisions []Collision
	Schema     []SchemaConflict
	Other      []string // tables with a conflict that no bead column keys
	rows       []crow
}

// Edit is one bead edited on both Devices: the rows that differ, per table.
type Edit struct {
	Bead string
	Rows []RowEdit
}

// RowEdit is one conflicting row of Table, with what each side did to it.
type RowEdit struct {
	Table, Ours, Theirs string // Ours and Theirs: added, modified or removed
	Fields              []Field
}

// Field is one column that differs, as the merge base, this Device and the other had it.
type Field struct{ Name, Base, Ours, Theirs string }

// Collision is a child id minted on both Devices. A collided container is listed once,
// by its top id, with the count of collided beads under it.
type Collision struct {
	Top                    string
	OursTitle, TheirsTitle string
	Under                  int
}

// SchemaConflict is a table whose definition the two Devices changed apart; Table is
// empty when the merge refused over the schema before any conflict row existed.
type SchemaConflict struct{ Table, Ours, Theirs, Note string }

// Empty reports that nothing is listed.
func (l *Listing) Empty() bool {
	return len(l.Edits) == 0 && len(l.Collisions) == 0 && len(l.Schema) == 0 && len(l.Other) == 0
}

// EditBeads is the ids of the edited beads, sorted.
func (l *Listing) EditBeads() []string {
	ids := make([]string, len(l.Edits))
	for i, e := range l.Edits {
		ids[i] = e.Bead
	}
	return ids
}

// ResolveRefused is a resolve the verb declined before it wrote anything.
type ResolveRefused struct{ Msg string }

func (r *ResolveRefused) Error() string { return r.Msg }

// Picks is which side's whole row each conflicted bead keeps.
type Picks struct {
	Ours, Theirs       []string
	AllOurs, AllTheirs bool
}

// bead-keyed tables of the merge and the column that holds the bead.
var beadTables = []struct{ Table, Key string }{
	{"issues", "id"}, {"dependencies", "issue_id"}, {"labels", "issue_id"},
	{"comments", "issue_id"}, {"child_counters", "parent_id"},
}

// beadTableList is the bead-keyed tables as a quoted SQL list, plus extra names.
func beadTableList(extra ...string) string {
	var q []string
	for _, t := range beadTables {
		q = append(q, backup.Quote(t.Table))
	}
	for _, e := range extra {
		q = append(q, backup.Quote(e))
	}
	return strings.Join(q, ", ")
}

// hidden fields differ on every edit and mean nothing to a pick.
var hidden = map[string]bool{"updated_at": true, "row_lock": true}

const marker = "conflict_table"

// detailBatch is listBatch with each conflict table read whole: the merge re-run with
// autocommit off, the rows read, the merge rolled back.
func detailBatch() string {
	var b strings.Builder
	b.WriteString("SET autocommit = 0;\nCALL DOLT_MERGE('" + remoteMain + "');\n")
	for _, t := range beadTables {
		fmt.Fprintf(&b, "SELECT '%s' AS %s, c.* FROM dolt_conflicts_%s c;\n", t.Table, marker, t.Table)
	}
	b.WriteString("SELECT 'schema_migrations' AS " + marker + ", c.* FROM dolt_conflicts_schema_migrations c;\n")
	b.WriteString("SELECT 'dolt_schema_conflicts' AS " + marker + ", table_name, our_schema, their_schema FROM dolt_schema_conflicts;\n")
	b.WriteString("SELECT 'other' AS " + marker + ", c.`table` AS table_name FROM dolt_conflicts c WHERE c.`table` NOT IN (" +
		beadTableList("schema_migrations") + ");\n")
	b.WriteString("ROLLBACK")
	return b.String()
}

// parseBlocks reads detailBatch's output into its rows per table, each a column-name
// map. Every block starts with a header whose first column is the marker.
func parseBlocks(out string) (map[string][]map[string]string, error) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("sync: unreadable conflict list: %w", err)
	}
	blocks := map[string][]map[string]string{}
	var head []string
	for _, rec := range recs {
		if len(rec) > 0 && rec[0] == marker {
			head = rec
			continue
		}
		if head == nil || len(rec) != len(head) {
			continue
		}
		row := make(map[string]string, len(rec))
		for i, h := range head {
			row[h] = rec[i]
		}
		blocks[rec[0]] = append(blocks[rec[0]], row)
	}
	return blocks, nil
}

// buildListing turns the conflict rows into the listing, classifying with the same
// rules the sync used when it recorded the hold.
func buildListing(blocks map[string][]map[string]string) *Listing {
	l := &Listing{}
	keyOf := map[string]string{}
	for _, t := range beadTables {
		keyOf[t.Table] = t.Key
	}
	type detail struct {
		row  map[string]string
		flag string
	}
	byBead := map[string][]struct {
		table string
		d     detail
	}{}
	titles := map[string][2]string{}
	for _, t := range beadTables {
		for _, row := range blocks[t.Table] {
			bead := first(row["our_"+t.Key], row["their_"+t.Key], row["base_"+t.Key])
			flag := flagEdit
			added := row["base_"+t.Key] == "" && row["our_diff_type"] == "added" && row["their_diff_type"] == "added"
			switch {
			case t.Table == "issues" && added:
				flag = flagCollision
				titles[bead] = [2]string{row["our_title"], row["their_title"]}
			case t.Table == "dependencies" && added && row["our_type"] == row["their_type"]:
				flag = flagSame
			}
			l.rows = append(l.rows, crow{t.Table, bead, flag})
			byBead[bead] = append(byBead[bead], struct {
				table string
				d     detail
			}{t.Table, detail{row, flag}})
		}
	}
	for _, row := range blocks["schema_migrations"] {
		l.rows = append(l.rows, crow{"schema_migrations", "", flagSchema})
		l.Schema = append(l.Schema, SchemaConflict{Table: "schema_migrations",
			Ours: sideOf(row, "our_"), Theirs: sideOf(row, "their_")})
	}
	for _, row := range blocks["dolt_schema_conflicts"] {
		l.rows = append(l.rows, crow{"dolt_schema_conflicts", row["table_name"], flagSchema})
		l.Schema = append(l.Schema, SchemaConflict{Table: row["table_name"], Ours: row["our_schema"], Theirs: row["their_schema"]})
	}
	for _, row := range blocks["other"] {
		l.rows = append(l.rows, crow{row["table_name"], row["table_name"], flagTable})
		l.Other = append(l.Other, row["table_name"])
	}
	v := classify(l.rows)
	if v.Kind == KindSchema {
		return l // a schema fork holds alone: its beads cannot be picked
	}
	var colls []string
	for _, b := range v.Beads {
		for _, x := range byBead[b] {
			if x.d.flag == flagCollision {
				colls = append(colls, b)
				break
			}
		}
	}
	for _, c := range colls {
		top := true
		under := 0
		for _, o := range colls {
			if strings.HasPrefix(c, o+".") {
				top = false
			}
			if strings.HasPrefix(o, c+".") {
				under++
			}
		}
		if top {
			l.Collisions = append(l.Collisions, Collision{Top: c, OursTitle: titles[c][0], TheirsTitle: titles[c][1], Under: under})
		}
	}
	for _, b := range v.Beads {
		if slices.Contains(colls, b) {
			continue
		}
		e := Edit{Bead: b}
		for _, t := range beadTables {
			for _, x := range byBead[b] {
				if x.table != t.Table || x.d.flag == flagSame {
					continue
				}
				e.Rows = append(e.Rows, rowEdit(t.Table, x.d.row))
			}
		}
		l.Edits = append(l.Edits, e)
	}
	return l
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// sideOf is a conflict row's one side as name=value pairs.
func sideOf(row map[string]string, prefix string) string {
	var kv []string
	for k, v := range row {
		if n, ok := strings.CutPrefix(k, prefix); ok && n != "diff_type" && v != "" {
			kv = append(kv, n+"="+v)
		}
	}
	sort.Strings(kv)
	return strings.Join(kv, " ")
}

// rowEdit lists the columns of a conflict row on which the three sides do not agree.
func rowEdit(table string, row map[string]string) RowEdit {
	re := RowEdit{Table: table, Ours: row["our_diff_type"], Theirs: row["their_diff_type"]}
	var names []string
	for k := range row {
		if n, ok := strings.CutPrefix(k, "base_"); ok && !hidden[n] {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		f := Field{n, row["base_"+n], row["our_"+n], row["their_"+n]}
		if f.Base != f.Ours || f.Base != f.Theirs {
			re.Fields = append(re.Fields, f)
		}
	}
	return re
}

// String is the listing as `mugicrew sync --conflicts` prints it.
func (l *Listing) String() string {
	if l.Empty() {
		return "no conflict: the merge with the sync remote is clean\n"
	}
	var b strings.Builder
	if len(l.Edits) > 0 {
		fmt.Fprintf(&b, "beads edited on both Devices (%d):\n", len(l.Edits))
		for _, e := range l.Edits {
			fmt.Fprintf(&b, "  %s\n", e.Bead)
			for _, r := range e.Rows {
				fmt.Fprintf(&b, "    %s (ours %s, theirs %s)\n", r.Table, r.Ours, r.Theirs)
				for _, f := range r.Fields {
					fmt.Fprintf(&b, "      %s: base %q, ours %q, theirs %q\n", f.Name, f.Base, f.Ours, f.Theirs)
				}
			}
		}
	}
	if len(l.Collisions) > 0 {
		fmt.Fprintf(&b, "ids minted on both Devices (%d); recover with mugicrew sync --rename <id>:\n", len(l.Collisions))
		for _, c := range l.Collisions {
			fmt.Fprintf(&b, "  %s: ours %q, theirs %q", c.Top, c.OursTitle, c.TheirsTitle)
			if c.Under > 0 {
				fmt.Fprintf(&b, " (%d beads under it)", c.Under)
			}
			b.WriteString("\n")
		}
	}
	if len(l.Schema) > 0 {
		b.WriteString("schema conflicts; recover by re-cloning (install.md's re-clone recovery):\n")
		for _, s := range l.Schema {
			switch {
			case s.Table == "":
				fmt.Fprintf(&b, "  the merge refused over the schema: %s\n", s.Note)
			default:
				fmt.Fprintf(&b, "  %s\n    ours:   %s\n    theirs: %s\n", s.Table, s.Ours, s.Theirs)
			}
		}
	}
	for _, t := range l.Other {
		fmt.Fprintf(&b, "rows of %s edited on two Devices; no bead keys that table, so a pick cannot settle them: resolve by hand (install.md's resolve SQL)\n", t)
	}
	return b.String()
}

// listConflicts commits the working set, takes the remote's counters, and reads the
// conflict of the merge with the remote's main from a rolled-back merge. Two histories
// where one holds the other cannot conflict, so they are never merged here.
func listConflicts(beadsDir string) (*Listing, error) {
	if _, err := backup.SQL(beadsDir, prepareBatch); err != nil {
		return nil, err
	}
	ahead, err := count(beadsDir, remoteMain+"..main")
	if err != nil {
		return nil, err
	}
	behind, err := count(beadsDir, "main.."+remoteMain)
	if err != nil {
		return nil, err
	}
	if ahead == 0 || behind == 0 {
		return &Listing{}, nil
	}
	out, err := backup.SQL(beadsDir, detailBatch())
	if err != nil {
		if isSchemaErr(err) {
			return &Listing{Schema: []SchemaConflict{{Note: err.Error()}}}, nil
		}
		return nil, err
	}
	blocks, err := parseBlocks(out)
	if err != nil {
		return nil, err
	}
	return buildListing(blocks), nil
}

// List is the conflict of this Device's graph with the sync remote, read from a
// rolled-back merge. It takes the sync lock and runs the relay's inbound leg, and
// records no event: a hold never lifts or moves by looking.
func List(beadsDir string) (*Listing, error) {
	s, out, err := open(beadsDir, eventlog.SyncCLI, false)
	if s == nil {
		if out == Held {
			return nil, errors.New("sync: another sync is running; try again")
		}
		return nil, err
	}
	defer s.lock.Close()
	l, err := listConflicts(beadsDir)
	if err != nil {
		return nil, errors.New(backup.Scrub(err.Error(), s.creds.Password))
	}
	return l, nil
}

// plan checks p against the listing and returns the sides, or refuses (nothing has
// been written yet): a collision or a schema conflict listed, a bead unnamed or named
// on both sides, a name that is not in conflict.
func plan(l *Listing, p Picks) (ours, theirs []string, err error) {
	if len(l.Collisions) > 0 {
		var ids []string
		for _, c := range l.Collisions {
			ids = append(ids, c.Top)
		}
		return nil, nil, &ResolveRefused{"sync: an id was minted on two Devices (" + strings.Join(ids, ", ") +
			"); a pick cannot settle it: recover with mugicrew sync --rename <id>"}
	}
	if len(l.Schema) > 0 {
		return nil, nil, &ResolveRefused{"sync: the two Devices' schemas differ; a pick cannot settle it: follow install.md's re-clone recovery"}
	}
	if len(l.Other) > 0 {
		return nil, nil, &ResolveRefused{"sync: rows of " + strings.Join(l.Other, ", ") + " were edited on two Devices; a pick cannot settle them: " +
			"resolve them by hand with install.md's resolve SQL for that table, then run mugicrew sync"}
	}
	all := l.EditBeads()
	if p.AllOurs {
		return all, nil, nil
	}
	if p.AllTheirs {
		return nil, all, nil
	}
	var missing, both, stray []string
	for _, b := range all {
		o, t := slices.Contains(p.Ours, b), slices.Contains(p.Theirs, b)
		switch {
		case o && t:
			both = append(both, b)
		case !o && !t:
			missing = append(missing, b)
		}
	}
	for _, b := range append(slices.Clone(p.Ours), p.Theirs...) {
		if !slices.Contains(all, b) && !slices.Contains(stray, b) {
			stray = append(stray, b)
		}
	}
	var msg []string
	if len(missing) > 0 {
		msg = append(msg, "not named on either side: "+strings.Join(missing, ", "))
	}
	if len(both) > 0 {
		msg = append(msg, "named on both sides: "+strings.Join(both, ", "))
	}
	if len(stray) > 0 {
		msg = append(msg, "not in conflict: "+strings.Join(stray, ", "))
	}
	if len(msg) > 0 {
		return nil, nil, &ResolveRefused{"sync: every edited bead needs exactly one side (--ours <ids> --theirs <ids>, or --all-ours, --all-theirs); " + strings.Join(msg, "; ")}
	}
	return p.Ours, p.Theirs, nil
}

// tableCols is a bead-keyed table's columns, with its primary key.
type tableCols struct{ Cols, PK []string }

// Fixed at init (it reads beadTableList()), not a seam.
var colsQuery = `select table_name, column_name, column_key from information_schema.columns
where table_schema = database() and table_name in (` + beadTableList() + `)
order by table_name, ordinal_position`

func readCols(beadsDir string) (map[string]tableCols, error) {
	rows, err := backup.Query(beadsDir, colsQuery)
	if err != nil {
		return nil, err
	}
	out := map[string]tableCols{}
	for _, r := range rows {
		if len(r) < 3 {
			return nil, fmt.Errorf("sync: unreadable column row %v", r)
		}
		tc := out[r[0]]
		tc.Cols = append(tc.Cols, r[1])
		if r[2] == "PRI" {
			tc.PK = append(tc.PK, r[1])
		}
		out[r[0]] = tc
	}
	return out, nil
}

func inList(ids []string) string {
	if len(ids) == 0 {
		return "NULL"
	}
	q := make([]string, len(ids))
	for i, id := range ids {
		q[i] = backup.Quote(id)
	}
	return strings.Join(q, ", ")
}

// resolveBatch composes the whole resolve from the listing before any connection is
// made (the SQL route sends one batch per connection): commit, fetch, counters, then
// with autocommit off the merge, a row pick per bead-keyed table and the commit, which
// DOLT_COMMIT refuses while any conflict is left. A REPLACE with foreign-key checks on
// would cascade-delete the bead's labels and dependencies, so checks are off for it
// (ADR 0454 §8); UPDATE ... JOIN on dependencies trips ck_dep_one_target, so REPLACE.
func resolveBatch(cols map[string]tableCols, ours, theirs []string) (string, error) {
	var b strings.Builder
	b.WriteString(prepareBatch + ";\nSET autocommit = 0;\nCALL DOLT_MERGE('" + remoteMain + "');\n")
	// The same dependency on both sides keeps ours, without a pick.
	b.WriteString("DELETE FROM dolt_conflicts_dependencies WHERE " + sameDep + ";\n")
	all := append(slices.Clone(ours), theirs...)
	for _, t := range beadTables {
		tc, ok := cols[t.Table]
		if !ok || len(tc.PK) == 0 {
			return "", fmt.Errorf("sync: cannot read the columns of %s", t.Table)
		}
		bead := fmt.Sprintf("coalesce(c.our_%[1]s, c.their_%[1]s, c.base_%[1]s)", columnInPrefix(t.Key))
		var theirCols, ourCols []string
		for _, c := range tc.Cols {
			ourCols = append(ourCols, ident(c))
			theirCols = append(theirCols, "c.their_"+columnInPrefix(c))
		}
		var pk []string
		for _, c := range tc.PK {
			pk = append(pk, "x."+ident(c)+" = c.our_"+columnInPrefix(c))
		}
		T, C := ident(t.Table), "dolt_conflicts_"+t.Table
		fmt.Fprintf(&b, "SET foreign_key_checks = 0;\nREPLACE INTO %s (%s) SELECT %s FROM %s c WHERE %s IN (%s) AND c.their_diff_type <> 'removed';\nSET foreign_key_checks = 1;\n",
			T, strings.Join(ourCols, ", "), strings.Join(theirCols, ", "), C, bead, inList(theirs))
		fmt.Fprintf(&b, "DELETE x FROM %s x JOIN %s c ON %s WHERE %s IN (%s) AND c.their_diff_type = 'removed';\n",
			T, C, strings.Join(pk, " AND "), bead, inList(theirs))
		fmt.Fprintf(&b, "DELETE c FROM %s c WHERE %s IN (%s);\n", C, bead, inList(all))
	}
	msg := "sync: resolve conflicts (ours " + strings.Join(ours, ",") + "; theirs " + strings.Join(theirs, ",") + ")"
	b.WriteString("CALL DOLT_COMMIT('-A', '-m', " + backup.Quote(msg) + ");\nSET autocommit = 1")
	return b.String(), nil
}

// columnInPrefix is a column name inside a conflict table's our_/their_/base_ prefix.
func columnInPrefix(s string) string { return strings.ReplaceAll(s, "`", "") }

// is1213 is a commit lost to a concurrent write: MySQL error 1213 or its SQLSTATE 40001.
// A bare "1213" is not enough: a bead id may quote it.
func is1213(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "error 1213") || strings.Contains(s, "40001") || strings.Contains(s, "serialization failure")
}

// maxResolveRetries is how many times a commit lost to a concurrent write is re-run.
const maxResolveRetries = 3

// Resolve is the one-transaction resolve of an edit conflict (ADR 0454): it lists the
// conflict, refuses unless every edited bead is named on exactly one side, composes
// the batch, and runs merge, picks and commit in one connection no other writer sees.
// A commit lost to a concurrent write (Error 1213) lists again and re-runs, up to
// maxResolveRetries times while the set is unchanged; a bead the concurrent write
// added stops it and is named. After the commit it runs the cycle's tail (relink,
// bd recompute-blocked, push); a failure there is class repair and the hold is over.
// A refusal or a failure before the commit records no event, so the hold stands.
func Resolve(beadsDir, trigger string, p Picks) (Outcome, Result, error) {
	start := time.Now()
	s, out, err := open(beadsDir, trigger, false)
	if s == nil {
		return out, Result{}, err
	}
	defer s.lock.Close()
	pw := s.creds.Password
	quiet := func(err error) (Outcome, Result, error) { return unrecorded(trigger, eventlog.SyncTransient, err, pw) }
	keys, err := keysBeforeMerge(beadsDir, s.pending)
	if err != nil {
		return quiet(err)
	}
	head, err := scalar(beadsDir, "select hashof('main')")
	if err != nil {
		return quiet(err)
	}
	if err := s.markOwed(keys); err != nil {
		return quiet(err)
	}
	var prev []string
	for try := 0; ; try++ {
		l, err := listConflicts(beadsDir)
		if err != nil {
			return quiet(err)
		}
		if l.Empty() {
			return quiet(errors.New("sync: no conflict to resolve; run mugicrew sync"))
		}
		if try > 0 {
			if added := minus(l.EditBeads(), prev); len(added) > 0 {
				return Failed, Result{}, &ResolveRefused{"sync: a concurrent write added " + strings.Join(added, ", ") +
					" to the conflict; name it with --ours or --theirs and run again"}
			}
		}
		ours, theirs, err := plan(l, p)
		if err != nil {
			return Failed, Result{}, err // a *ResolveRefused, written before any SQL
		}
		cols, err := readCols(beadsDir)
		if err != nil {
			return quiet(err)
		}
		batch, err := resolveBatch(cols, ours, theirs)
		if err != nil {
			return quiet(err)
		}
		if _, err = backup.SQL(beadsDir, batch); err == nil {
			break
		}
		if !is1213(err) {
			return quiet(err)
		}
		if try == maxResolveRetries {
			return quiet(fmt.Errorf("sync: the resolve lost its commit to concurrent writes %d times: %w", try+1, err))
		}
		prev = l.EditBeads()
	}
	return s.afterMerge(start, head, keys, eventlog.SyncRepair)
}

// minus is the elements of a that b lacks.
func minus(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}
