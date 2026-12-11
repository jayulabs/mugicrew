package tui

import (
	"slices"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bddirect"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/session"
)

// slowRig is a TUI whose gate reads a fake direct source: a closed Initiative "z" is in the
// default set, so every slow read returns it.
func slowRig(t *testing.T) (m Model, src *gateSrc, now *time.Time) {
	t.Helper()
	graph(t).Seed(bd.Bead{ID: "fallback", Status: "closed", Kind: contract.KindInitiative}) // what bd would answer
	src = &gateSrc{probe: "h1", beads: map[string]bd.Bead{}}
	src.skel = bd.Skeleton{Beads: []bd.SkeletonBead{{ID: "z", Kind: contract.KindInitiative, Status: "closed", Type: "epic"}}}
	src.beads["z"] = lineage("z")
	var warns []string
	installGate(t, src, &warns)
	at := time.Now()
	now = &at
	gate.Now = func() time.Time { return *now }
	m = sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow()) // startup
	return m, src, now
}

// A slow read runs only after a probe change since the last one, and at most once per 60 s; a
// change inside the spacing runs once the spacing is up; no change, no slow read (FR14).
func TestSlowTierRunsOnlyAfterAProbeChangeSpacedSixtySeconds(t *testing.T) {
	m, src, now := slowRig(t)
	if src.slowReads != 1 || !slices.Contains(ids(m.beads), "z") {
		t.Fatalf("startup: slow reads %d, beads %v", src.slowReads, ids(m.beads))
	}
	tick := func() {
		m = runLoad(t, m, m.loadTier(m.slowDue()))
	}
	src.probe = "h2"
	*now = now.Add(time.Second)
	tick() // the hot read sees the change
	tick()
	if src.slowReads != 1 {
		t.Errorf("a change inside the spacing ran a slow read: %d", src.slowReads)
	}
	*now = now.Add(bddirect.SlowSpacing)
	tick()
	if src.slowReads != 2 {
		t.Errorf("the pending change ran %d slow reads, want 2 in all", src.slowReads)
	}
	*now = now.Add(10 * time.Minute)
	tick()
	if src.slowReads != 2 {
		t.Errorf("a slow read ran with nothing pending: %d", src.slowReads)
	}
	if n := callsOf(t, "List"); n != 0 {
		t.Errorf("bd was asked %d list reads on the direct slow tier", n)
	}
}

// The on-demand triggers force a slow read whatever the spacing and the probe (FR17).
func TestOnDemandForcesASlowRead(t *testing.T) {
	m, src, _ := slowRig(t)
	m, cmd := send(t, m, tea.KeyMsg{Type: tea.KeyF5})
	for _, msg := range flatten(cmd()) {
		m, _ = send(t, m, msg)
	}
	if src.slowReads != 2 {
		t.Errorf("F5: %d slow reads, want 2", src.slowReads)
	}
	m, cmd = send(t, m, runeKey("4")) // Graph entry
	m = runLoad(t, m, cmd)
	if src.slowReads != 3 {
		t.Errorf("Graph entry: %d slow reads, want 3", src.slowReads)
	}
}

// Beads aged out of the 24 h windows leave on the TUI's own clock with no read (FR15).
func TestAgeOutDropsBeadsWithNoRead(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	seam(t, &clock, func() time.Time { return at })
	m, src, _ := slowRig(t)
	// A Chart finished 1 h ago is in the default set for 23 more hours.
	src.skel.Beads = append(src.skel.Beads, bd.SkeletonBead{ID: "ch", Kind: contract.KindChart, Status: "closed", Type: "epic", Closed: at.Add(-time.Hour)})
	src.beads["ch"] = bd.Bead{ID: "ch", Status: "closed", Kind: contract.KindChart}
	m = runLoad(t, m, m.loadSlow())
	if !slices.Contains(ids(m.beads), "ch") {
		t.Fatalf("beads %v, want the recent Chart", ids(m.beads))
	}
	reads := src.slowReads
	at = at.Add(22 * time.Hour)
	m = runLoad(t, m, m.load())
	if !slices.Contains(ids(m.beads), "ch") {
		t.Errorf("23 h old: beads %v, want the Chart still", ids(m.beads))
	}
	at = at.Add(2 * time.Hour)
	m = runLoad(t, m, m.load())
	if slices.Contains(ids(m.beads), "ch") || !slices.Contains(ids(m.beads), "z") {
		t.Errorf("25 h old: beads %v, want the Chart aged out and the Initiative kept", ids(m.beads))
	}
	if src.slowReads != reads || len(src.byIDReads) != 0 {
		t.Errorf("age-out read: slow %d→%d, by id %v", reads, src.slowReads, src.byIDReads)
	}
}

// A bead a session claims that the TUI does not hold is read at once by id, not at the next
// slow read (FR16).
func TestClaimOfAnUnheldBeadReadsItByID(t *testing.T) {
	m, src, _ := slowRig(t)
	src.beads["h"] = bd.Bead{ID: "h", Status: "closed"}
	seam(t, &readSessions, func() (map[string]session.Info, error) {
		return map[string]session.Info{"h": {State: session.Alive}}, nil
	})
	reads := src.slowReads
	m = runLoad(t, m, m.load())
	if !slices.Equal(src.byIDReads[len(src.byIDReads)-1], []string{"h"}) || src.slowReads != reads {
		t.Errorf("by id %v, slow %d→%d: want h read alone, no slow read", src.byIDReads, reads, src.slowReads)
	}
	if !slices.Contains(ids(m.beads), "h") {
		t.Errorf("beads %v, want the claimed bead", ids(m.beads))
	}
	n := len(src.byIDReads)
	m = runLoad(t, m, m.load())
	if len(src.byIDReads) != n {
		t.Errorf("a held bead was read again: %v", src.byIDReads)
	}
}

// An open bead that drops out of OpenSet is read at once by id (FR16).
func TestDropOutReadsByID(t *testing.T) {
	m, src, _ := slowRig(t)
	m = runLoad(t, m, m.load()) // holds open-h1
	src.beads["open-h1"] = bd.Bead{ID: "open-h1", Status: "closed"}
	src.probe = "h2" // open-h1 is gone from the open set, open-h2 is there
	reads := src.slowReads
	m = runLoad(t, m, m.load())
	if got := src.byIDReads; len(got) != 1 || !slices.Equal(got[0], []string{"open-h1"}) || src.slowReads != reads {
		t.Errorf("by id %v, slow %d→%d: want the dropped bead alone, no slow read", got, reads, src.slowReads)
	}
	var closed []string
	for _, b := range m.beads {
		if b.Status == "closed" {
			closed = append(closed, b.ID)
		}
	}
	if !slices.Contains(closed, "open-h1") {
		t.Errorf("closed %v, want the dropped bead shown closed", closed)
	}
}

// In fallback the slow tier reads through bd on today's 30 s cadence.
func TestSlowTierInFallbackReadsBdEvery30s(t *testing.T) {
	m, src, now := slowRig(t)
	src.down = true
	m = runLoad(t, m, m.load()) // the hot tick falls back to bd
	src.probe = "h2"
	*now = now.Add(time.Hour) // the probe and its spacing mean nothing in fallback
	if m.slowDue() {
		t.Error("fallback: due right after the startup slow read, before 30 s")
	}
	m.slowAt = time.Now().Add(-slowInterval - time.Second)
	if !m.slowDue() {
		t.Fatal("fallback: 30 s on, a slow read is due")
	}
	before := callsOf(t, "Skeleton")
	m = runLoad(t, m, m.loadTier(true))
	if m.loadErr != nil {
		t.Fatal(m.loadErr)
	}
	if callsOf(t, "Skeleton") != before+1 || src.slowReads != 1 {
		t.Errorf("bd skeleton reads %d→%d, direct slow reads %d: want one bd slow read and no direct one", before, callsOf(t, "Skeleton"), src.slowReads)
	}
}

// On s any the closed read goes through the gate too, so it is spaced like any slow read: once
// per spacing window after a probe change, not once per tick (FR14), with no bd list.
func TestSAnySlowReadIsSpacedByTheGate(t *testing.T) {
	m, src, now := slowRig(t)
	src.beads["old"] = bd.Bead{ID: "old", Status: "closed", Kind: contract.KindErrand}
	src.skel.Beads = append(src.skel.Beads, bd.SkeletonBead{ID: "old", Kind: contract.KindErrand, Status: "closed", Type: "task"})
	g := m.tabAt(tabGraph).(graphTab)
	g.q = query{status: statusAny}
	m.tabs = slices.Clone(m.tabs)
	m.tabs[tabGraph] = g
	m.tab = tabGraph
	m = runLoad(t, m, m.loadSlow()) // the s any read itself
	if !slices.Contains(ids(m.beads), "old") {
		t.Fatalf("beads %v, want every closed bead", ids(m.beads))
	}
	tick := func() { m = runLoad(t, m, m.loadTier(m.slowDue())) }
	base := src.slowReads
	src.probe = "h2"
	*now = now.Add(bddirect.SlowSpacing + time.Second)
	for range 4 {
		tick()
	}
	if got := src.slowReads - base; got != 1 {
		t.Errorf("%d slow reads over 4 ticks in one spacing window, want 1", got)
	}
	*now = now.Add(time.Second)
	src.probe = "h3"
	tick() // a change inside the spacing stays pending
	if got := src.slowReads - base; got != 1 {
		t.Errorf("a change inside the spacing ran a slow read: %d", got)
	}
	if n := callsOf(t, "List"); n != 0 {
		t.Errorf("bd was asked %d list reads on s any", n)
	}
}

// On the direct path the non-graph slow tail (git refs, History, settings files) keeps its own
// 30 s cadence by elapsed time: an idle probe stalls the closed-set read, not these (FR30).
func TestSlowTailRefreshesEvery30sOnAnIdleProbe(t *testing.T) {
	m, src, now := slowRig(t)
	refs, mainline := 0, 0
	seam(t, &readRefs, func() (*git.EffortSet, map[string]string, error) { refs++; return nil, nil, nil })
	seam(t, &readMainline, func() ([]git.MainlineCommit, error) { mainline++; return nil, nil })
	m = runLoad(t, m, m.loadSlow()) // a slow read resets the tail's clock
	refs, mainline, base := 0, 0, src.slowReads
	m.tailAt = time.Now()
	tick := func() { m = runLoad(t, m, m.loadTier(m.slowDue())) }
	tick()
	if refs != 0 || mainline != 0 {
		t.Errorf("tail ran inside its 30 s: refs %d, mainline %d", refs, mainline)
	}
	m.tailAt = time.Now().Add(-slowInterval - time.Second)
	*now = now.Add(10 * time.Minute) // the probe has not moved
	tick()
	if refs != 1 || mainline != 1 {
		t.Errorf("tail after 30 s: refs %d, mainline %d, want 1 each", refs, mainline)
	}
	if src.slowReads != base {
		t.Errorf("the closed-set read ran on an unchanged probe: %d", src.slowReads-base)
	}
	tick()
	if refs != 1 {
		t.Errorf("tail ran again straight after: %d", refs)
	}
}

// The s any view needs every closed bead and its closed set is not windowed: the age-out must
// not drop a bead there, and on an idle Bead Graph no slow read would bring it back.
func TestAgeOutSparesTheSAnyView(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	seam(t, &clock, func() time.Time { return at })
	m, src, _ := slowRig(t)
	src.skel.Beads = append(src.skel.Beads, bd.SkeletonBead{ID: "ch", Kind: contract.KindChart, Status: "closed", Type: "epic", Closed: at.Add(-time.Hour)})
	src.beads["ch"] = bd.Bead{ID: "ch", Status: "closed", Kind: contract.KindChart}
	m = runLoad(t, m, m.loadSlow())
	m.tab = tabGraph
	g := gr(m)
	g.q = query{status: statusAny}
	m.tabs = slices.Clone(m.tabs)
	m.tabs[tabGraph] = g
	m = runLoad(t, m, m.loadSlow())
	if !slices.Contains(ids(m.beads), "ch") {
		t.Fatalf("beads %v, want the Chart in s any", ids(m.beads))
	}
	at = at.Add(25 * time.Hour)
	reads := src.slowReads
	m = runLoad(t, m, m.loadTier(m.slowDue()))
	if !slices.Contains(ids(m.beads), "ch") {
		t.Errorf("25 h on: beads %v, want the Chart kept in s any", ids(m.beads))
	}
	if src.slowReads != reads {
		t.Errorf("a slow read ran: %d→%d", reads, src.slowReads)
	}
}
