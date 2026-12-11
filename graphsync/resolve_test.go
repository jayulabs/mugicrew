package graphsync

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/eventlog"
)

const (
	issuesHead = "conflict_table,base_id,base_title,base_updated_at,our_id,our_title,our_updated_at,their_id,their_title,their_updated_at,our_diff_type,their_diff_type,dolt_conflict_id\n"
	colsOut    = "table_name,column_name,column_key\n" +
		"issues,id,PRI\nissues,title,\n" +
		"dependencies,issue_id,PRI\ndependencies,depends_on_id,PRI\ndependencies,type,\n" +
		"labels,issue_id,PRI\nlabels,label,PRI\n" +
		"comments,id,PRI\ncomments,issue_id,\ncomments,text,\n" +
		"child_counters,parent_id,PRI\nchild_counters,last_child,\n"
	diverged = "count(*)\n2\n"
)

// conflicted scripts a graph whose merge with the remote's main conflicts as detail says.
func conflicted(t *testing.T, detail string) *rig {
	r := newRig(t)
	r.out["..remotes/sync_relay"] = diverged
	r.out["remote..main"] = "count(*)\n1\n"
	r.out["information_schema.columns"] = colsOut
	r.out["ROLLBACK"] = detail
	return r
}

func editRow(id, base, ours, theirs string) string {
	return "issues," + id + "," + base + ",t0," + id + "," + ours + ",t1," + id + "," + theirs + ",t2,modified,modified,x\n"
}

func TestListEditsShowBaseOursAndTheirsPerFieldHidingTheNoise(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "old", "mine", "yours"))
	l, err := List("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Edits) != 1 || l.Edits[0].Bead != "rt-1" || len(l.Edits[0].Rows) != 1 {
		t.Fatalf("one edit: %+v", l)
	}
	fs := l.Edits[0].Rows[0].Fields
	if len(fs) != 1 || fs[0] != (Field{"title", "old", "mine", "yours"}) {
		t.Errorf("only title differs, updated_at hidden: %+v", fs)
	}
	if got := l.String(); !strings.Contains(got, `title: base "old", ours "mine", theirs "yours"`) || strings.Contains(got, "updated_at") {
		t.Errorf("listing: %s", got)
	}
	if strings.Contains(r.events(), "sync.") {
		t.Errorf("looking records nothing: %s", r.events())
	}
	if r.ran("ROLLBACK") != 1 {
		t.Errorf("one rolled-back merge: %v", r.seen)
	}
}

func TestListCollidedContainerAppearsOnceByItsTopIdWithItsCount(t *testing.T) {
	coll := func(id, our, their string) string {
		return "issues,,," + "," + id + "," + our + ",t1," + id + "," + their + ",t2,added,added,x\n"
	}
	r := conflicted(t, issuesHead+coll("rt-1.1", "A", "B")+coll("rt-1.1.1", "A1", "B1")+coll("rt-1.1.2", "A2", "B2"))
	_ = r
	l, err := List("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Collisions) != 1 || l.Collisions[0] != (Collision{"rt-1.1", "A", "B", 2}) || len(l.Edits) != 0 {
		t.Fatalf("one container with 2 under it: %+v", l)
	}
	if got := l.String(); !strings.Contains(got, "--rename") || !strings.Contains(got, "2 beads under it") {
		t.Errorf("listing: %s", got)
	}
}

func TestListSchemaConflictsNameTheTableAndBothDefinitions(t *testing.T) {
	conflicted(t, "conflict_table,table_name,our_schema,their_schema\ndolt_schema_conflicts,issues,CREATE ours,CREATE theirs\n")
	l, err := List("b")
	if err != nil || len(l.Schema) != 1 || l.Schema[0] != (SchemaConflict{Table: "issues", Ours: "CREATE ours", Theirs: "CREATE theirs"}) {
		t.Fatalf("%+v %v", l, err)
	}
	if got := l.String(); !strings.Contains(got, "CREATE ours") || !strings.Contains(got, "CREATE theirs") || !strings.Contains(got, "install.md") {
		t.Errorf("listing: %s", got)
	}
	r := conflicted(t, "")
	r.errs["ROLLBACK"] = []error{errors.New("column is non-nullable and has no default")}
	if l, err := List("b"); err != nil || len(l.Schema) != 1 || l.Schema[0].Table != "" {
		t.Errorf("a schema merge error is a schema conflict: %+v %v", l, err)
	}
}

func TestListCleanWhenOneHistoryHoldsTheOtherAndNeverMerges(t *testing.T) {
	r := newRig(t) // both counts 0
	l, err := List("b")
	if err != nil || !l.Empty() {
		t.Fatalf("%+v %v", l, err)
	}
	if r.ran("CALL DOLT_MERGE(") != 0 {
		t.Errorf("no merge to roll back: %v", r.seen)
	}
}

func resolveRefused(t *testing.T, r *rig, p Picks, want ...string) {
	t.Helper()
	out, _, err := Resolve("b", "cli", p)
	var ref *ResolveRefused
	if out != Failed || !errors.As(err, &ref) {
		t.Fatalf("want a refusal: %v %v", out, err)
	}
	for _, w := range want {
		if !strings.Contains(ref.Msg, w) {
			t.Errorf("refusal %q lacks %q", ref.Msg, w)
		}
	}
	if r.ran("sync: resolve") != 0 || r.ran("REPLACE INTO `") != 0 || strings.Contains(r.events(), "sync.") {
		t.Errorf("a refusal writes no SQL and no event: %v %s", r.seen, r.events())
	}
}

func TestResolveRefusesBeforeAnySQLOnEachUnpickableConflict(t *testing.T) {
	coll := "issues,,,,rt-1.1,A,t1,rt-1.1,B,t2,added,added,x\n"
	resolveRefused(t, conflicted(t, issuesHead+coll), Picks{AllTheirs: true}, "--rename", "rt-1.1")
	resolveRefused(t, conflicted(t, "conflict_table,table_name,our_schema,their_schema\ndolt_schema_conflicts,issues,a,b\n"),
		Picks{AllOurs: true}, "install.md")
	resolveRefused(t, conflicted(t, "conflict_table,table_name\nother,config\n"), Picks{AllOurs: true}, "rows of config", "resolve SQL")
	two := issuesHead + editRow("rt-1", "o", "m", "y") + editRow("rt-2", "o", "m", "y") + editRow("rt-3", "o", "m", "y")
	resolveRefused(t, conflicted(t, two), Picks{Ours: []string{"rt-1"}}, "rt-2", "rt-3", "not named")
	resolveRefused(t, conflicted(t, two), Picks{Ours: []string{"rt-1", "rt-2", "rt-3"}, Theirs: []string{"rt-2"}}, "named on both sides: rt-2")
	resolveRefused(t, conflicted(t, two), Picks{Ours: []string{"rt-1", "rt-2", "rt-3", "rt-9"}}, "not in conflict: rt-9")
}

func TestResolveBatchMergesPicksAndCommitsInOneTransactionThenFinishesTheCycle(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y")+editRow("rt-2", "o", "m", "y"))
	out, res, err := Resolve("b", "cli", Picks{Ours: []string{"rt-2"}, Theirs: []string{"rt-1"}})
	if out != Synced || err != nil || res.Pushed != 1 {
		t.Fatalf("%v %+v %v", out, res, err)
	}
	var batch string
	for _, q := range r.seen {
		if strings.Contains(q, "sync: resolve") {
			batch = q
		}
	}
	order := []string{"DOLT_FETCH", "SET autocommit = 0", "DOLT_MERGE", "REPLACE INTO `issues`", "DELETE x FROM `issues`", "DELETE c FROM dolt_conflicts_issues", "DOLT_COMMIT('-A', '-m', 'sync: resolve", "SET autocommit = 1"}
	at := -1
	for _, w := range order {
		i := strings.Index(batch[at+1:], w)
		if i < 0 {
			t.Fatalf("batch lacks %q after offset %d:\n%s", w, at, batch)
		}
		at += 1 + i
	}
	if !strings.Contains(batch, "IN ('rt-1') AND c.their_diff_type <> 'removed'") ||
		!strings.Contains(batch, "DELETE c FROM dolt_conflicts_issues c WHERE coalesce(c.our_id, c.their_id, c.base_id) IN ('rt-2', 'rt-1')") {
		t.Errorf("theirs copied, both dropped from the conflict:\n%s", batch)
	}
	if strings.Contains(batch, "UPDATE") {
		t.Errorf("REPLACE, never UPDATE ... JOIN:\n%s", batch)
	}
	if r.recomps != 1 || !strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
		t.Errorf("relink tail ran: recomputes %d legs %v", r.recomps, r.relay.calls)
	}
	if ev := r.events(); strings.Count(ev, "sync.done") != 1 || strings.Count(ev, "sync.") != 1 {
		t.Errorf("one sync.done: %s", ev)
	}
}

func TestResolveAllOursNamesEveryEditedBead(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	if out, _, err := Resolve("b", "cli", Picks{AllOurs: true}); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	for _, q := range r.seen {
		if strings.Contains(q, "sync: resolve") && strings.Contains(q, "IN ('rt-1') AND c.their_diff_type <> 'removed'") {
			t.Errorf("ours copies nothing of theirs: %s", q)
		}
	}
}

func TestResolveRetriesALostCommitWhileTheSetIsUnchangedThenGivesUp(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	lost := errors.New("Error 1213 (40001): serialization failure")
	r.errs["sync: resolve"] = []error{lost, lost, nil}
	if out, _, err := Resolve("b", "cli", Picks{AllTheirs: true}); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if n := r.ran("sync: resolve"); n != 3 {
		t.Errorf("two lost commits, then through: %d batches", n)
	}
	r = conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	r.errs["sync: resolve"] = []error{lost, lost, lost, lost, lost}
	out, _, err := Resolve("b", "cli", Picks{AllTheirs: true})
	if out != Failed || err == nil || r.ran("sync: resolve") != 4 || strings.Contains(r.events(), "sync.") {
		t.Errorf("one try and three re-runs, no event: %v %v batches %d %s", out, err, r.ran("sync: resolve"), r.events())
	}
}

func TestResolveStopsAndNamesABeadAConcurrentWriteAddedToTheConflict(t *testing.T) {
	first := issuesHead + editRow("rt-1", "o", "m", "y")
	second := first + editRow("rt-9", "o", "m", "y")
	r := conflicted(t, "")
	r.seq["ROLLBACK"] = []string{first, second}
	r.errs["sync: resolve"] = []error{errors.New("Error 1213 (40001)")}
	out, _, err := Resolve("b", "cli", Picks{AllTheirs: true})
	var ref *ResolveRefused
	if out != Failed || !errors.As(err, &ref) || !strings.Contains(ref.Msg, "rt-9") {
		t.Fatalf("%v %v", out, err)
	}
	if r.ran("sync: resolve") != 1 || strings.Contains(r.events(), "sync.") {
		t.Errorf("no re-run, no event: %d %s", r.ran("sync: resolve"), r.events())
	}
}

func TestResolveFailureAfterTheCommitIsClassRepairAndWithholdsThePush(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	r.recErr = errors.New("bd recompute-blocked: boom")
	out, _, err := Resolve("b", "cli", Picks{AllTheirs: true})
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != eventlog.SyncRepair {
		t.Fatalf("%v %v", out, err)
	}
	if ev := r.events(); !strings.Contains(ev, "class=repair") || strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
		t.Errorf("repair event, push withheld: %s %v", ev, r.relay.calls)
	}
}

func TestResolveOutboundFailureAfterTheCommitIsClassRepair(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	r.out["remote..main"] = "count(*)\n1\n"
	r.relay.fail = map[string]error{"outbound": errors.New("rejected: behind")}
	out, _, err := Resolve("b", "cli", Picks{AllTheirs: true})
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != eventlog.SyncRepair {
		t.Fatalf("%v %v", out, err)
	}
}

func TestResolveAFailureBeforeTheCommitLeavesTheHoldStanding(t *testing.T) {
	r := conflicted(t, issuesHead+editRow("rt-1", "o", "m", "y"))
	r.errs["sync: resolve"] = []error{errors.New("connection refused")}
	out, _, err := Resolve("b", "cli", Picks{AllTheirs: true})
	if out != Failed || err == nil || strings.Contains(r.events(), "sync.") {
		t.Errorf("no event, so the latest sync.failed conflict still holds: %v %v %s", out, err, r.events())
	}
}

func TestIs1213MatchesALostCommitNotABeadIDThatQuotesIt(t *testing.T) {
	for msg, want := range map[string]bool{
		"Error 1213 (40001): serialization failure": true,
		"serialization failure: try restarting":     true,
		"bead mc-1213 is unknown":                   false,
	} {
		if got := is1213(errors.New(msg)); got != want {
			t.Errorf("is1213(%q) = %v, want %v", msg, got, want)
		}
	}
}

func TestResolveBatchQuotesTheCommitMessage(t *testing.T) {
	cols := map[string]tableCols{}
	for _, tb := range beadTables {
		cols[tb.Table] = tableCols{PK: []string{"id"}, Cols: []string{"id"}}
	}
	got, err := resolveBatch(cols, []string{"a'b"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	commit := got[strings.Index(got, "CALL DOLT_COMMIT"):]
	if strings.Contains(commit, "a'b") {
		t.Errorf("the commit message carries a bead id unquoted:\n%s", commit)
	}
}
