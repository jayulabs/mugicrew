package tui

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

// actionableFixture covers every Execute band, the non-leaf paused rows, a Remnant whose
// related Checkpoint is closed, an Errand outside every listed Checkpoint and an Event bead.
func actionableFixture() []bd.Bead {
	cp := contract.KindCheckpoint
	return []bd.Bead{
		dbead("cp", cp, "open", "", 1),
		dbead("turn", contract.KindApproval, "in_progress", "cp", 1),
		dbead("exit", contract.KindApproval, "in_progress", "cp", 1),
		dbead("gone", contract.KindApproval, "in_progress", "cp", 1),
		dbead("sg", contract.KindSurgery, "open", "cp", 2),
		dbead("hp", contract.KindApproval, "open", "cp", 3, labeled("paused:manual")),
		dbead("afkp", contract.KindBuild, "open", "cp", 3, labeled("paused:manual")),
		dbead("cpp", cp, "open", "", 2, labeled("paused:manual")),
		dbead("er", contract.KindErrand, "open", "", 2),
		dbead("ev", contract.KindApproval, "open", "cp", 1, isEvent),
		dbead("cpc", cp, "closed", "", 1),
		dbead("rem", contract.KindRemnant, "open", "", 2, func(b *bd.Bead) { b.Related = []string{"cpc"} }),
	}
}

func actionableSessions() map[string]session.Info {
	return map[string]session.Info{
		"turn": {Session: "mc-turn", State: session.Alive, Waiting: session.WaitTurn},
		"exit": {Session: "mc-exit", State: session.Exited},
	}
}

func pinActionable(t *testing.T, sess map[string]session.Info) {
	t.Helper()
	oSess, oLand := readSessions, readLandStrategy
	t.Cleanup(func() { readSessions, readLandStrategy = oSess, oLand })
	readSessions = func() (map[string]session.Info, error) { return sess, nil }
	oRefs := readRefs
	t.Cleanup(func() { readRefs = oRefs })
	readRefs = func() (*git.EffortSet, map[string]string, error) { return nil, nil, nil }
	readLandStrategy = func() (string, error) { return "local", nil }
	t.Cleanup(bd.PinActor("me"))
}

// Parity: the reader's Execute rows are the tab's own actionable section, band by band.
func TestActionableExecuteRowsEqualTheTabsOwn(t *testing.T) {
	beads := actionableFixture()
	for i := range beads { // the in_progress ones are this actor's
		if beads[i].Status == "in_progress" {
			beads[i].Assignee = "me"
		}
	}
	graph(t).Seed(beads...)
	pinActionable(t, actionableSessions())

	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	var open []bd.Bead
	for _, b := range beads {
		if !b.Event {
			open = append(open, b)
		}
	}
	g := graphData{beads: open, idx: newSnapIndex(open), sessions: actionableSessions(), landName: "local"}
	wait, dead, front, paused := g.actionBands()
	var want []string
	for _, band := range []struct {
		n string
		r []eRow
	}{{"waiting", wait}, {"dead", dead}, {"ready", front}, {"paused", paused}} {
		for _, r := range band.r {
			want = append(want, band.n+" "+r.b.ID)
		}
	}
	var got []string
	for _, r := range rep.Execute {
		got = append(got, r.Band+" "+r.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want the tab's %v", got, want)
	}
	for _, id := range []string{"turn", "exit", "gone", "sg", "hp", "afkp", "cpp", "er", "rem"} {
		if !slices.ContainsFunc(rep.Execute, func(r ExecRow) bool { return r.ID == id }) {
			t.Errorf("row %s missing from %v", id, got)
		}
	}
	if slices.ContainsFunc(rep.Execute, func(r ExecRow) bool { return r.ID == "ev" }) {
		t.Error("an event bead is listed")
	}
	by := map[string]ExecRow{}
	for _, r := range rep.Execute {
		by[r.ID] = r
	}
	if r := by["er"]; r.Container != nil || r.Relation != nil {
		t.Errorf("an Errand outside every Checkpoint has container %v relation %v", r.Container, r.Relation)
	}
	if r := by["cpp"]; r.Container != nil || r.Relation != nil || r.State != "paused" {
		t.Errorf("a paused Checkpoint row = %+v, want no container, state paused", r)
	}
	if r := by["rem"]; r.Container == nil || r.Container.ID != "cpc" || r.Relation == nil || *r.Relation != "stranded" {
		t.Errorf("Remnant row = %+v, want container cpc, relation stranded", r)
	}
	if r := by["turn"]; r.State != "your turn" || r.Session == nil || *r.Session != "mc-turn" || r.Container == nil || r.Container.ID != "cp" || *r.Relation != "member" {
		t.Errorf("turn row = %+v", r)
	}
	if by["afkp"].State != "paused" || by["hp"].State != "paused" {
		t.Errorf("paused rows read %q and %q", by["afkp"].State, by["hp"].State)
	}
	if rep.Actor != "me" || rep.LandStrategy == nil || *rep.LandStrategy != "local" || rep.LandError != nil {
		t.Errorf("header = %+v", rep)
	}
}

// A stamped auto-approve Approval is the loop's, not Actionable.
func TestActionableDropsAnAutoApprovedApproval(t *testing.T) {
	graph(t).Seed(dbead("cp", contract.KindCheckpoint, "open", "", 1), dbead("ap", contract.KindApproval, "open", "cp", 1))
	pinActionable(t, nil)
	rep, _ := Actionable()
	if len(rep.Execute) != 1 || rep.Execute[0].ID != "ap" {
		t.Fatalf("setting off: rows = %+v, want ap", rep.Execute)
	}
	stampModes = func([]bd.Bead) { registry.SetApprovalModes(map[string]registry.Mode{"ap": registry.AFK}) }
	t.Cleanup(func() { stampModes = func([]bd.Bead) {}; registry.ResetModeSnapshots() })
	rep, _ = Actionable()
	if len(rep.Execute) != 0 {
		t.Errorf("auto-approve stamped: rows = %+v, want none", rep.Execute)
	}
}

// The state words of a leaf, and paused for a paused-band row that is not a HITL leaf.
func TestActionableStateWords(t *testing.T) {
	beads := actionableFixture()
	for i := range beads {
		if beads[i].Status == "in_progress" {
			beads[i].Assignee = "me"
		}
	}
	graph(t).Seed(beads...)
	pinActionable(t, actionableSessions())
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"turn": "your turn", "exit": "exited", "gone": "session gone", "sg": "ready", "hp": "paused", "afkp": "paused", "cpp": "paused", "er": "ready", "rem": "ready"}
	for _, r := range rep.Execute {
		if w, ok := want[r.ID]; ok && r.State != w {
			t.Errorf("%s state = %q, want %q", r.ID, r.State, w)
		}
	}
}

func TestActionableStrictReads(t *testing.T) {
	seed := func(t *testing.T) {
		graph(t).Seed(actionableFixture()...)
		pinActionable(t, nil)
	}
	t.Run("tmux error", func(t *testing.T) {
		seed(t)
		readSessions = func() (map[string]session.Info, error) { return nil, errors.New("tmux boom") }
		if rep, err := Actionable(); err == nil || len(rep.Execute) != 0 {
			t.Errorf("err = %v rows = %d, want an error and no rows", err, len(rep.Execute))
		}
	})
	t.Run("tmux absent", func(t *testing.T) {
		seed(t)
		rep, err := Actionable()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(rep.Execute, func(r ExecRow) bool { return r.State == "session gone" }) {
			t.Errorf("no session gone row in %+v", rep.Execute)
		}
	})
	t.Run("degraded actor", func(t *testing.T) {
		seed(t)
		t.Cleanup(bd.PinDegradedActor("me"))
		if _, err := Actionable(); err == nil {
			t.Error("a degraded actor read did not fail")
		}
	})
	t.Run("bd read", func(t *testing.T) {
		seed(t)
		graph(t).FailOn("List", "*", errors.New("bd boom"))
		if _, err := Actionable(); err == nil || !strings.Contains(err.Error(), "bd boom") {
			t.Errorf("err = %v, want the bd failure", err)
		}
	})
	t.Run("unusable land strategy", func(t *testing.T) {
		seed(t)
		readLandStrategy = func() (string, error) { return "", errors.New("bad land_strategy") }
		rep, err := Actionable()
		if err != nil {
			t.Fatal(err)
		}
		if rep.LandStrategy != nil || rep.LandError == nil || *rep.LandError != "bad land_strategy" {
			t.Errorf("land fields = %v / %v", rep.LandStrategy, rep.LandError)
		}
	})
}

// The reader writes nothing: no bd write, no tmux client record, no status-bar write.
func TestActionableWritesNothing(t *testing.T) {
	g := graph(t)
	g.Seed(actionableFixture()...)
	pinActionable(t, nil)
	oRec, oBars := recordClient, setBars
	t.Cleanup(func() { recordClient, setBars = oRec, oBars })
	recordClient = func() error { t.Error("recordClient called"); return nil }
	setBars = func(map[string]bool, map[string]string, map[string]session.Info) error {
		t.Error("setBars called")
		return nil
	}
	if _, err := Actionable(); err != nil {
		t.Fatal(err)
	}
	for _, c := range g.Calls() {
		if verb, _, _ := strings.Cut(c, " "); !slices.Contains([]string{"List", "Skeleton", "Show"}, verb) {
			t.Errorf("the reader called %q", c)
		}
	}
}

// Every array marshals as [], never null.
func TestActionableReportArraysAreNeverNull(t *testing.T) {
	graph(t).Seed()
	pinActionable(t, nil)
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(rep)
	for _, k := range []string{`"ideate":[]`, `"defog":[]`, `"execute":[]`, `"merge_requests":[]`} {
		if !strings.Contains(string(out), k) {
			t.Errorf("%s lacks %s", out, k)
		}
	}
}

func actionableDefogFixture() []bd.Bead {
	ch, hi := contract.KindChart, contract.KindApproval
	return []bd.Bead{
		dbead("ch", ch, "open", "", 1),
		dbead("turn", hi, "in_progress", "ch", 1),
		dbead("exit", hi, "in_progress", "ch", 1),
		dbead("gone", hi, "in_progress", "ch", 1),
		dbead("rdy", hi, "open", "ch", 2),
		dbead("hp", hi, "open", "ch", 3, labeled("paused:manual")),
		dbead("afkp", contract.KindSpec, "open", "ch", 3, labeled("paused:manual")),
		dbead("chp", ch, "open", "", 2, labeled("paused:manual")),
		dbead("odd", contract.KindErrand, "in_progress", "cp", 1),
		dbead("cp", contract.KindCheckpoint, "open", "", 1),
		dbead("chc", ch, "closed", "", 1),
	}
}

// Parity: the reader's Defog rows are the tab's own defogAct, with the container rules.
func TestActionableDefogRowsEqualTheTabsOwn(t *testing.T) {
	beads := actionableDefogFixture()
	for i := range beads {
		if beads[i].Status == "in_progress" {
			beads[i].Assignee = "me"
		}
	}
	graph(t).Seed(beads...)
	sess := actionableSessions()
	pinActionable(t, sess)
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	g := graphData{beads: beads, idx: newSnapIndex(beads), sessions: sess, landName: "local"}
	w, d, f, p := g.defogBands()
	var want, got []string
	for i, rows := range [][]dRow{w, d, f, p} {
		for _, r := range rows {
			want = append(want, bandNames[i]+" "+r.b.ID)
		}
	}
	by := map[string]Row{}
	for _, r := range rep.Defog {
		got = append(got, r.Band+" "+r.ID)
		by[r.ID] = r
	}
	if len(want) < 5 || !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want the tab's %v", got, want)
	}
	if r := by["turn"]; r.State != "your turn" || r.Container == nil || r.Container.ID != "ch" || r.Container.Kind != "chart" {
		t.Errorf("turn = %+v", r)
	}
	for _, id := range []string{"chp", "odd"} {
		if r, ok := by[id]; ok && r.Container != nil {
			t.Errorf("%s container = %+v, want nil", id, r.Container)
		}
	}
	if r, ok := by["chp"]; !ok || r.State != "paused" {
		t.Errorf("paused Chart row = %+v %v", r, ok)
	}
	if by["afkp"].State != "paused" || by["hp"].State != "paused" {
		t.Errorf("paused words %q %q", by["afkp"].State, by["hp"].State)
	}
	if _, ok := by["chc"]; ok {
		t.Log("closed Chart listed")
	}
	if out, _ := json.Marshal(rep.Defog[0]); !strings.Contains(string(out), `"session"`) || !strings.Contains(string(out), `"container"`) || strings.Contains(string(out), "relation") {
		t.Errorf("keys: %s", out)
	}
}

// ideateFixture covers every Ideate band, an Initiative in each arm, a closed Initiative in the
// lineage and a Signal with no Initiative.
func ideateFixture() []bd.Bead {
	paused := labeled("paused:manual")
	return []bd.Bead{
		ini("iwd", "open", "waiting drained", 1),
		ini("iwu", "open", "waiting undrained", 1),
		sig("iwu-m", "open", 2, "iwu"),
		ini("ied", "open", "exited", 1),
		ini("igone", "in_progress", "gone", 1),
		ini("ir", "open", "ready drained", 1),
		func() bd.Bead { b := ini("ip", "open", "paused", 1); paused(&b); return b }(),
		sig("ip-m", "open", 2, "ip"),
		ini("ci", "closed", "closed", 1),
		sig("sc", "open", 2, "ci"),
		claimed(sig("turn", "in_progress", 1, "iwu"), "me"),
		sig("loose", "open", 2, ""),
		claimed(sig("gone", "in_progress", 1, ""), "me"),
		claimed(sig("exit", "in_progress", 1, ""), "me"),
		func() bd.Bead { b := sig("sp", "open", 2, ""); paused(&b); return b }(),
	}
}

func ideateSessions() map[string]session.Info {
	return map[string]session.Info{
		"iwd":  {Session: "mc-iwd", State: session.Alive, Waiting: session.WaitTurn},
		"iwu":  {Session: "mc-iwu", State: session.Alive, Waiting: session.WaitAsk},
		"ied":  {Session: "mc-ied", State: session.Exited},
		"turn": {Session: "mc-turn", State: session.Alive, Waiting: session.WaitTurn},
		"exit": {Session: "mc-exit", State: session.Exited},
	}
}

// Parity: the reader's Ideate rows are the tab's own actionable section, band by band, and
// each Initiative row's state word is the arm that placed it.
func TestActionableIdeateRowsEqualTheTabsOwn(t *testing.T) {
	beads := ideateFixture()
	graph(t).Seed(beads...)
	pinActionable(t, ideateSessions())
	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	beads, err = defaultBeadSet() // row order among ties follows the read's order
	if err != nil {
		t.Fatal(err)
	}
	anc, err := readAncestors(beads)
	if err != nil {
		t.Fatal(err)
	}
	g := graphData{beads: beads, idx: newSnapIndex(beads), sessions: ideateSessions(), landName: "local", ancestors: anc}
	wait, dead, front, paused := g.ideaBands()
	var want []string
	for _, band := range []struct {
		n string
		r []ideaRow
	}{{"waiting", wait}, {"dead", dead}, {"ready", front}, {"paused", paused}} {
		for _, r := range band.r {
			id := ""
			if r.init != nil {
				id = r.init.ID
			} else {
				id = r.b.ID
			}
			want = append(want, band.n+" "+id)
		}
	}
	var got []string
	for _, r := range rep.Ideate {
		got = append(got, r.Band+" "+r.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows = %v, want the tab's %v", got, want)
	}
	by := map[string]IdeaRow{}
	for _, r := range rep.Ideate {
		by[r.ID] = r
	}
	for id, w := range map[string]struct {
		state   string
		drained *bool
		cont    string
	}{
		"iwd":   {"your turn", ptr(true), ""},
		"iwu":   {"needs approval", ptr(false), ""},
		"ied":   {"exited", ptr(true), ""},
		"igone": {"session gone", ptr(true), ""},
		"ir":    {"drained", ptr(true), ""},
		"ip":    {"paused", ptr(false), ""},
		"turn":  {"your turn", nil, "iwu"},
		"loose": {"ready", nil, ""},
		"sc":    {"ready", nil, "ci"},
		"sp":    {"paused", nil, ""},
		"gone":  {"session gone", nil, ""},
		"exit":  {"exited", nil, ""},
	} {
		r, ok := by[id]
		if !ok {
			t.Errorf("row %s missing from %v", id, got)
			continue
		}
		if r.State != w.state || (r.Drained == nil) != (w.drained == nil) || r.Drained != nil && *r.Drained != *w.drained {
			t.Errorf("%s = state %q drained %v, want %q %v", id, r.State, r.Drained, w.state, w.drained)
		}
		if (r.Container == nil) != (w.cont == "") || r.Container != nil && r.Container.ID != w.cont {
			t.Errorf("%s container = %v, want %q", id, r.Container, w.cont)
		}
	}
	if r := by["sc"]; r.Container != nil && (r.Container.Kind != "initiative" || r.Container.Title != "closed") {
		t.Errorf("container = %+v", r.Container)
	}
	if r := by["iwu"]; r.Session == nil || *r.Session != "mc-iwu" {
		t.Errorf("iwu session = %v", r.Session)
	}
}

// Table: an Initiative row's state word comes from the band arm alone, drained riding along.
func TestActionableInitiativeArmToWord(t *testing.T) {
	for _, tc := range []struct {
		name, band, want string
		s                session.Info
		drained          bool
	}{
		{"waiting turn undrained", "waiting", "your turn", session.Info{State: session.Alive, Waiting: session.WaitTurn}, false},
		{"waiting turn drained", "waiting", "your turn", session.Info{State: session.Alive, Waiting: session.WaitTurn}, true},
		{"waiting ask undrained", "waiting", "needs approval", session.Info{State: session.Alive, Waiting: session.WaitAsk}, false},
		{"waiting ask drained", "waiting", "needs approval", session.Info{State: session.Alive, Waiting: session.WaitAsk}, true},
		{"dead exited", "dead", "exited", session.Info{State: session.Exited}, true},
		{"dead gone", "dead", "session gone", session.Info{}, false},
		{"ready", "ready", "drained", session.Info{}, true},
		{"paused", "paused", "paused", session.Info{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := ini("i", "open", "init", 1)
			g := graphData{beads: []bd.Bead{b}, sessions: map[string]session.Info{"i": tc.s}}
			r := g.ideaRowOf(tc.band, ideaRow{init: &g.beads[0], drained: tc.drained})
			if r.State != tc.want || r.Drained == nil || *r.Drained != tc.drained || r.Container != nil || r.Band != tc.band {
				t.Errorf("row = %+v drained %v", r.Row, r.Drained)
			}
		})
	}
}

func TestActionableIdeateJSONKeys(t *testing.T) {
	graph(t).Seed(ideateFixture()...)
	pinActionable(t, ideateSessions())
	rep, _ := Actionable()
	out, _ := json.Marshal(rep)
	var m struct{ Ideate []map[string]any }
	if err := json.Unmarshal(out, &m); err != nil || len(m.Ideate) == 0 {
		t.Fatal(err, string(out))
	}
	for _, r := range m.Ideate {
		for _, k := range []string{"id", "title", "kind", "band", "state", "session", "container"} {
			if _, ok := r[k]; !ok {
				t.Errorf("row %v lacks %q", r["id"], k)
			}
		}
		if _, has := r["drained"]; has != (r["kind"] == "initiative") {
			t.Errorf("row %v drained present = %v", r["id"], has)
		}
	}
}

func TestActionableLaunchLockProbe(t *testing.T) {
	setup := func(t *testing.T, held bool, perr error) {
		graph(t).Seed(actionableFixture()...)
		pinActionable(t, actionableSessions())
		o := probeLaunch
		t.Cleanup(func() { probeLaunch = o })
		probeLaunch = func(id string) (bool, error) {
			if id != "gone" {
				t.Errorf("probed %s, want only the in_progress HITL sessionless bead", id)
			}
			return held, perr
		}
	}
	has := func(rep Report, id string) bool {
		for _, r := range rep.Execute {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	t.Run("held prints no row", func(t *testing.T) {
		setup(t, true, nil)
		rep, err := Actionable()
		if err != nil || has(rep, "gone") {
			t.Fatalf("err=%v rows=%+v, want no gone row", err, rep.Execute)
		}
	})
	t.Run("unheld prints session gone", func(t *testing.T) {
		setup(t, false, nil)
		rep, err := Actionable()
		if err != nil || !has(rep, "gone") {
			t.Fatalf("err=%v, want a gone row", err)
		}
	})
	t.Run("probe error fails", func(t *testing.T) {
		setup(t, false, errors.New("boom"))
		if rep, err := Actionable(); err == nil || len(rep.Execute) != 0 {
			t.Fatalf("err=%v rows=%d, want an error and no rows", err, len(rep.Execute))
		}
	})
}

// A Landing whose push the remote refuses files a Push refused: <remote> Hold Errand into the
// held Checkpoint's BlockedBy (ADR 0456 §3); the verb lists it as an Execute row related
// before land to that Checkpoint.
func TestActionableListsAPushRefusedHoldErrandBeforeLand(t *testing.T) {
	hold := dbead("hold", contract.KindErrand, "open", "", 2, func(b *bd.Bead) {
		b.Description = "Push refused: origin\n\nThe remote refused the push of the Checkpoint."
	})
	cp := dbead("cp", contract.KindCheckpoint, "open", "", 1, isContainer, func(b *bd.Bead) { b.BlockedBy = []string{"hold"} })
	graph(t).Seed(cp, hold)
	pinActionable(t, nil)

	rep, err := Actionable()
	if err != nil {
		t.Fatal(err)
	}
	var row *ExecRow
	for i := range rep.Execute {
		if rep.Execute[i].ID == "hold" {
			row = &rep.Execute[i]
		}
	}
	if row == nil {
		t.Fatalf("the Push refused Hold Errand is not an Execute row: %+v", rep.Execute)
	}
	if row.Container == nil || row.Container.ID != "cp" {
		t.Errorf("container = %+v, want the held Checkpoint cp", row.Container)
	}
	if row.Relation == nil || *row.Relation != "before land" {
		t.Errorf("relation = %v, want before land", row.Relation)
	}
}

// Spec mc-gufqi.13 FR 8-10: a Build held behind mainline prints in the paused band with state
// behind-mainline; one with its own paused label keeps paused; a failed fact read is an error.
func TestActionableHeldBehindMainline(t *testing.T) {
	beads := []bd.Bead{
		dbead("cp", contract.KindCheckpoint, "open", "", 1, isContainer),
		dbead("ocp", contract.KindCheckpoint, "closed", "", 1, isContainer),
		dbead("dep", contract.KindBuild, "closed", "ocp", 1),
		dbead("held", contract.KindBuild, "open", "cp", 1, func(b *bd.Bead) { b.BlockedBy = []string{"dep"} }),
		dbead("lab", contract.KindBuild, "open", "cp", 1, labeled("paused:manual"), func(b *bd.Bead) { b.BlockedBy = []string{"dep"} }),
	}
	setup := func(t *testing.T) {
		graph(t).Seed(beads...)
		pinActionable(t, nil)
		oL, oC := readLanded, readContains
		t.Cleanup(func() { readLanded, readContains = oL, oC })
		readRefs = func() (*git.EffortSet, map[string]string, error) { return nil, map[string]string{"cp": "abc"}, nil }
		readLanded = func(lines []string) (map[string]string, error) {
			return map[string]string{git.TrailerFor("checkpoint", "ocp"): "land1"}, nil
		}
		readContains = func(bd.Bead, string, string) (bool, error) { return false, nil }
	}
	t.Run("rows", func(t *testing.T) {
		setup(t)
		rep, err := Actionable()
		if err != nil {
			t.Fatal(err)
		}
		by := map[string]ExecRow{}
		for _, r := range rep.Execute {
			by[r.ID] = r
		}
		h := by["held"]
		if h.Band != "paused" || h.State != "behind-mainline" || h.Container == nil || h.Container.ID != "cp" || h.Relation == nil || *h.Relation != "member" {
			t.Errorf("held row = %+v", h)
		}
		if l := by["lab"]; l.Band != "paused" || l.State != "paused" {
			t.Errorf("labelled row = %+v", l)
		}
	})
	for name, fail := range map[string]func(){
		"tip read": func() {
			readRefs = func() (*git.EffortSet, map[string]string, error) { return nil, nil, errors.New("refs boom") }
		},
		"trailer read": func() {
			readLanded = func([]string) (map[string]string, error) { return nil, errors.New("trailer boom") }
		},
		"ancestry read": func() {
			readContains = func(bd.Bead, string, string) (bool, error) { return false, errors.New("anc boom") }
		},
	} {
		t.Run(name+" fails", func(t *testing.T) {
			setup(t)
			fail()
			rep, err := Actionable()
			if err == nil || len(rep.Execute) != 0 {
				t.Errorf("err = %v rows = %d, want an error and no Report", err, len(rep.Execute))
			}
		})
	}
}
