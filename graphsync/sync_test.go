package graphsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/location"
)

// fakeRelay records which legs ran and fails the ones named.
type fakeRelay struct {
	calls []string
	fail  map[string]error
	seq   map[string][]error // errors popped per call of a leg, before fail
}

func (f *fakeRelay) EnsureRemote(string) error               { return f.leg("ensure") }
func (f *fakeRelay) Seed(string, string, backup.Creds) error { return nil }
func (f *fakeRelay) Inbound(string, backup.Creds) error {
	return f.leg("inbound")
}
func (f *fakeRelay) Outbound(string, backup.Creds) error {
	return f.leg("outbound")
}
func (f *fakeRelay) leg(n string) error {
	f.calls = append(f.calls, n)
	if es := f.seq[n]; len(es) > 0 {
		f.seq[n] = es[1:]
		return es[0]
	}
	return f.fail[n]
}

// rig scripts the SQL route: answers keyed by a substring of the statement (the
// first key that matches wins, longest first by listing order), errors keyed the
// same way, every statement kept.
type rig struct {
	seen      []string
	out       map[string]string
	errs      map[string][]error  // popped per matching statement
	seq       map[string][]string // answers popped per matching statement, before out
	relay     *fakeRelay
	recomps   int
	recErr    error
	logs      *bytes.Buffer
	dir       string
	pw        string
	unstamped []bd.Bead
}

const secret = "hunter2-sync-pw"

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{
		out: map[string]string{
			"from dolt_remotes":    "url\nfile:///remote\n",
			"hashof('main')":       "h\nhead0\n",
			"remote..main":         "count(*)\n0\n",
			"..remotes/sync_relay": "count(*)\n0\n",
		},
		errs:  map[string][]error{},
		seq:   map[string][]string{},
		relay: &fakeRelay{fail: map[string]error{}},
		logs:  &bytes.Buffer{},
		dir:   t.TempDir(),
		pw:    secret,
	}
	origSQL, origCommon, origActor, origFresh0, origCreds, origRec, origRelay := backup.SQL, commonDir, actor, freshActor, readCreds, recompute, newRelay
	backup.SQL = func(_, q string) (string, error) {
		r.seen = append(r.seen, q)
		for k, es := range r.errs {
			if strings.Contains(q, k) && len(es) > 0 {
				r.errs[k] = es[1:]
				if es[0] != nil {
					return "", es[0]
				}
			}
		}
		for k, vs := range r.seq {
			if strings.Contains(q, k) && len(vs) > 0 {
				r.seq[k] = vs[1:]
				return vs[0], nil
			}
		}
		// The longest matching key wins: map order must not pick the answer.
		best, hit := "", false
		for k := range r.out {
			if strings.Contains(q, k) && (!hit || len(k) > len(best)) {
				best, hit = k, true
			}
		}
		if hit {
			return r.out[best], nil
		}
		return "", nil
	}
	commonDir = func() (string, error) { return r.dir, nil }
	actor = func() (string, bool) { return "me@laptop", false }
	freshActor = func() (string, bool) { return "bare", false }
	readCreds = func() (backup.Creds, error) { return backup.Creds{User: "u", Password: r.pw}, nil }
	recompute = func(string) error { r.recomps++; return r.recErr }
	origOwn := checkLocation
	checkLocation = func(string) (location.Verdict, error) { return location.Verdict{Kind: location.Owned}, nil }
	t.Cleanup(func() { checkLocation = origOwn })
	origUnst := unstamped
	unstamped = func() ([]bd.Bead, error) { return r.unstamped, nil }
	t.Cleanup(func() { unstamped = origUnst })
	newRelay = func(string) relayer { return r.relay }
	origLog := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(r.logs, nil)))
	t.Cleanup(func() {
		backup.SQL, commonDir, actor, freshActor, readCreds, recompute, newRelay = origSQL, origCommon, origActor, origFresh0, origCreds, origRec, origRelay
		slog.SetDefault(origLog)
	})
	return r
}

func (r *rig) ran(sub string) int {
	n := 0
	for _, q := range r.seen {
		if strings.Contains(q, sub) {
			n++
		}
	}
	return n
}

func (r *rig) events() string { return r.logs.String() }

func TestSyncHeldLockWritesNothing(t *testing.T) {
	r := newRig(t)
	f, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out, _, err := Sync("b", "cli")
	if out != Held || err != nil || len(r.seen) > 1 || r.events() != "" {
		t.Fatalf("held: %v %v seen %v events %q", out, err, r.seen, r.events())
	}
}

func TestSyncNoRemoteIsSilent(t *testing.T) {
	r := newRig(t)
	r.out["from dolt_remotes"] = "url\n"
	out, _, err := Sync("b", "cli")
	if out != NoRemote || !errors.Is(err, ErrNoRemote) || r.events() != "" || len(r.relay.calls) != 0 {
		t.Fatalf("no remote: %v %v events %q", out, err, r.events())
	}
	if !strings.Contains(r.seen[0], "name = 'sync'") {
		t.Errorf("must ask for the sync remote: %s", r.seen[0])
	}
}

// refuse makes the rig's graph unowned, as a cp -r'd copy is.
func (r *rig) refuse(v location.Verdict) {
	checkLocation = func(string) (location.Verdict, error) { return v, nil }
}

var copied = location.Verdict{Kind: location.Moved, RecordedPath: "/orig/db", CurrentPath: "/copy/db"}

func TestSyncRefusedTakesNoLockNoCredsNoRelay(t *testing.T) {
	r := newRig(t)
	r.refuse(copied)
	readCreds = func() (backup.Creds, error) { t.Fatal("a refused sync read credentials"); return backup.Creds{}, nil }
	f, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock")) // a held lock would answer Held if it were asked
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out, _, err := Sync("b", eventlog.SyncCLI)
	if out != Refused || !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "moved from /orig/db") || !strings.Contains(err.Error(), "mugicrew remotes own") {
		t.Fatalf("refused: %v %v", out, err)
	}
	if len(r.relay.calls) != 0 || r.ran("dolt_push") != 0 || r.ran("dolt_fetch") != 0 {
		t.Fatalf("a refused sync touched the relay or server: %v %v", r.relay.calls, r.seen)
	}
	ev := r.events()
	if !strings.Contains(ev, "sync.refused") || strings.Contains(ev, "sync.done") || strings.Contains(ev, "sync.failed") ||
		!strings.Contains(ev, "recorded=/orig/db") || !strings.Contains(ev, "current=/copy/db") || !strings.Contains(ev, "trigger=cli") {
		t.Errorf("events: %q", ev)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-stamp")); err == nil {
		t.Error("a refused sync wrote the stamp")
	}
}

func TestSyncRefusedRecordsOnlyForTheCLITimerAndLoopStart(t *testing.T) {
	for trigger, want := range map[string]bool{
		eventlog.SyncCLI: true, eventlog.SyncTimer: true, eventlog.SyncLoopStart: true,
		eventlog.SyncClaim: false, eventlog.SyncRelease: false, eventlog.SyncHandover: false,
		eventlog.SyncLaunch: false, eventlog.SyncPublish: false, eventlog.SyncVerb: false, eventlog.SyncLoopStop: false,
	} {
		r := newRig(t)
		r.refuse(copied)
		out, _, err := Sync("b", trigger)
		if out != Refused || !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v %v", trigger, out, err)
		}
		if got := strings.Contains(r.events(), "sync.refused"); got != want {
			t.Errorf("%s: sync.refused recorded = %v, want %v (%q)", trigger, got, want, r.events())
		}
	}
}

func TestSyncNoRemoteAnswersBeforeARefusal(t *testing.T) {
	r := newRig(t)
	r.refuse(copied)
	r.out["from dolt_remotes"] = "url\n"
	if out, _, err := Sync("b", "cli"); out != NoRemote || !errors.Is(err, ErrNoRemote) || r.events() != "" {
		t.Fatalf("%v %v %q", out, err, r.events())
	}
}

func TestSyncRefusesWhenTheLocationCannotBeWorkedOut(t *testing.T) {
	r := newRig(t)
	checkLocation = func(string) (location.Verdict, error) { return location.Verdict{}, errors.New("no dolt dir") }
	out, _, err := Sync("b", "cli")
	if out != Refused || !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "no dolt dir") || len(r.relay.calls) != 0 {
		t.Fatalf("%v %v", out, err)
	}
}

func TestSyncRefusesABareOrDegradedActor(t *testing.T) {
	for _, c := range []struct {
		name     string
		degraded bool
	}{{"bare", false}, {"me@laptop", true}, {"me@", false}} {
		r := newRig(t)
		actor = func() (string, bool) { return c.name, c.degraded }
		out, _, err := Sync("b", "cli")
		var se *Error
		if out != Failed || !errors.As(err, &se) || se.Class != "transient" || !strings.Contains(err.Error(), "@<device>") {
			t.Errorf("%q/%v: %v %v", c.name, c.degraded, out, err)
		}
		if len(r.relay.calls) != 0 || !strings.Contains(r.events(), "sync.failed") || !strings.Contains(r.events(), "class=transient") || !strings.Contains(r.events(), "reached_merge=false") {
			t.Errorf("%q: refused before any relay leg, one event: %v %q", c.name, r.relay.calls, r.events())
		}
	}
}

func TestSyncAsksForARestartWhenTheActorChangedAfterStart(t *testing.T) {
	const today = "@<device>"
	restart := func(cached, fresh string) string {
		return fmt.Sprintf("sync: this process's Bead actor %q was read before the bd actor changed to %q; restart this mugicrew process (the TUI, or the session's hitl-run) to pick it up", cached, fresh)
	}
	for _, c := range []struct {
		name                string
		cached, fresh       string
		cachedDeg, freshDeg bool
		want                string
		restart             bool
	}{
		{"cached bare, fresh has a Device", "me", "me@laptop", false, false, restart("me", "me@laptop"), true},
		{"cached bare, fresh bare", "me", "me", false, false, today, false},
		{"both degraded", "me", "me", true, true, today, false},
		{"cached bare, fresh degraded", "me", "me@laptop", false, true, today, false},
	} {
		r := newRig(t)
		origFresh := freshActor
		t.Cleanup(func() { freshActor = origFresh })
		actor = func() (string, bool) { return c.cached, c.cachedDeg }
		freshActor = func() (string, bool) { return c.fresh, c.freshDeg }
		out, _, err := Sync("b", "timer")
		var se *Error
		if out != Failed || !errors.As(err, &se) || se.Class != "transient" || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v %v", c.name, out, err)
		}
		if c.restart && strings.Contains(err.Error(), today) {
			t.Errorf("%s: the restart message must not ask for the config edit: %v", c.name, err)
		}
		if len(r.relay.calls) != 0 || !strings.Contains(r.events(), "class=transient") || !strings.Contains(r.events(), "reached_merge=false") {
			t.Errorf("%s: refused before any relay leg: %v %q", c.name, r.relay.calls, r.events())
		}
	}
}

func TestSyncNeverReadsAFreshActorWhenTheCachedOneHasADevice(t *testing.T) {
	r := newRig(t)
	origFresh := freshActor
	t.Cleanup(func() { freshActor = origFresh })
	freshActor = func() (string, bool) { t.Error("fresh actor read on a healthy sync"); return "", false }
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("%v %v (events %q)", out, err, r.events())
	}
}

func TestSyncCleanCycleOrderAndEvent(t *testing.T) {
	r := newRig(t)
	r.out["..remotes/sync_relay"] = "count(*)\n2\n"
	r.out["remote..main"] = "count(*)\n3\n"
	out, res, err := Sync("b", "timer")
	if out != Synced || err != nil || res.Pulled != 2 || res.Pushed != 3 {
		t.Fatalf("%v %+v %v", out, res, err)
	}
	if got := strings.Join(r.relay.calls, ","); got != "ensure,inbound,outbound" {
		t.Errorf("legs: %s", got)
	}
	if r.recomps != 1 {
		t.Errorf("a pull that moved main recomputes once: %d", r.recomps)
	}
	if !strings.Contains(r.events(), "sync.done") || !strings.Contains(r.events(), "trigger=timer") ||
		!strings.Contains(r.events(), "pulled=2") || !strings.Contains(r.events(), "pushed=3") || strings.Count(r.events(), "sync.") != 1 {
		t.Errorf("one sync.done: %q", r.events())
	}
	batch := ""
	for _, q := range r.seen {
		if strings.Contains(q, "DOLT_MERGE") {
			batch = q
		}
	}
	for _, want := range []string{"DOLT_COMMIT('-A', '--skip-empty'", "DOLT_FETCH('sync_relay')", "child_counters", "DOLT_MERGE('remotes/sync_relay/remote')"} {
		if !strings.Contains(batch, want) {
			t.Errorf("merge batch lacks %q:\n%s", want, batch)
		}
	}
	if strings.Contains(batch, "dolt_allow_commit_conflicts") {
		t.Error("the merge must not allow commit conflicts")
	}
}

func TestSyncNothingToMoveSkipsRepairAndPush(t *testing.T) {
	r := newRig(t)
	out, res, err := Sync("b", "cli")
	if out != Synced || err != nil || res != (Result{}) {
		t.Fatalf("%v %+v %v", out, res, err)
	}
	if r.recomps != 0 || strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
		t.Errorf("no pull and no push: recomputes %d, legs %v", r.recomps, r.relay.calls)
	}
	if !strings.Contains(r.events(), "sync.done") {
		t.Errorf("a quiet sync still records its attempt: %q", r.events())
	}
}

func TestSyncUncommittedChangesRetriesThreeTimesThenTransient(t *testing.T) {
	dirty := errors.New("cannot merge with uncommitted changes")
	r := newRig(t)
	r.errs["DOLT_MERGE"] = []error{dirty, dirty, nil}
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("two dirty runs then clean: %v %v", out, err)
	}
	if n := r.ran("DOLT_MERGE"); n != 3 {
		t.Errorf("merge batches: %d", n)
	}
	r = newRig(t)
	r.errs["DOLT_MERGE"] = []error{dirty, dirty, dirty, dirty}
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "transient" {
		t.Fatalf("bounded: %v %v", out, err)
	}
	if n := r.ran("DOLT_MERGE"); n != 3 {
		t.Errorf("must stop at 3 merge batches: %d", n)
	}
}

const listHeader = "hash,fast_forward,conflicts,message\n,0,1,conflicts found\ntbl,bead,flag\n"

// conflictRig scripts a merge that conflicts once, then the rolled-back list.
func conflictRig(t *testing.T, rows string) *rig {
	r := newRig(t)
	r.errs["child_counters (parent_id"] = []error{errors.New("Error 1105: Merge conflict detected, @autocommit transaction rolled back.")}
	r.out["FROM dolt_conflicts_issues"] = listHeader + rows
	return r
}

func TestSyncConflictKindsAndBeadsFromTheRolledBackMerge(t *testing.T) {
	for _, c := range []struct{ rows, kind, beads string }{
		{"issues,rt-1,edit\nlabels,rt-2,edit\n", "edit", "rt-1,rt-2"},
		{"issues,rt-1.1,collision\nissues,rt-1.1,collision\n", "collision", "rt-1.1"},
		{"issues,rt-3,edit\nissues,rt-1.1,collision\n", "collision", "rt-1.1,rt-3"},
		{"schema_migrations,,schema\nissues,rt-3,edit\n", "schema", "rt-3"},
		{"dolt_schema_conflicts,issues,schema\n", "schema", "issues"},
		{"other,config,table\n", "table", "config"},
		{"issues,rt-4,edit\ndependencies,rt-9,same\nchild_counters,rt-4,edit\n", "edit", "rt-4"},
	} {
		r := conflictRig(t, c.rows)
		out, _, err := Sync("b", "cli")
		var se *Error
		if out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
			t.Fatalf("%s: %v %v", c.rows, out, err)
		}
		ev := r.events()
		if !strings.Contains(ev, "kind="+c.kind) || !strings.Contains(ev, "beads="+c.beads) || !strings.Contains(ev, "ahead=") || !strings.Contains(ev, "behind=") || strings.Count(ev, "sync.") != 1 {
			t.Errorf("%s: one event with kind %s beads %s: %q", c.rows, c.kind, c.beads, ev)
		}
		if r.recomps != 0 || strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
			t.Errorf("a conflict withholds repair and push: %d %v", r.recomps, r.relay.calls)
		}
		if r.ran("ROLLBACK") != 1 || r.ran("SET autocommit = 0") != 1 {
			t.Errorf("the list is one autocommit-off merge rolled back: %v", r.seen)
		}
	}
}

func TestClassifyTable(t *testing.T) {
	for _, c := range []struct {
		name string
		rows []crow
		want verdict
	}{
		{"counters alone", []crow{{"child_counters", "rt-1", "edit"}}, verdict{Transient: true}},
		{"nothing read", nil, verdict{Transient: true}},
		{"identical dependencies alone", []crow{{"dependencies", "rt-1", "same"}, {"dependencies", "rt-2", "same"}}, verdict{Settle: true}},
		{"dependency edit", []crow{{"dependencies", "rt-1", "edit"}}, verdict{Kind: "edit", Beads: []string{"rt-1"}}},
		{"same dep beside an edit is not listed", []crow{{"dependencies", "rt-1", "same"}, {"issues", "rt-2", "edit"}}, verdict{Kind: "edit", Beads: []string{"rt-2"}}},
		{"collision", []crow{{"issues", "rt-1.1", "collision"}}, verdict{Kind: "collision", Beads: []string{"rt-1.1"}, Collisions: 1}},
		{"schema wins", []crow{{"issues", "rt-1.1", "collision"}, {"schema_migrations", "", "schema"}}, verdict{Kind: "schema", Beads: []string{"rt-1.1"}, Collisions: 1}},
		{"config row is a table, not a bead", []crow{{"other", "config", "table"}}, verdict{Kind: "table", Tables: []string{"config"}}},
		{"config beside an edit keeps beads clean", []crow{{"other", "config", "table"}, {"issues", "rt-2", "edit"}}, verdict{Kind: "edit", Beads: []string{"rt-2"}, Tables: []string{"config"}}},
		{"counters beside an edit join it", []crow{{"issues", "rt-1", "edit"}, {"child_counters", "rt-1", "edit"}}, verdict{Kind: "edit", Beads: []string{"rt-1"}}},
	} {
		got := classify(c.rows)
		if got.Transient != c.want.Transient || got.Settle != c.want.Settle || got.Kind != c.want.Kind || strings.Join(got.Beads, ",") != strings.Join(c.want.Beads, ",") || strings.Join(got.Tables, ",") != strings.Join(c.want.Tables, ",") {
			t.Errorf("%s: %+v want %+v", c.name, got, c.want)
		}
	}
}

func TestSyncCounterOnlyConflictIsTransient(t *testing.T) {
	r := conflictRig(t, "child_counters,rt-1,edit\n")
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "transient" || r.recomps != 0 {
		t.Fatalf("%v %v", out, err)
	}
}

func TestSyncIdenticalDependenciesSettleWithoutAHold(t *testing.T) {
	r := conflictRig(t, "dependencies,rt-1,same\n")
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	out, _, err := Sync("b", "cli")
	if out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if r.ran("DELETE FROM dolt_conflicts_dependencies") != 1 || r.ran("DOLT_COMMIT('-A', '-m', 'sync: merge") != 1 {
		t.Errorf("one settling transaction keeping ours: %v", r.seen)
	}
	if strings.Contains(r.events(), "sync.failed") || !strings.Contains(r.events(), "sync.done") {
		t.Errorf("no hold: %q", r.events())
	}
}

func TestSyncSchemaMergeErrorsAreSchemaConflicts(t *testing.T) {
	for _, msg := range []string{
		"Error 1105: column issues.x is non-nullable with no default; cannot merge",
		"Error 1105: table issues can't be automatically merged. primary key sets differ",
		"Error 1105: table mugicrew_worklog added in 2 commits can't be merged",
	} {
		r := newRig(t)
		r.errs["child_counters (parent_id"] = []error{errors.New(msg)}
		out, _, err := Sync("b", "cli")
		var se *Error
		if out != Failed || !errors.As(err, &se) || se.Class != "conflict" || !strings.Contains(r.events(), "kind=schema") {
			t.Errorf("%q: %v %v %q", msg, out, err, r.events())
		}
	}
}

func TestUnrelatedMergeErrorIsNotSchema(t *testing.T) {
	if isSchemaErr(errors.New("Error 1105: remote ref can't be merged into a detached head")) {
		t.Error("an unrelated can't-be-merged error classed as schema")
	}
	if !isSchemaErr(errors.New("Error 1105: table mugicrew_worklog added in 2 commits can't be merged")) {
		t.Error("the Spec D8 error text is schema")
	}
}

func TestSyncSkewTextsAreSkewAndWithholdThePush(t *testing.T) {
	for _, msg := range []string{
		"Error: schema version mismatch: database is at v67, binary knows up to v66 (1 migration ahead)",
		"refusing to auto-apply 4 pending schema migrations to a remote-backed database (v62 -> v66)",
	} {
		r := newRig(t)
		r.out["..remotes/sync_relay"] = "count(*)\n1\n"
		r.out["remote..main"] = "count(*)\n2\n"
		r.recErr = errors.New(msg)
		out, _, err := Sync("b", "cli")
		var se *Error
		if out != Failed || !errors.As(err, &se) || se.Class != "skew" || !strings.Contains(r.events(), "class=skew") {
			t.Fatalf("%q: %v %v", msg, out, err)
		}
		if strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
			t.Errorf("skew withholds the push: %v", r.relay.calls)
		}
		// The pull that comes back clean lifts it: the owed repair runs again.
		r.recErr = nil
		if out, _, err := Sync("b", "cli"); out != Synced || err != nil || r.recomps != 2 {
			t.Errorf("retry: %v %v recomputes %d", out, err, r.recomps)
		}
	}
}

const fkRows = "TABLE_NAME,CONSTRAINT_NAME,COLUMN_NAME,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME\nevents,fk_events_issue,issue_id,issues,id\n"

func TestSyncRelinksMissingKeysAndRetriesAFailedRepair(t *testing.T) {
	r := newRig(t)
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	r.out["remote..main"] = "count(*)\n1\n"
	// keys present before the merge; gone after it (the second read), then re-added.
	reads := 0
	prev := backup.SQL
	backup.SQL = func(b, q string) (string, error) {
		if strings.Contains(q, "KEY_COLUMN_USAGE") {
			reads++
			if reads == 1 {
				return fkRows, nil
			}
			return "TABLE_NAME,CONSTRAINT_NAME,COLUMN_NAME,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME\n", nil
		}
		return prev(b, q)
	}
	out, _, err := Sync("b", "cli")
	if out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	var relink string
	for _, q := range r.seen {
		if strings.Contains(q, "ALTER TABLE") {
			relink = q
		}
	}
	for _, want := range []string{
		"DELETE FROM `events` WHERE `issue_id` IS NOT NULL AND NOT EXISTS (SELECT 1 FROM `issues` r WHERE r.`id` = `events`.`issue_id`)",
		"ALTER TABLE `events` ADD CONSTRAINT `fk_events_issue` FOREIGN KEY (`issue_id`) REFERENCES `issues` (`id`) ON DELETE CASCADE ON UPDATE CASCADE",
	} {
		if !strings.Contains(relink, want) {
			t.Errorf("relink lacks %q:\n%s", want, relink)
		}
	}
	if strings.Index(relink, "DELETE") > strings.Index(relink, "ALTER") {
		t.Error("orphans go before the key")
	}
	if r.recomps != 1 {
		t.Errorf("recompute-blocked runs after the relink: %d", r.recomps)
	}
}

func TestSyncRepairFailureWithholdsPushAndIsRetriedEvenWithNothingPulled(t *testing.T) {
	r := newRig(t)
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	r.out["remote..main"] = "count(*)\n4\n"
	r.recErr = errors.New("bd: exploded")
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "repair" {
		t.Fatalf("%v %v", out, err)
	}
	if strings.Contains(strings.Join(r.relay.calls, ","), "outbound") || r.ran("DOLT_PUSH") != 1 {
		t.Errorf("push withheld: legs %v, server pushes %d", r.relay.calls, r.ran("DOLT_PUSH"))
	}
	if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-repair.json")); err != nil {
		t.Errorf("the owed repair is marked: %v", err)
	}
	// The next sync pulls nothing but still repairs, then pushes.
	r2 := newRig(t)
	r2.dir = r.dir
	r2.out["remote..main"] = "count(*)\n4\n"
	r2.recErr = nil
	out, res, err := Sync("b", "cli")
	if out != Synced || err != nil || res.Pushed != 4 || r2.recomps != 1 {
		t.Fatalf("retry: %v %+v %v recomputes %d", out, res, err, r2.recomps)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-repair.json")); err == nil {
		t.Error("a repaired graph clears its marker")
	}
}

func TestSyncScrubsThePasswordFromEveryRecordedError(t *testing.T) {
	for _, leg := range []string{"inbound", "outbound"} {
		r := newRig(t)
		r.out["remote..main"] = "count(*)\n1\n"
		r.relay.fail[leg] = errors.New("dial https://u:" + secret + "@dolt.example/x failed: password " + secret)
		out, _, err := Sync("b", "cli")
		if out != Failed || err == nil {
			t.Fatalf("%s: %v %v", leg, out, err)
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(r.events(), secret) {
			t.Errorf("%s leaked: %v / %q", leg, err, r.events())
		}
	}
}

func TestSyncSQLErrorIsTransient(t *testing.T) {
	r := newRig(t)
	r.errs["hashof"] = []error{errors.New("connection refused")}
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "transient" {
		t.Fatalf("%v %v", out, err)
	}
}

func TestSyncUnstampedContainerWithholdsPushButPullStands(t *testing.T) {
	r := newRig(t)
	r.out["..remotes/sync_relay"] = "count(*)\n2\n"
	r.out["remote..main"] = "count(*)\n1\n"
	r.unstamped = []bd.Bead{{ID: "cp-1"}}
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "transient" ||
		!strings.Contains(err.Error(), "mugicrew doctor fix") || !strings.Contains(err.Error(), "cp-1") {
		t.Fatalf("%v %v", out, err)
	}
	if got := strings.Join(r.relay.calls, ","); got != "ensure,inbound" {
		t.Errorf("no outbound leg while unstamped: %s", got)
	}
	if r.ran("DOLT_MERGE") == 0 || r.recomps != 1 {
		t.Errorf("the pull still applied: merges %d recomputes %d", r.ran("DOLT_MERGE"), r.recomps)
	}
	r.unstamped = nil // doctor fix stamped it
	out, res, err := Sync("b", "cli")
	if out != Synced || err != nil || res.Pushed != 1 || !strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
		t.Fatalf("after the fix: %v %+v %v legs %v", out, res, err, r.relay.calls)
	}
}

func TestSyncOutboundRejectionIsTransientNotRepair(t *testing.T) {
	r := newRig(t)
	r.out["remote..main"] = "count(*)\n1\n"
	r.relay.fail = map[string]error{"outbound": errors.New("rejected: behind")}
	out, _, err := Sync("b", "cli")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "transient" {
		t.Fatalf("%v %v", out, err)
	}
	if ev := r.events(); !strings.Contains(ev, "class=transient") || strings.Contains(ev, "class=repair") || !strings.Contains(ev, "reached_merge=true") {
		t.Errorf("transient event: %s", ev)
	}
}

// A failed inbound leg is before the merge: the event says so, and cannot lift a sync hold.
func TestSyncInboundFailureDidNotReachTheMerge(t *testing.T) {
	r := newRig(t)
	r.relay.fail = map[string]error{"inbound": errors.New("offline")}
	if out, _, _ := Sync("b", "timer"); out != Failed {
		t.Fatalf("out = %v", out)
	}
	if ev := r.events(); !strings.Contains(ev, "reached_merge=false") {
		t.Errorf("event: %s", ev)
	}
}

// Auto never fails its caller and never waits past its timeout; a graph with no sync
// remote is a silent no-op (ADR 0445).
func TestAutoNoRemoteIsSilent(t *testing.T) {
	r := newRig(t)
	r.out["from dolt_remotes"] = ""
	Auto("", eventlog.SyncVerb, 0)
	for _, q := range r.seen {
		if strings.Contains(q, "dolt_fetch") || strings.Contains(q, "dolt_merge") {
			t.Errorf("no-remote Auto ran %q", q)
		}
	}
}

func TestAutoTimeoutProceedsWhileSyncRuns(t *testing.T) {
	newRig(t)
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	orig := syncOnce
	t.Cleanup(func() { syncOnce = orig })
	syncOnce = func(string, string) (Outcome, Result, error) { <-block; return Synced, Result{}, nil }
	start := time.Now()
	Auto("", eventlog.SyncLaunch, 20*time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Auto waited %v past its timeout", d)
	}
}

func TestAutoHandsSyncItsTrigger(t *testing.T) {
	newRig(t)
	orig := syncOnce
	t.Cleanup(func() { syncOnce = orig })
	var got string
	syncOnce = func(_, tr string) (Outcome, Result, error) { got = tr; return Failed, Result{}, errors.New("boom") }
	Auto("", eventlog.SyncVerb, 0)
	if got != eventlog.SyncVerb {
		t.Errorf("trigger = %q", got)
	}
}

// keysGoneAfterMerge scripts the key reads: present on the first read (before the
// merge), gone on every later one, as bd's merge drops them.
func keysGoneAfterMerge(r *rig) {
	reads := 0
	prev := backup.SQL
	backup.SQL = func(b, q string) (string, error) {
		if strings.Contains(q, "KEY_COLUMN_USAGE") {
			reads++
			if reads == 1 {
				return fkRows, nil
			}
			return "TABLE_NAME,CONSTRAINT_NAME,COLUMN_NAME,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME\n", nil
		}
		return prev(b, q)
	}
}

func TestSyncFailingRightAfterTheMergeStillReAddsTheKeysOnTheNextQuietSync(t *testing.T) {
	for name, fail := range map[string]string{
		"count":        "..remotes/sync_relay",
		"recordLanded": "to_close_reason from dolt_diff",
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.out["..remotes/sync_relay"] = "count(*)\n1\n"
			keysGoneAfterMerge(r)
			r.errs[fail] = []error{errors.New("boom")}
			if out, _, err := Sync("b", "cli"); out != Failed || err == nil {
				t.Fatalf("first sync: %v %v", out, err)
			}
			if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-repair.json")); err != nil {
				t.Fatalf("the owed keys are marked before the merge: %v", err)
			}
			// Nothing pulled now, keys already missing: the marker alone drives the relink.
			r.out["..remotes/sync_relay"] = "count(*)\n0\n"
			if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
				t.Fatalf("quiet sync: %v %v", out, err)
			}
			if r.ran("ADD CONSTRAINT `fk_events_issue`") != 1 || r.recomps != 1 {
				t.Errorf("relinks %d, recomputes %d", r.ran("ADD CONSTRAINT `fk_events_issue`"), r.recomps)
			}
			if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-repair.json")); err == nil {
				t.Error("a repaired graph clears its marker")
			}
		})
	}
}

func TestQuietSyncLeavesNoRepairMarker(t *testing.T) {
	r := newRig(t)
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync-repair.json")); err == nil {
		t.Error("nothing owed, no marker")
	}
	if r.recomps != 0 {
		t.Errorf("a quiet sync runs no recompute: %d", r.recomps)
	}
}

func TestSyncUnreadableRemoteRecordsOnlyForTheBareVerb(t *testing.T) {
	for trigger, wantEvent := range map[string]bool{"timer": false, "launch": false, "publish": false, "verb": false, "loop-start": false, "loop-stop": false, "cli": true} {
		r := newRig(t)
		r.errs["from dolt_remotes"] = []error{errors.New("connection refused")}
		out, _, err := Sync("b", trigger)
		var se *Error
		if out != Failed || !errors.As(err, &se) {
			t.Fatalf("%s: %v %v", trigger, out, err)
		}
		if got := r.events() != ""; got != wantEvent {
			t.Errorf("%s: event recorded = %v, want %v (%q)", trigger, got, wantEvent, r.events())
		}
	}
}

func stampPath(r *rig) string { return filepath.Join(r.dir, "mugicrew", "sync.stamp") }

func TestSyncedCycleStampsItsStartUnderTheLock(t *testing.T) {
	r := newRig(t)
	before := time.Now()
	if out, _, err := Sync("b", "timer"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	b, err := os.ReadFile(stampPath(r))
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339Nano, string(b))
	if err != nil || at.Before(before.Add(-time.Second)) || at.After(time.Now()) {
		t.Fatalf("stamp %q (%v)", b, err)
	}
	if !StampFresh(150 * time.Second) {
		t.Error("a just-written stamp is not fresh")
	}
	if StampFresh(0) {
		t.Error("a zero window is never fresh")
	}
}

func TestNonSyncedCyclesLeaveTheStampUntouched(t *testing.T) {
	r := newRig(t)
	if StampFresh(time.Hour) {
		t.Fatal("fresh with no stamp")
	}
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	os.MkdirAll(filepath.Dir(stampPath(r)), 0o755)
	os.WriteFile(stampPath(r), []byte(old), 0o600)
	// Failed
	r.errs["hashof('main')"] = []error{errors.New("boom")}
	if out, _, _ := Sync("b", "timer"); out != Failed {
		t.Fatalf("want Failed, got %v", out)
	}
	// Held
	f, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if out, _, _ := Sync("b", "timer"); out != Held {
		t.Fatalf("want Held, got %v", out)
	}
	f.Close()
	// NoRemote
	r.out["from dolt_remotes"] = "url\n"
	if out, _, _ := Sync("b", "timer"); out != NoRemote {
		t.Fatalf("want NoRemote, got %v", out)
	}
	if b, _ := os.ReadFile(stampPath(r)); string(b) != old {
		t.Errorf("stamp changed to %q", b)
	}
}

func TestReleaseSkipsWhenAStampIsNotBeforeTheRelease(t *testing.T) {
	r := newRig(t)
	release := time.Now()
	os.MkdirAll(filepath.Join(r.dir, "mugicrew"), 0o755)
	writeStamp(filepath.Join(r.dir, "mugicrew"), release.Add(time.Second))
	out, _, err := syncGated("b", eventlog.SyncRelease, gate{deadline: time.Now().Add(time.Second), since: release})
	if out != Skipped || err != nil || len(r.relay.calls) != 0 || r.events() != "" {
		t.Fatalf("%v %v legs %v events %q", out, err, r.relay.calls, r.events())
	}
	// The lock was let go.
	f, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatalf("skip kept the lock: %v", err)
	}
	f.Close()
}

func TestReleaseRunsACycleUnderItsTriggerWhenTheStampIsOlder(t *testing.T) {
	r := newRig(t)
	release := time.Now()
	os.MkdirAll(filepath.Join(r.dir, "mugicrew"), 0o755)
	writeStamp(filepath.Join(r.dir, "mugicrew"), release.Add(-time.Minute))
	out, _, err := syncGated("b", eventlog.SyncRelease, gate{deadline: time.Now().Add(time.Second), since: release})
	if out != Synced || err != nil || !strings.Contains(r.events(), "sync.done") || !strings.Contains(r.events(), "trigger=release") {
		t.Fatalf("%v %v events %q", out, err, r.events())
	}
	if !stampAtOrAfter(filepath.Join(r.dir, "mugicrew"), release) {
		t.Error("the release cycle did not stamp")
	}
}

// A burst of releases that wait on one running cycle collapses into one cycle.
func TestBurstOfReleasesRunsOneCycle(t *testing.T) {
	r := newRig(t)
	lock, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	release := time.Now()
	var wg sync.WaitGroup
	outs := make([]Outcome, 5)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i], _, _ = syncGated("b", eventlog.SyncRelease, gate{deadline: time.Now().Add(10 * time.Second), since: release})
		}()
	}
	time.Sleep(3 * lockPoll)
	lock.Close()
	wg.Wait()
	synced, skipped := 0, 0
	for _, o := range outs {
		switch o {
		case Synced:
			synced++
		case Skipped:
			skipped++
		}
	}
	if synced != 1 || skipped != 4 || r.ran("select hashof('main')") != 1 {
		t.Fatalf("synced %d skipped %d, cycles %d", synced, skipped, r.ran("select hashof('main')"))
	}
}

func TestReleaseWaitIsBoundedAndTheTimerStillSkipsAHeldLock(t *testing.T) {
	r := newRig(t)
	lock, err := backup.FlockNB(filepath.Join(r.dir, "mugicrew", "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	start := time.Now()
	out, _, err := syncGated("b", eventlog.SyncRelease, gate{deadline: time.Now().Add(200 * time.Millisecond), since: start})
	if out != Held || err != nil || time.Since(start) < 150*time.Millisecond || time.Since(start) > 3*time.Second {
		t.Fatalf("%v %v after %v", out, err, time.Since(start))
	}
}

func TestReleaseOnAGraphWithNoSyncRemoteCostsNothing(t *testing.T) {
	r := newRig(t)
	r.out["from dolt_remotes"] = "url\n"
	out, _, _ := syncGated("b", eventlog.SyncRelease, gate{deadline: time.Now().Add(time.Second), since: time.Now()})
	if out != NoRemote || r.events() != "" || len(r.relay.calls) != 0 {
		t.Fatalf("%v events %q legs %v", out, r.events(), r.relay.calls)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "mugicrew", "sync.lock")); err == nil {
		t.Error("a lock was taken")
	}
}

// A failing release sync is dropped, and AutoRelease returns without waiting on the cycle.
func TestAutoReleaseDropsAFailureAndDoesNotWaitOnTheCycle(t *testing.T) {
	orig := releaseOnce
	t.Cleanup(func() { releaseOnce = orig })
	gotT := make(chan time.Time, 1)
	releaseOnce = func(_ string, t, _ time.Time) (Outcome, Result, error) {
		gotT <- t
		return Failed, Result{}, errors.New("boom")
	}
	at := time.Now()
	AutoRelease("", at, time.Second)
	Drain(5 * time.Second)
	if g := <-gotT; !g.Equal(at) {
		t.Errorf("release time %v, want %v", g, at)
	}
	block := make(chan struct{})
	releaseOnce = func(string, time.Time, time.Time) (Outcome, Result, error) { <-block; return Synced, Result{}, nil }
	start := time.Now()
	AutoRelease("", at, 30*time.Second)
	if d := time.Since(start); d > time.Second {
		t.Errorf("AutoRelease waited %v on its cycle", d)
	}
	// Drain still holds for the in-flight cycle.
	drained := make(chan struct{})
	go func() { Drain(5 * time.Second); close(drained) }()
	select {
	case <-drained:
		t.Fatal("Drain returned while a release cycle was in flight")
	case <-time.After(50 * time.Millisecond):
	}
	close(block)
	select {
	case <-drained:
	case <-time.After(6 * time.Second):
		t.Fatal("Drain did not return after the cycle ended")
	}
}

// Sequential releases against a slow cycle run at most two cycles: the running one and one
// queued behind it that carries every release made meanwhile.
func TestSequentialReleasesRunAtMostTwoCycles(t *testing.T) {
	orig := releaseOnce
	t.Cleanup(func() { releaseOnce = orig })
	var mu sync.Mutex
	cycles := 0
	var last time.Time
	block := make(chan struct{})
	releaseOnce = func(_ string, t, _ time.Time) (Outcome, Result, error) {
		mu.Lock()
		cycles++
		first := cycles == 1
		last = t
		mu.Unlock()
		if first {
			<-block
		}
		return Synced, Result{}, nil
	}
	var lastRelease time.Time
	for range 6 {
		lastRelease = time.Now()
		AutoRelease("", lastRelease, 30*time.Second)
		time.Sleep(time.Millisecond)
	}
	close(block)
	Drain(5 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if cycles != 2 || !last.Equal(lastRelease) {
		t.Fatalf("cycles %d, last release %v want %v", cycles, last, lastRelease)
	}
}

// ADR 0485 §1, Spec FR30–FR33: the Liveness record is upserted in the cycle's pre-pull batch,
// ahead of its commit.
func TestSyncWritesTheLivenessRecordFirstInThePrePullBatch(t *testing.T) {
	r := newRig(t)
	origLive, origNow := LiveClaims, now
	t.Cleanup(func() { LiveClaims, now = origLive, origNow })
	LiveClaims = func() ([]string, map[string]time.Time, error) { return []string{"b-1", "a-2"}, nil, nil }
	now = func() time.Time { return time.Date(2026, 12, 10, 8, 30, 15, 123456000, time.FixedZone("x", 3600)) }
	if out, _, err := Sync("b", "timer"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	var batch string
	for _, q := range r.seen {
		if strings.Contains(q, "sync: commit before pull") {
			batch = q
		}
	}
	create := strings.Index(batch, "CREATE TABLE IF NOT EXISTS mugicrew_liveness")
	replace := strings.Index(batch, "REPLACE INTO mugicrew_liveness")
	commit := strings.Index(batch, "CALL DOLT_COMMIT")
	if create != 0 || replace < create || commit < replace {
		t.Fatalf("CREATE, REPLACE, then the commit: %d %d %d\n%s", create, replace, commit, batch)
	}
	for _, want := range []string{"'laptop'", "'2026-12-10 07:30:15.123456'", `'["a-2","b-1"]'`} {
		if !strings.Contains(batch, want) {
			t.Errorf("row lacks %s:\n%s", want, batch)
		}
	}
}

func TestSyncWithAFailedLiveClaimsReadWritesNoRowAndCompletes(t *testing.T) {
	r := newRig(t)
	orig := LiveClaims
	t.Cleanup(func() { LiveClaims = orig })
	LiveClaims = func() ([]string, map[string]time.Time, error) { return []string{"x"}, nil, errors.New("tmux down") }
	if out, _, err := Sync("b", "timer"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if r.ran("REPLACE INTO mugicrew_liveness") != 0 {
		t.Error("no row, and never a partial list, when the read fails")
	}
	if r.ran("sync: commit before pull") != 1 {
		t.Error("the cycle still merged")
	}
}

func TestSyncWithoutALiveClaimsFunctionWritesNoRow(t *testing.T) {
	r := newRig(t)
	if _, _, err := Sync("b", "timer"); err != nil || r.ran("REPLACE INTO mugicrew_liveness") != 0 {
		t.Fatalf("%v %d", err, r.ran("REPLACE INTO mugicrew_liveness"))
	}
}

// Spec D1: the row carries dead_since for each not-live claim.
func TestLivenessSQLCarriesDeadSince(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	now0 := t0.Add(30 * time.Minute)
	prev := func(m map[string]string) string { raw, _ := json.Marshal(m); return string(raw) }
	started := t0.Add(-time.Hour)
	fmtT := func(t time.Time) string { return t.Format(time.RFC3339Nano) }
	cases := []struct {
		name    string
		prev    string // previous row's dead_since
		col     bool   // the column exists
		notLive map[string]time.Time
		want    map[string]string
	}{
		{"first not-live cycle stamps now", prev(nil), true, map[string]time.Time{"x": started}, map[string]string{"x": fmtT(now0)}},
		{"carried forward", prev(map[string]string{"x": fmtT(t0)}), true, map[string]time.Time{"x": started}, map[string]string{"x": fmtT(t0)}},
		{"entry predating started_at restarts", prev(map[string]string{"x": fmtT(t0)}), true, map[string]time.Time{"x": t0.Add(time.Minute)}, map[string]string{"x": fmtT(now0)}},
		{"entry equal to started_at carries", prev(map[string]string{"x": fmtT(t0)}), true, map[string]time.Time{"x": t0}, map[string]string{"x": fmtT(t0)}},
		{"claim now live or gone drops out", prev(map[string]string{"x": fmtT(t0)}), true, map[string]time.Time{}, map[string]string{}},
		{"old binary's NULL row", "", true, map[string]time.Time{"x": started}, map[string]string{"x": fmtT(now0)}},
		{"column absent is added", "", false, map[string]time.Time{"x": started}, map[string]string{"x": fmtT(now0)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			if c.col {
				r.out["column_name = 'dead_since'"] = "column_name\ndead_since\n"
				r.out["cast(dead_since as char)"] = "c\n\"" + strings.ReplaceAll(c.prev, `"`, `""`) + "\"\n"
			}
			origLive, origNow := LiveClaims, now
			t.Cleanup(func() { LiveClaims, now = origLive, origNow })
			LiveClaims = func() ([]string, map[string]time.Time, error) { return nil, c.notLive, nil }
			now = func() time.Time { return now0 }
			if out, _, err := Sync("b", "timer"); out != Synced || err != nil {
				t.Fatalf("%v %v", out, err)
			}
			var batch string
			for _, q := range r.seen {
				if strings.Contains(q, "sync: commit before pull") {
					batch = q
				}
			}
			wantJSON, _ := json.Marshal(c.want)
			if !strings.Contains(batch, "claims, dead_since) VALUES") || !strings.Contains(batch, backup.Quote(string(wantJSON))) {
				t.Fatalf("want dead_since %s:\n%s", wantJSON, batch)
			}
			alter := strings.Index(batch, "ADD COLUMN dead_since")
			if c.col != (alter < 0) {
				t.Errorf("ALTER presence wrong (column exists %v):\n%s", c.col, batch)
			}
			if alter >= 0 && (alter < strings.Index(batch, "CREATE TABLE") || alter > strings.Index(batch, "REPLACE INTO")) {
				t.Errorf("ALTER must sit between CREATE and REPLACE:\n%s", batch)
			}
		})
	}
}

func TestLivenessSQLWithAnUnreadableSchemaWritesNoDeadSince(t *testing.T) {
	r := newRig(t)
	r.errs["information_schema.columns where table_schema = database() and table_name = 'mugicrew_liveness'"] = []error{errors.New("down")}
	origLive := LiveClaims
	t.Cleanup(func() { LiveClaims = origLive })
	LiveClaims = func() ([]string, map[string]time.Time, error) { return nil, map[string]time.Time{"x": time.Now()}, nil }
	if out, _, err := Sync("b", "timer"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if r.ran("ADD COLUMN") != 0 || r.ran("claims, dead_since") != 0 || r.ran("REPLACE INTO mugicrew_liveness") != 1 {
		t.Errorf("row without dead_since: %v", r.seen)
	}
}
