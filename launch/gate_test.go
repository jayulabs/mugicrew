package launch

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

func bead(id string, k contract.Kind, status string) bd.Bead {
	return bd.Bead{ID: id, Kind: k, Status: status}
}

func TestDecide(t *testing.T) {
	alive := session.Info{State: session.Alive}
	exited := session.Info{State: session.Exited}
	closing := session.Info{State: session.Alive, Closing: true}
	open := func(k contract.Kind) bd.Bead { return bead("x", k, "open") }

	tests := []struct {
		name string
		f    Facts
		want Verdict
	}{
		{"alive on closed", Facts{Bead: bead("x", contract.KindGrilling, "closed"), Session: alive}, Verdict{Action: Reattach}},
		{"exited on closed", Facts{Bead: bead("x", contract.KindGrilling, "closed"), Session: exited}, Verdict{Action: Resume}},
		{"alive on AFK", Facts{Bead: open(contract.KindBuild), Session: alive}, Verdict{Action: Reattach}},
		{"exited on AFK", Facts{Bead: open(contract.KindBuild), Session: exited}, Verdict{Action: Resume}},
		{"exited, blocked, no hold", Facts{Bead: bead("x", contract.KindGrilling, "blocked"), Session: exited}, Verdict{Action: Resume}},
		{"closing", Facts{Bead: open(contract.KindGrilling), Session: closing}, Verdict{Refusal: RefuseClosing}},
		{"closed", Facts{Bead: bead("x", contract.KindGrilling, "closed")}, Verdict{Refusal: RefuseClosed}},
		{"draft", Facts{Bead: bead("x", contract.KindGrilling, "deferred")}, Verdict{Refusal: RefuseDraft}},
		{"container", Facts{Bead: bd.Bead{ID: "x", Kind: contract.KindChart, Status: "open", Container: true}}, Verdict{Refusal: RefuseNotHITL}},
		{"initiative head", Facts{Bead: bd.Bead{ID: "x", Kind: contract.KindInitiative, Status: "open", Container: true}}, Verdict{Action: Start}},
		{"AFK bead", Facts{Bead: open(contract.KindBuild)}, Verdict{Refusal: RefuseNotHITL}},
		{"open HITL leaf", Facts{Bead: open(contract.KindGrilling)}, Verdict{Action: Start}},
		{"claimed elsewhere", Facts{Bead: bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "in_progress", Assignee: "someone-else@elsewhere"}}, Verdict{Refusal: RefuseClaimedElsewhere, Holder: "someone-else@elsewhere"}},
		{"stranded claim", Facts{Bead: bead("x", contract.KindGrilling, "in_progress")}, Verdict{Refusal: RefuseStranded}},
	}
	for _, k := range []contract.Kind{contract.KindSurgery, contract.KindErrand, contract.KindDiscussion, contract.KindCheckup} {
		tests = append(tests, struct {
			name string
			f    Facts
			want Verdict
		}{"rests claimed " + string(k), Facts{Bead: bead("x", k, "in_progress")}, Verdict{Action: Start}})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Decide(tc.f); got.Action != tc.want.Action || got.Refusal != tc.want.Refusal || got.Holder != tc.want.Holder || got.Hold != nil {
				t.Errorf("Decide = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDecideApprovalMode(t *testing.T) {
	t.Cleanup(registry.ResetModeSnapshots)
	a := bead("x", contract.KindApproval, "open")
	failed := a
	failed.Labels = []string{registry.AutoApproveFailedLabel}

	if got := Decide(Facts{Bead: a}); got.Action != Start {
		t.Errorf("absent from the snapshot: %+v, want Start", got)
	}
	registry.SetApprovalModes(map[string]registry.Mode{"x": registry.AFK})
	if got := Decide(Facts{Bead: a}); got.Refusal != RefuseNotHITL {
		t.Errorf("stamped AFK: %+v, want RefuseNotHITL", got)
	}
	if got := Decide(Facts{Bead: failed}); got.Action != Start {
		t.Errorf("stamped AFK with failed marker: %+v, want Start", got)
	}
}

func TestDecideHold(t *testing.T) {
	blocker := bead("blk", contract.KindBuild, "open")
	own := bead("x", contract.KindGrilling, "open")

	v := Decide(Facts{Bead: own, Blockers: []bd.Bead{blocker}})
	if v.Action != Start || v.Hold == nil || !v.Hold.Blocked || len(v.Hold.Blockers) != 1 || v.Hold.Paused() {
		t.Errorf("blocked: %+v hold %+v", v, v.Hold)
	}

	v = Decide(Facts{Bead: bead("x", contract.KindGrilling, "blocked")})
	if v.Hold == nil || !v.Hold.Blocked || len(v.Hold.Blockers) != 0 {
		t.Errorf("marked by hand: %+v", v.Hold)
	}

	paused := own
	paused.Labels = []string{"paused:manual"}
	v = Decide(Facts{Bead: paused})
	if v.Hold == nil || v.Hold.Blocked || len(v.Hold.Causes) != 1 || v.Hold.Causes[0] != "manual" {
		t.Errorf("own pause: %+v", v.Hold)
	}

	v = Decide(Facts{Bead: own, PausedAncestor: "anc"})
	if v.Hold == nil || v.Hold.PausedAncestor != "anc" || !v.Hold.Paused() {
		t.Errorf("inherited pause: %+v", v.Hold)
	}
}

func TestBlockers(t *testing.T) {
	graph := map[string]bd.Bead{}
	add := func(b bd.Bead) { graph[b.ID] = b }
	get := func(id string) (bd.Bead, bool) { b, ok := graph[id]; return b, ok }

	add(bd.Bead{ID: "own-blk", Kind: contract.KindBuild, Status: "open"})
	add(bd.Bead{ID: "done", Kind: contract.KindBuild, Status: "closed"})
	add(bd.Bead{ID: "chart-blk", Kind: contract.KindBuild, Status: "open"})
	add(bd.Bead{ID: "cp-hard", Kind: contract.KindBuild, Status: "open"})
	add(bd.Bead{ID: "cp-land", Kind: contract.KindSignal, Status: "open"})
	add(bd.Bead{ID: "chart", Kind: contract.KindChart, Status: "open", Container: true, BlockedBy: []string{"chart-blk"}})
	add(bd.Bead{ID: "cp1", Kind: contract.KindCheckpoint, Status: "open", Container: true, BlockedBy: []string{"cp-hard"}})
	add(bd.Bead{ID: "cp2", Kind: contract.KindCheckpoint, Status: "open", Container: true, BlockedBy: []string{"cp-land"}})

	ids := func(bs []bd.Bead) []string { return bd.IDs(bs) }
	eq := func(got []bd.Bead, want ...string) {
		t.Helper()
		g := ids(got)
		if len(g) != len(want) {
			t.Fatalf("got %v, want %v", g, want)
		}
		for i := range g {
			if g[i] != want[i] {
				t.Fatalf("got %v, want %v", g, want)
			}
		}
	}

	eq(Blockers(bd.Bead{ID: "m", BlockedBy: []string{"own-blk", "done", "missing"}}, get), "own-blk")
	eq(Blockers(bd.Bead{ID: "m", Parent: "chart"}, get), "chart-blk")
	eq(Blockers(bd.Bead{ID: "m", Parent: "cp1"}, get), "cp-hard")
	eq(Blockers(bd.Bead{ID: "m", Parent: "cp2"}, get))
	eq(Blockers(bd.Bead{ID: "m", Parent: "gone"}, get))
}
