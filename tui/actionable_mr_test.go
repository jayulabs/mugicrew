package tui

import (
	"errors"
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
)

// pinMR pins the reader to land strategy name (err when non-nil) and its event-log read to
// log, counting the reads.
func pinMR(t *testing.T, name string, err error, log func([]string) ([]eventlog.Event, error)) *[][]string {
	t.Helper()
	pinActionable(t, nil)
	oLand, oLog := readLandStrategy, readLandLog
	t.Cleanup(func() { readLandStrategy, readLandLog = oLand, oLog })
	readLandStrategy = func() (string, error) { return name, err }
	var calls [][]string
	readLandLog = func(ids []string) ([]eventlog.Event, error) {
		calls = append(calls, ids)
		return log(ids)
	}
	return &calls
}

func noLog([]string) ([]eventlog.Event, error) { return nil, nil }

// mrFixture: an open Checkpoint cp with a Landing and a Watch, a nested-repo Checkpoint cn, a
// Chart ch with a Watch, and a closed Checkpoint cc whose Watch is closing out.
func mrFixture() []bd.Bead {
	cp, w := contract.KindCheckpoint, contract.KindMRWatch
	return []bd.Bead{
		dbead("cp", cp, "open", "", 1, isContainer),
		dbead("cn", cp, "open", "", 2, isContainer, labeled("context:web")),
		dbead("ch", contract.KindChart, "open", "", 3),
		dbead("cc", cp, "closed", "", 4),
		dbead("ln", contract.KindLanding, "open", "cp", 1, described("MR: !7\nMR status: mergeable")),
		dbead("w1", w, "open", "cp", 1, described("MR: !7\nMR link: https://gl.example/g/p/-/merge_requests/7")),
		dbead("w2", w, "open", "cn", 1, described("MR: g/web!9")),
		dbead("w3", w, "open", "ch", 1, described("MR: !11")),
		dbead("w4", w, "open", "ch", 2),
		dbead("wc", w, "open", "cc", 1, described("MR: !3\nClose-outs due: 2\nClose-outs failing: 1")),
	}
}

func TestActionableMergeRequestsEqualTheTabsRows(t *testing.T) {
	graph(t).Seed(mrFixture()...)
	pinMR(t, git.LandStrategyGitlab, nil, noLog)
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	beads, err := defaultBeadSet()
	if err != nil {
		t.Fatal(err)
	}
	g := graphData{beads: beads, idx: newSnapIndex(beads), landName: git.LandStrategyGitlab}
	var want []string
	for _, k := range []contract.Kind{contract.KindChart, contract.KindCheckpoint} {
		rows, _ := g.mrRows(k)
		for _, r := range rows {
			want = append(want, r.b.ID)
		}
	}
	var got []string
	by := map[string]MRRow{}
	for _, r := range rep.MergeRequests {
		got = append(got, r.ID)
		by[r.ID] = r
	}
	if !slices.Equal(got, want) || len(want) != 5 {
		t.Fatalf("merge_requests = %v, want the tabs' %v (5 rows)", got, want)
	}
	if got[0] != "w3" || got[1] != "w4" {
		t.Errorf("Defog's rows must come first: %v", got)
	}
	if r := by["w2"]; r.MR == nil || *r.MR != "web!9" || r.Container.Kind != "checkpoint" || r.URL != nil {
		t.Errorf("nested row = %+v, want the path-qualified ref, no url", r)
	}
	if r := by["w1"]; r.URL == nil || *r.URL != "https://gl.example/g/p/-/merge_requests/7" || r.Status == nil || *r.Status != mrStatusWord["mergeable"] {
		t.Errorf("w1 = %+v", r)
	}
	if r := by["wc"]; r.Container.ID != "cc" || r.Status == nil || *r.Status != "closing out" || r.Due == nil || *r.Due != 2 || r.Failing == nil || *r.Failing != 1 {
		t.Errorf("closed-container row = %+v, want closing out with 2 due, 1 failing", r)
	}
	if r := by["w3"]; r.Due != nil || r.Failing != nil {
		t.Errorf("a row that is not closing out carries counts: %+v", r)
	}
	if r := by["w4"]; r.MR != nil || r.Status != nil {
		t.Errorf("w4 = %+v, want no ref and no status", r)
	}
}

func TestActionableRetryingLandingReadsStabilizingFromTheLog(t *testing.T) {
	graph(t).Seed(mrFixture()...)
	calls := pinMR(t, git.LandStrategyGitlab, nil, func([]string) ([]eventlog.Event, error) {
		return []eventlog.Event{{Msg: "land.failed", Bead: "ln"}}, nil
	})
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || !slices.Equal((*calls)[0], []string{"ln"}) {
		t.Fatalf("log reads = %v, want one read of the Landing ln", *calls)
	}
	for _, r := range rep.MergeRequests {
		if r.ID == "w1" && (r.Status == nil || *r.Status != "stabilizing") {
			t.Errorf("w1 status = %v, want stabilizing", r.Status)
		}
	}
}

func TestActionableWithoutALandingNeverReadsTheLog(t *testing.T) {
	beads := slices.DeleteFunc(mrFixture(), func(b bd.Bead) bool { return b.ID == "ln" })
	graph(t).Seed(beads...)
	calls := pinMR(t, git.LandStrategyGitlab, nil, noLog)
	if _, err := Actionable(); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("log read %v with no open Landing", *calls)
	}
}

func TestActionableFailedLogReadFailsTheReader(t *testing.T) {
	graph(t).Seed(mrFixture()...)
	pinMR(t, git.LandStrategyGitlab, nil, func([]string) ([]eventlog.Event, error) { return nil, errors.New("log boom") })
	if _, err := Actionable(); err == nil {
		t.Fatal("a failed log read gave a Report")
	}
}

func TestActionableOutsideGitlabHasNoMergeRequestsAndNeverReadsTheLog(t *testing.T) {
	for _, c := range []struct {
		name    string
		err     error
		wantErr bool
	}{{"local", nil, false}, {"push", nil, false}, {"", errors.New("bad strategy"), true}} {
		t.Run(c.name+"/"+map[bool]string{true: "unusable", false: "usable"}[c.wantErr], func(t *testing.T) {
			graph(t).Seed(mrFixture()...)
			calls := pinMR(t, c.name, c.err, noLog)
			rep, err := Actionable()
			if err != nil {
				t.Fatal(err)
			}
			if rep.MergeRequests == nil || len(rep.MergeRequests) != 0 {
				t.Errorf("merge_requests = %#v, want []", rep.MergeRequests)
			}
			if len(*calls) != 0 {
				t.Errorf("log read %v", *calls)
			}
			if c.wantErr != (rep.LandError != nil) || c.wantErr != (rep.LandStrategy == nil) {
				t.Errorf("land_strategy %v land_error %v", rep.LandStrategy, rep.LandError)
			}
		})
	}
}

// Under push (ADR 0456) no Merge Request is opened, so an open MR Watch under a Checkpoint with
// an open Landing yields no row and no event-log read (ADR 0457 §5).
func TestActionablePushReadsAsLocalWithAnOpenWatchAndLanding(t *testing.T) {
	graph(t).Seed(mrFixture()...)
	calls := pinMR(t, git.LandStrategyPush, nil, noLog)
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	if rep.LandStrategy == nil || *rep.LandStrategy != git.LandStrategyPush {
		t.Errorf("land_strategy = %v, want push", rep.LandStrategy)
	}
	if rep.LandError != nil {
		t.Errorf("land_error = %v, want none", *rep.LandError)
	}
	if rep.MergeRequests == nil || len(rep.MergeRequests) != 0 {
		t.Errorf("merge_requests = %#v, want []", rep.MergeRequests)
	}
	if len(*calls) != 0 {
		t.Errorf("event log read %v under push", *calls)
	}
}
