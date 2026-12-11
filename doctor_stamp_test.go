package main

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// cutHere makes a local branch in the doctor Workspace's repo.
func cutHere(t *testing.T, branch string) {
	t.Helper()
	if out, err := exec.Command("git", "branch", branch).CombinedOutput(); err != nil {
		t.Fatalf("git branch %s: %v %s", branch, err, out)
	}
}

func TestDoctorStampBackfillWarnsAndFixStampsOnlyUnstamped(t *testing.T) {
	ran, _ := fixWS(t, "acme.atlassian.net")
	defer bd.PinSyncRemote(true)()
	bdtest.New(t,
		bd.Bead{ID: "cp-old", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "ch-old", Kind: contract.KindChart, Status: "open"},
		bd.Bead{ID: "cp-mine", Kind: contract.KindCheckpoint, Status: "open", Labels: []string{"device:laptop"}},
		bd.Bead{ID: "cp-theirs", Kind: contract.KindCheckpoint, Status: "open", Labels: []string{"device:desktop"}},
		bd.Bead{ID: "cp-nobranch", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "cp-closed", Kind: contract.KindCheckpoint, Status: "closed"},
	)
	for _, b := range []string{"checkpoint/cp-old", "chart/ch-old", "checkpoint/cp-mine", "checkpoint/cp-theirs", "checkpoint/cp-closed"} {
		cutHere(t, b)
	}
	out, _ := doctorRun(t)
	for _, w := range []string{"warn  Device stamp backfill", "2 open container", "Safe — doctor fix runs:", "--add-label device:laptop"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
	if strings.Contains(out, "cp-theirs") || strings.Contains(out, "cp-mine") || strings.Contains(out, "cp-nobranch") {
		t.Errorf("stamped or branchless container listed: %q", out)
	}
	fixRun(t)
	want := [][]string{{"bd", "update", "ch-old", "cp-old", "--add-label", "device:laptop"}}
	if len(*ran) != 1 || !sameSet((*ran)[0], want[0]) {
		t.Errorf("ran %v", *ran)
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sortStrings(x)
	sortStrings(y)
	return reflect.DeepEqual(x, y)
}

func sortStrings(s []string) {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

func TestDoctorStampBackfillAbsentWithoutSyncRemote(t *testing.T) {
	doctorWS(t)
	bdtest.New(t, bd.Bead{ID: "cp-old", Kind: contract.KindCheckpoint, Status: "open"})
	cutHere(t, "checkpoint/cp-old")
	out, _ := doctorRun(t)
	if strings.Contains(out, "Device stamp") {
		t.Errorf("a graph with no sync remote has no stamp row: %q", out)
	}
}

func TestDoctorStampBackfillOKWhenAllStamped(t *testing.T) {
	doctorWS(t)
	defer bd.PinSyncRemote(true)()
	bdtest.New(t, bd.Bead{ID: "cp-a", Kind: contract.KindCheckpoint, Status: "open", Labels: []string{"device:desktop"}})
	cutHere(t, "checkpoint/cp-a")
	out, _ := doctorRun(t)
	if !strings.Contains(out, "ok  Device stamp backfill") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorBareActorFailsOnlyOnSyncGraph(t *testing.T) {
	doctorWS(t)
	doctorActor = func() (string, bool) { return "alice", false }
	out, code := doctorRun(t)
	if code != 0 || !strings.Contains(out, "warn  bd actor") {
		t.Errorf("no sync remote stays a warning: code %d %q", code, out)
	}
	defer bd.PinSyncRemote(true)()
	out, code = doctorRun(t)
	if code != 1 || !strings.Contains(out, "FAIL  bd actor") || !strings.Contains(out, "actor: alice@<device>") {
		t.Errorf("sync graph fails: code %d %q", code, out)
	}
}
