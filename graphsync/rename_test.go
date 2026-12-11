package graphsync

import (
	"errors"
	"strings"
	"testing"
)

// renameRig scripts a graph with rt-1.1 minted on both Devices and a subtree under it,
// the fake bd, the branches and the live-session check.
type renameRig struct {
	*rig
	renames  []string
	branches []string
	alive    map[string]bool
	failAt   string // a "old>new" rename that fails once
}

const (
	twice    = "ours,theirs\n1,1\n"
	subtreeQ = "id\nrt-1.1\nrt-1.1.2\nrt-1.1.1.1\nrt-1.1.1\n"
)

func newRenameRig(t *testing.T) *renameRig {
	r := &renameRig{rig: newRig(t), alive: map[string]bool{}}
	r.out["diff_type = 'added' and to_id"] = twice
	r.out["or left(id, "] = subtreeQ
	r.out["from child_counters where parent_id"] = "v\nrt-1.1\nrt-1.2\nrt-1.1\n1\n2\n"
	origR, origA, origB := renameBead, aliveBeads, renameBranch
	renameBead = func(_, old, nw string) error {
		step := old + ">" + nw
		if step == r.failAt {
			r.failAt = ""
			return errors.New("bd exploded")
		}
		r.renames = append(r.renames, step)
		return nil
	}
	aliveBeads = func(ids []string) map[string]bool { return r.alive }
	renameBranch = func(old, nw string) error { r.branches = append(r.branches, old+">"+nw); return nil }
	t.Cleanup(func() { renameBead, aliveBeads, renameBranch = origR, origA, origB })
	return r
}

func TestRenameTakesTheNextIdPastBothSidesAndBothCounters(t *testing.T) {
	for _, c := range []struct{ rows, want string }{
		{"v\nrt-1.1\nrt-1.2\n", "rt-1.3"},               // the remote's child .2
		{"v\nrt-1.1\n7\n", "rt-1.8"},                    // a counter past every child
		{"v\nrt-1.1\nrt-1.4\nrt-1.4\n2\n3\n", "rt-1.5"}, // the highest child wins over a low counter
		{"v\nrt-1.1\nrt-1.2\nrt-1.2\n", "rt-1.3"},       // present on both sides
	} {
		r := newRenameRig(t)
		r.out["from child_counters where parent_id"] = c.rows
		_, _, got, err := Rename("b", "cli", "rt-1.1")
		if err != nil || got.New != c.want {
			t.Errorf("%q: new id %v (%v), want %s", c.rows, got, err, c.want)
		}
	}
}

func TestRenameDeepestFirstTheCollidedBeadLast(t *testing.T) {
	r := newRenameRig(t)
	out, _, got, err := Rename("b", "cli", "rt-1.1")
	if out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	want := "rt-1.1.1.1>rt-1.3.1.1,rt-1.1.1>rt-1.3.1,rt-1.1.2>rt-1.3.2,rt-1.1>rt-1.3"
	if strings.Join(r.renames, ",") != want {
		t.Errorf("order:\n got %v\nwant %s", r.renames, want)
	}
	if len(got.Beads) != 4 || got.Old != "rt-1.1" || got.New != "rt-1.3" {
		t.Errorf("report: %+v", got)
	}
}

func TestRenameRepairsWhatBdRenameMisses(t *testing.T) {
	r := newRenameRig(t)
	if _, _, _, err := Rename("b", "cli", "rt-1.1"); err != nil {
		t.Fatal(err)
	}
	var fix string
	for _, q := range r.seen {
		if strings.Contains(q, "UPDATE labels") && strings.Contains(q, "'rt-1.1'") {
			fix = q
		}
	}
	for _, want := range []string{
		"UPDATE labels SET label = CONCAT(LEFT(label, CHAR_LENGTH(label) - 6), 'rt-1.3') WHERE RIGHT(label, 6) = 'rt-1.1'",
		"UPDATE comments SET text = REGEXP_REPLACE(text, 'rt-1[.]1([^A-Za-z0-9]|$)', 'rt-1.3$1')",
		"UPDATE issues SET close_reason = REGEXP_REPLACE(close_reason,",
		"UPDATE issues SET description = REGEXP_REPLACE(description, 'rt-1[.]1([^A-Za-z0-9]|$)', 'rt-1.3$1') WHERE description LIKE '%rt-1.1%' AND id = 'rt-1.3'",
		"SET notes = ", "SET design = ", "SET acceptance_criteria = ",
		"UPDATE events SET issue_id = 'rt-1.3' WHERE issue_id = 'rt-1.1'",
	} {
		if !strings.Contains(fix, want) {
			t.Errorf("repair lacks %q:\n%s", want, fix)
		}
	}
	if n := r.ran("UPDATE events"); n != 4 {
		t.Errorf("one repair per renamed bead: %d", n)
	}
}

func TestRenameMovesTheLocalBranchesOfEveryRenamedBead(t *testing.T) {
	r := newRenameRig(t)
	if _, _, _, err := Rename("b", "cli", "rt-1.1"); err != nil {
		t.Fatal(err)
	}
	want := "rt-1.1.1.1>rt-1.3.1.1,rt-1.1.1>rt-1.3.1,rt-1.1.2>rt-1.3.2,rt-1.1>rt-1.3"
	if strings.Join(r.branches, ",") != want {
		t.Errorf("branches %v", r.branches)
	}
}

func TestRenameRefusesAnIdNotMintedTwiceBeforeWritingAnything(t *testing.T) {
	for _, row := range []string{"ours,theirs\n1,0\n", "ours,theirs\n0,1\n", "ours,theirs\n0,0\n"} {
		r := newRenameRig(t)
		r.out["diff_type = 'added' and to_id"] = row
		out, _, _, err := Rename("b", "cli", "rt-1.1")
		var ref *ResolveRefused
		if out != Failed || !errors.As(err, &ref) || !strings.Contains(err.Error(), "not minted") {
			t.Errorf("%q: %v %v", row, out, err)
		}
		if len(r.renames) != 0 || r.ran("UPDATE") != 0 || r.events() != "" {
			t.Errorf("%q wrote: %v %v %q", row, r.renames, r.seen, r.events())
		}
	}
	r := newRenameRig(t)
	if _, _, _, err := Rename("b", "cli", "rt-1"); err == nil || !strings.Contains(err.Error(), "top-level") {
		t.Errorf("a top-level id: %v", err)
	}
	_ = r
}

func TestRenameRefusesWhileASessionIsLiveOnTheBeadOrItsSubtree(t *testing.T) {
	for _, live := range []string{"rt-1.1", "rt-1.1.1.1"} {
		r := newRenameRig(t)
		r.alive[live] = true
		out, _, _, err := Rename("b", "cli", "rt-1.1")
		var ref *ResolveRefused
		if out != Failed || !errors.As(err, &ref) || !strings.Contains(err.Error(), live) {
			t.Errorf("%s: %v %v", live, out, err)
		}
		if len(r.renames) != 0 || len(r.branches) != 0 {
			t.Errorf("%s: renamed under a live session: %v", live, r.renames)
		}
	}
}

func TestRenameResumesAfterAnInterruptionOnTheSameIdAndTheBeadsLeft(t *testing.T) {
	r := newRenameRig(t)
	r.failAt = "rt-1.1.2>rt-1.3.2"
	if out, _, _, err := Rename("b", "cli", "rt-1.1"); out != Failed || err == nil || !strings.Contains(err.Error(), "bd exploded") {
		t.Fatalf("interrupted: %v %v", out, err)
	}
	if got := strings.Join(r.renames, ","); got != "rt-1.1.1.1>rt-1.3.1.1,rt-1.1.1>rt-1.3.1" {
		t.Fatalf("done before the break: %s", got)
	}
	if r.relay.calls != nil && strings.Contains(strings.Join(r.relay.calls, ","), "outbound") {
		t.Error("an interrupted rename must not sync")
	}
	// The graph now: the renamed beads are gone from the old subtree and the collision
	// stays listed; the next id is the same, since no direct child .3 exists yet.
	r.out["or left(id, "] = "id\nrt-1.1\nrt-1.1.2\n"
	r.renames = nil
	out, _, got, err := Rename("b", "cli", "rt-1.1")
	if out != Synced || err != nil || got.New != "rt-1.3" {
		t.Fatalf("resume: %v %v %+v", out, err, got)
	}
	if want := "rt-1.1.2>rt-1.3.2,rt-1.1>rt-1.3"; strings.Join(r.renames, ",") != want {
		t.Errorf("resume renames %v, want %s", r.renames, want)
	}
}

func TestRenameThenSyncsAndAConflictLeftKeepsTheRenameAndNamesTheBeads(t *testing.T) {
	r := newRenameRig(t)
	r.errs["DOLT_MERGE('"] = []error{errors.New("Error 1105: Merge conflict detected, @autocommit transaction rolled back.")}
	r.out["UNION ALL SELECT 'dependencies'"] = listHeader + "issues,rt-9,edit\n"
	r.out["..remotes/sync_relay"] = diverged
	r.out["remote..main"] = "count(*)\n1\n"
	r.out["information_schema.columns"] = colsOut
	r.out["SELECT 'issues' AS conflict_table"] = issuesHead + editRow("rt-9", "a", "b", "c")
	out, _, got, err := Rename("b", "cli", "rt-1.1")
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("held: %v %v", out, err)
	}
	if len(r.renames) != 4 || got.New != "rt-1.3" {
		t.Errorf("the rename is kept: %v %+v", r.renames, got)
	}
	if len(got.Held) != 1 || got.Held[0] != "rt-9" {
		t.Errorf("the hold stands on those beads alone: %v", got.Held)
	}
}

func TestRenameResumeRepairsABeadRenamedBeforeItsRepairFailed(t *testing.T) {
	r := newRenameRig(t)
	r.errs["UPDATE events SET issue_id = 'rt-1.3.2'"] = []error{errors.New("dolt exploded")}
	if out, _, _, err := Rename("b", "cli", "rt-1.1"); out != Failed || err == nil || !strings.Contains(err.Error(), "dolt exploded") {
		t.Fatalf("interrupted: %v %v", out, err)
	}
	// bd rename of rt-1.1.2 succeeded; only its repair is owed.
	r.out["or left(id, "] = "id\nrt-1.1\n"
	r.out["or id = 'rt-1.3'"] = "id\nrt-1.3.1.1\nrt-1.3.1\nrt-1.3.2\n"
	r.seen = nil
	if out, _, _, err := Rename("b", "cli", "rt-1.1"); out != Synced || err != nil {
		t.Fatalf("resume: %v %v", out, err)
	}
	if r.ran("UPDATE events SET issue_id = 'rt-1.3.2' WHERE issue_id = 'rt-1.1.2'") == 0 {
		t.Errorf("the bead renamed before the failure was not repaired: %v", r.seen)
	}
}

func TestRenameIgnoresAMarkerWhoseOldIdIsStillPresent(t *testing.T) {
	r := newRenameRig(t)
	r.errs["UPDATE events SET issue_id = 'rt-1.3' WHERE"] = []error{errors.New("dolt exploded")}
	Rename("b", "cli", "rt-1.1")
	// The marker names rt-1.3, now another Device's bead, while rt-1.1 never left.
	r.out["from issues where id = 'rt-1.3'"] = "id\nrt-1.3\n"
	r.out["from issues where id = 'rt-1.1'"] = "id\nrt-1.1\n"
	r.out["diff_type = 'added' and to_id"] = "ours,theirs\n0,1\n" // no longer minted on both
	r.seen = nil
	Rename("b", "cli", "rt-1.1")
	if r.ran("UPDATE events SET issue_id = 'rt-1.3' WHERE issue_id = 'rt-1.1'") != 0 {
		t.Errorf("a stale marker applied its repair while the old id exists: %v", r.seen)
	}
}

func TestRenameResumesTheCollidedBeadsRepairAfterItsOwnBdRename(t *testing.T) {
	r := newRenameRig(t)
	r.errs["UPDATE events SET issue_id = 'rt-1.3' WHERE"] = []error{errors.New("dolt exploded")}
	if out, _, _, err := Rename("b", "cli", "rt-1.1"); out != Failed || err == nil || !strings.Contains(err.Error(), "dolt exploded") {
		t.Fatalf("interrupted: %v %v", out, err)
	}
	if got := r.renames[len(r.renames)-1]; got != "rt-1.1>rt-1.3" {
		t.Fatalf("the collided bead was not renamed last: %v", r.renames)
	}
	// bd rename of rt-1.1 succeeded: it is gone, so the collision check no longer holds.
	r.out["diff_type = 'added' and to_id"] = "ours,theirs\n0,1\n"
	r.out["or left(id, "] = "id\n"
	r.out["from issues where id = 'rt-1.3'"] = "id\nrt-1.3\n"
	r.renames, r.seen = nil, nil
	out, _, got, err := Rename("b", "cli", "rt-1.1")
	if out != Synced || err != nil || got.New != "rt-1.3" {
		t.Fatalf("resume: %v %v %+v", out, err, got)
	}
	if r.ran("UPDATE events SET issue_id = 'rt-1.3' WHERE issue_id = 'rt-1.1'") != 1 || len(r.renames) != 0 {
		t.Errorf("the collided bead's repair was not finished: %v %v", r.seen, r.renames)
	}
	// The marker is gone: a further run refuses as an id not minted twice.
	if _, _, _, err := Rename("b", "cli", "rt-1.1"); err == nil || !strings.Contains(err.Error(), "not minted") {
		t.Errorf("a finished rename left its marker: %v", err)
	}
}
