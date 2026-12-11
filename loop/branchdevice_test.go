package loop

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
)

// Judge refuses an AFK candidate whose container another Device stamped, only on a graph
// with a sync remote, and never writes.
func TestJudgeBranchOnDevice(t *testing.T) {
	stamped := func(dev string) bd.Bead {
		c := mk("cp", contract.KindCheckpoint, "open")
		if dev != "" {
			c.Labels = []string{"device:" + dev}
		}
		return c
	}
	for _, c := range []struct {
		stamp string
		sync  bool
		want  bool
	}{{"other", true, true}, {"me", true, false}, {"", true, false}, {"other", false, false}} {
		t.Cleanup(bd.PinSyncRemote(c.sync))
		cp := stamped(c.stamp)
		view := fakeView{beads: map[string]bd.Bead{"cp": cp}}
		for _, kind := range []contract.Kind{contract.KindBuild, contract.KindCritique, contract.KindConflict, contract.KindReview, contract.KindForgeReview, contract.KindResearch, contract.KindChartConflict, contract.KindLanding, contract.KindMRWatch} {
			b := child(cp, "x", kind, "open")
			v, err := Judge(b, ModeLoop, []bd.Bead{b}, Inputs{Device: "me"}, view)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.Cause == CauseBranchOnDevice; got != c.want || (got && v.Device != "other") {
				t.Errorf("%s stamp=%q sync=%v: %+v", kind, c.stamp, c.sync, v)
			}
		}
		// the container itself decides for itself
		v, _ := Judge(cp, ModeRunNow, []bd.Bead{cp}, Inputs{Device: "me"}, view)
		if got := v.Cause == CauseBranchOnDevice; got != c.want {
			t.Errorf("checkpoint stamp=%q sync=%v: %+v", c.stamp, c.sync, v)
		}
	}
	// unset Device leaves the leg off
	t.Cleanup(bd.PinSyncRemote(true))
	cp := stamped("other")
	b := child(cp, "x", contract.KindBuild, "open")
	if v, _ := Judge(b, ModeLoop, []bd.Bead{b}, Inputs{}, fakeView{beads: map[string]bd.Bead{"cp": cp}}); v.Cause == CauseBranchOnDevice {
		t.Error("refused with no Device")
	}
}

// A sync hold turns a runnable verdict into CauseSyncHold with the line; every other cause
// still reads as itself, and an empty hold changes nothing.
func TestJudgeSyncHold(t *testing.T) {
	cp := mk("cp", contract.KindCheckpoint, "open")
	view := fakeView{beads: map[string]bd.Bead{"cp": cp}}
	b := child(cp, "x", contract.KindBuild, "open")
	const line = "sync hold: resolve with mugicrew sync --conflicts"
	v, err := Judge(b, ModeRunNow, []bd.Bead{b}, Inputs{SyncHold: line}, view)
	if err != nil || v.Runnable || v.Cause != CauseSyncHold || v.Reason != line {
		t.Errorf("held: %+v, %v", v, err)
	}
	if v, _ := Judge(b, ModeRunNow, []bd.Bead{b}, Inputs{}, view); !v.Runnable {
		t.Errorf("no hold: %+v", v)
	}
	if v, _ := Judge(b, ModeRunNow, nil, Inputs{SyncHold: line}, view); v.Cause != CauseBlocked {
		t.Errorf("a blocked bead still reads blocked: %+v", v)
	}
}

// A land hold turns a runnable verdict into CauseMainBehindGraph with its reason, for
// the local and the push wording alike.
func TestJudgeLandHold(t *testing.T) {
	b := bd.Bead{ID: "b", Kind: contract.KindBuild, Status: "open"}
	for _, line := range []string{
		"main is behind the graph: the land abc12345 is not in it; run `git pull`",
		"main is behind the graph and origin did not answer: boom; retrying",
	} {
		v, err := Judge(b, ModeRunNow, []bd.Bead{b}, Inputs{LandHold: line}, fakeView{})
		if err != nil || v.Runnable || v.Cause != CauseMainBehindGraph || v.Reason != line {
			t.Fatalf("%q: %+v %v", line, v, err)
		}
	}
	if v, _ := Judge(b, ModeRunNow, []bd.Bead{b}, Inputs{}, fakeView{}); v.Cause == CauseMainBehindGraph {
		t.Error("no hold, no cause")
	}
}

// Spec D9's whole table through Judge: a kind that needs the container's branch is refused
// under a container another Device stamped (a sync remote only), and one that needs none
// never is; every kind, under a container stamped by this Device, by another, and unstamped.
// A kind Judge never takes up (a HITL kind, a non-candidate) is not refused for a Device
// either, whatever its stamp.
func TestJudgeBranchOnDeviceEveryKind(t *testing.T) {
	needs := map[contract.Kind]bool{}
	for _, k := range []contract.Kind{contract.KindSurvey, contract.KindGrilling, contract.KindResearch, contract.KindPrototype,
		contract.KindChartConflict, contract.KindChart, contract.KindBuild, contract.KindCritique, contract.KindConflict,
		contract.KindSurgery, contract.KindReview, contract.KindForgeReview, contract.KindApproval, contract.KindCheckpoint,
		contract.KindLanding, contract.KindMRWatch, contract.KindRemnant, contract.KindPivot} {
		needs[k] = true
	}
	for _, k := range []contract.Kind{contract.KindInitiative, contract.KindErrand, contract.KindLatch, contract.KindDiscussion,
		contract.KindCheckup, contract.KindSpec, contract.KindRollback, contract.KindSignal} {
		needs[k] = false
	}
	refusedSomewhere := map[contract.Kind]bool{}
	for kind, need := range needs {
		for _, c := range []struct {
			stamp string
			sync  bool
		}{{"me", true}, {"other", true}, {"", true}, {"me", false}, {"other", false}, {"", false}} {
			t.Cleanup(bd.PinSyncRemote(c.sync))
			cont := mk("c", contract.KindCheckpoint, "open", "kind:checkpoint")
			cont.Container = true
			if c.stamp != "" {
				cont.Labels = append(cont.Labels, "device:"+c.stamp)
			}
			b := child(cont, "b", kind, "open")
			switch registry.BranchOf(kind) {
			case registry.BranchSelf:
				b = cont
				b.Kind = kind
			case registry.BranchHost:
				b.Parent = ""
			}
			view := fakeView{beads: map[string]bd.Bead{"c": cont}}
			v, err := Judge(b, ModeRunNow, []bd.Bead{b}, Inputs{Device: "me"}, view)
			if err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
			got := v.Cause == CauseBranchOnDevice
			if got && (!need || c.stamp != "other" || !c.sync || v.Device != "other") {
				t.Errorf("%s stamp=%q sync=%v: refused %+v", kind, c.stamp, c.sync, v)
			}
			if got {
				refusedSomewhere[kind] = true
			}
		}
	}
	// the candidate kinds Judge reaches the Device leg for are all refused where D9 says
	for _, k := range []contract.Kind{contract.KindBuild, contract.KindCritique, contract.KindConflict, contract.KindReview,
		contract.KindForgeReview, contract.KindResearch, contract.KindChartConflict, contract.KindLanding, contract.KindMRWatch,
		contract.KindChart, contract.KindCheckpoint} {
		if !refusedSomewhere[k] {
			t.Errorf("%s is never refused under another Device's stamp", k)
		}
	}
}
