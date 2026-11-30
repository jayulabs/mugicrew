package tui

import (
	"errors"
	"slices"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/session"
)

// lineage is a closed Initiative: always in the default set, so the slow tier reads it and
// the fast tier does not re-read it.
func lineage(id string) bd.Bead {
	return bd.Bead{ID: id, Status: "closed", Kind: contract.KindInitiative}
}

// runLoad executes a load command and folds its message.
func runLoad(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	m, _ = send(t, m, cmd())
	return m
}

func ids(bs []bd.Bead) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	slices.Sort(out)
	return out
}

func TestTiers(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"}, lineage("z"))
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow()) // startup
	if got := ids(m.beads); !slices.Equal(got, []string{"a", "z"}) {
		t.Fatalf("merged beads %v", got)
	}
	g.Seed(lineage("y"))
	m = runLoad(t, m, m.loadTier(m.slowDue())) // a plain tick
	if got := ids(m.beads); !slices.Equal(got, []string{"a", "z"}) {
		t.Errorf("plain tick: beads %v, want the cached closed lineage and no new one", got)
	}
	m.slowAt = time.Now().Add(-slowInterval - time.Second)
	m = runLoad(t, m, m.loadTier(m.slowDue())) // 30 s elapsed
	if got := ids(m.beads); !slices.Equal(got, []string{"a", "y", "z"}) {
		t.Errorf("after 30 s: beads %v, want the lineage re-read", got)
	}
	g.Seed(lineage("x"))
	m, cmd := send(t, m, runeKey("4")) // Graph entry
	if !m.loading {
		t.Fatal("Graph entry did not start a load")
	}
	m = runLoad(t, m, cmd)
	if !slices.Contains(ids(m.beads), "x") {
		t.Errorf("Graph entry: beads %v, want the lineage re-read", ids(m.beads))
	}
	g.Seed(lineage("w"))
	m, cmd = send(t, m, tea.KeyMsg{Type: tea.KeyF5})
	for _, msg := range flatten(cmd()) {
		m, _ = send(t, m, msg)
	}
	if !slices.Contains(ids(m.beads), "w") {
		t.Errorf("F5: beads %v, want the lineage re-read", ids(m.beads))
	}
}

func TestGraphEntryDuringFastLoadReadsLineageNextTick(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"}, lineage("z"))
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	m.loading = true // a fast tick's load is in flight
	m, cmd := send(t, m, runeKey("4"))
	if cmd != nil {
		t.Fatal("Graph entry stacked a load on one in flight")
	}
	g.Seed(lineage("y"))
	m = runLoad(t, m, m.load()) // the in-flight fast load folds: no lineage
	if slices.Contains(ids(m.beads), "y") {
		t.Errorf("the fast load read the lineage: %v", ids(m.beads))
	}
	m, cmd = send(t, m, tickMsg{})
	if !m.loading {
		t.Fatal("tick after the fast load did not start a load")
	}
	for _, msg := range flatten(cmd()) {
		m, _ = send(t, m, msg)
	}
	if !slices.Contains(ids(m.beads), "y") {
		t.Errorf("beads %v, want the deferred slow read", ids(m.beads))
	}
	if m.slowWant {
		t.Error("slow read did not clear the pending flag")
	}
}

func TestDropOutRunsAllAndShowsClosed(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"}, bd.Bead{ID: "h", Status: "open"})
	var bars map[string]bool
	seam(t, &setBars, func(b map[string]bool, _ map[string]string, _ map[string]session.Info) error { bars = b; return nil })
	seam(t, &readSessions, func() (map[string]session.Info, error) {
		return map[string]session.Info{"h": {State: session.Alive}}, nil
	})
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	g.Seed(bd.Bead{ID: "h", Status: "closed"}) // h closes: a plain closed bead is outside the default set
	m = runLoad(t, m, m.load())                // a fast tick
	if !bars["h"] {
		t.Errorf("HITL done flip missing in the same load: %v", bars)
	}
	var h bd.Bead
	for _, b := range m.beads {
		if b.ID == "h" {
			h = b
		}
	}
	if h.Status != "closed" {
		t.Errorf("h = %+v, want closed", h)
	}
}

func TestDeleteVanishesAfterAll(t *testing.T) {
	g := graph(t)
	g.Seed(lineage("z"))
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	if len(m.beads) != 1 {
		t.Fatalf("beads %v, want z", ids(m.beads))
	}
	g.Replace()
	m = runLoad(t, m, m.loadSlow())
	if len(m.beads) != 0 {
		t.Errorf("deleted bead lingers: %v", ids(m.beads))
	}
}

func TestFreshOpenWinsAndEventsStayOut(t *testing.T) {
	graph(t).Seed(bd.Bead{ID: "r", Status: "in_progress"}, bd.Bead{ID: "e", Status: "closed", Kind: contract.KindChart, Event: true})
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	if len(m.beads) != 1 || m.beads[0].Status != "in_progress" {
		t.Errorf("beads %+v, want the fresh open r only", m.beads)
	}
}

func TestReopenedBeadShowsOnceOnFastLoad(t *testing.T) {
	g := graph(t)
	g.Seed(lineage("r"))
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	g.Seed(bd.Bead{ID: "r", Status: "open"})
	m = runLoad(t, m, m.load())
	if len(m.beads) != 1 || m.beads[0].Status != "open" {
		t.Errorf("beads %+v, want one open r from the fast tier", m.beads)
	}
}

func TestFailedReadKeepsLastGoodBeads(t *testing.T) {
	for _, tier := range []string{"open", "all"} {
		t.Run(tier, func(t *testing.T) {
			g := graph(t)
			g.Seed(bd.Bead{ID: "a", Status: "open"})
			m := sized(t, 120, 30)
			m = runLoad(t, m, m.loadSlow())
			if tier == "open" {
				g.FailOn("List", "*", errors.New("bd down"))
			} else {
				g.FailOn("Skeleton", "*", errors.New("bd down"))
			}
			m = runLoad(t, m, m.loadSlow())
			if m.loadErr == nil || len(m.beads) != 1 {
				t.Errorf("%s fails: loadErr %v beads %v", tier, m.loadErr, ids(m.beads))
			}
		})
	}
}

// slowReads counts the slow tier's reads and returns what they last answered.
func slowReads(t *testing.T) (n *int, pool *int) {
	t.Helper()
	n, pool = new(int), new(int)
	seam(t, &readRefs, func() (*git.EffortSet, map[string]string, error) {
		*n++
		return &git.EffortSet{Branches: map[string]bool{"e": true}}, map[string]string{"cp": "tip"}, nil
	})
	seam(t, &readKindProfiles, func() kindProfiles { *n++; return kindProfiles{} })
	seam(t, &readMainline, func() ([]git.MainlineCommit, error) { *n++; return []git.MainlineCommit{{}}, nil })
	seam(t, &readPool, func() loop.Setting { *n++; return loop.Setting{N: *pool} })
	seam(t, &readAutoExit, func() loop.AutoExit { *n++; return loop.AutoExit{} })
	seam(t, &readLandStrategy, func() (string, error) { *n++; return "local", nil })
	return
}

func TestSlowReadsRunOnlyOnSlowLoads(t *testing.T) {
	graph(t).Seed(bd.Bead{ID: "a", Status: "open"})
	n, pool := slowReads(t)
	*pool = 3
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	if *n != 6 || m.pool.N != 3 || !m.efforts.Branches["e"] || len(m.histCommits) != 1 {
		t.Fatalf("slow load: reads %d pool %d efforts %v commits %d", *n, m.pool.N, m.efforts, len(m.histCommits))
	}
	if m.gateData().cpTips["cp"] != "tip" {
		t.Errorf("checkpoint tips did not ride into graphData: %v", m.gateData().cpTips)
	}
	*n, *pool = 0, 9
	m = runLoad(t, m, m.load())
	if *n != 0 {
		t.Errorf("fast load ran %d slow reads", *n)
	}
	if m.pool.N != 3 || !m.efforts.Branches["e"] || len(m.histCommits) != 1 {
		t.Errorf("fast load dropped slow values: pool %d efforts %v commits %d", m.pool.N, m.efforts, len(m.histCommits))
	}
}

func TestSettingsSaveShowsNewValueAtOnce(t *testing.T) {
	_, pool := slowReads(t)
	*pool = 5
	m := sized(t, 120, 30)
	_, cmd, _ := m.saveEdit("pool", func() error { return nil }, func(*Model) {}, "saved")
	done := cmd().(writeDoneMsg)
	_, cmd = done.apply(m)
	m = runLoad(t, m, cmd)
	if m.pool.N != 5 {
		t.Errorf("pool %d after save, want 5 at once", m.pool.N)
	}
}

func TestDropOutDoesNotRunTheSlowTier(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "r", Status: "open"})
	n, _ := slowReads(t)
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	*n = 0
	g.Replace() // r is gone from the open set: a drop-out
	m = runLoad(t, m, m.load())
	if *n != 0 {
		t.Errorf("drop-out ran %d slow reads, want none", *n)
	}
}

func TestRevealToGraphReadsLineage(t *testing.T) {
	m := graphModel(t, 120, 30)
	graph(t).Seed(append(stubBeads(), lineage("zz"))...)
	m.tab, m.loading = tabLogs, false
	m, cmd := send(t, m, revealMsg{"paused"})
	if m.tab != tabGraph || !m.loading || cmd == nil {
		t.Fatalf("reveal: tab %d loading %v cmd %v", m.tab, m.loading, cmd != nil)
	}
	for _, msg := range flatten(cmd()) {
		m, _ = send(t, m, msg)
	}
	if !slices.Contains(ids(m.beads), "zz") {
		t.Errorf("reveal: beads %v, want the lineage read", ids(m.beads))
	}
	m.tab, m.loading = tabLogs, true // a load in flight: defer to the next tick
	m, cmd = send(t, m, revealMsg{"paused"})
	if cmd != nil || !m.slowWant {
		t.Error("reveal during a load must set slowWant, not stack")
	}
}

func TestRecentsFallbackToGraphReadsLineage(t *testing.T) {
	m := graphModel(t, 120, 30)
	graph(t).Seed(append(stubBeads(), lineage("zz"))...)
	m.tab, m.loading = tabIdeate, false
	m, cmd := m.recentsJump("oldb")
	if m.tab != tabGraph || cmd == nil {
		t.Fatalf("recents fallback: tab %d cmd %v", m.tab, cmd != nil)
	}
	for _, msg := range flatten(cmd()) {
		m, _ = send(t, m, msg)
	}
	if !slices.Contains(ids(m.beads), "zz") {
		t.Errorf("recents fallback: beads %v, want the lineage read", ids(m.beads))
	}
}

// A slow load in flight (startup, F5, Graph entry, a setting save) is never
// stacked by another: the tick, a repeated F5 and the save wait for it (FR21).
func TestSlowLoadsNeverStack(t *testing.T) {
	m := New(nil, nil)
	if !m.loading {
		t.Fatal("New must seed loading: Init's slow load is in flight")
	}
	m, cmd := send(t, m, tea.KeyMsg{Type: tea.KeyF5})
	if !m.slowWant {
		t.Error("f5 during a load must queue a slow load for the next tick")
	}
	for _, msg := range flatten(cmd()) {
		if _, ok := msg.(loadedMsg); ok {
			t.Error("f5 stacked a second load on one in flight")
		}
	}
}

// The slow tier reads the default set, which leaves out a closed bead no arm of it names,
// and every closed bead only while the Graph query claims them.
func TestSlowTierReadsDefaultSetNotAllClosed(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"}, bd.Bead{ID: "c", Status: "closed"})
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	if !slices.Equal(ids(m.beads), []string{"a"}) {
		t.Errorf("default: beads %v, want the open one only", ids(m.beads))
	}
	g.Seed(bd.Bead{ID: "c", Status: "closed"}) // the load's send replaced the graph with what it loaded
	m.tab = tabGraph
	gt := m.tabAt(tabGraph).(graphTab)
	gt.q.status = "any"
	m.tabs[tabGraph] = gt
	m = runLoad(t, m, m.loadSlow())
	if !slices.Equal(ids(m.beads), []string{"a", "c"}) {
		t.Errorf("s any: beads %v, want every closed bead", ids(m.beads))
	}
}

// The fast tier reads only the open set.
func TestFastTierReadsOnlyOpenSet(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"})
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	g.Seed(lineage("d"))
	m = runLoad(t, m, m.load())
	if slices.Contains(ids(m.beads), "d") {
		t.Errorf("fast tier read closed beads: %v", ids(m.beads))
	}
}

// Picking s any with no words reads every closed bead at once under searching…, not
// on the next slow tick (FR7).
func TestPickAnyLoadsAllClosedAtOnce(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "a", Status: "open"}, bd.Bead{ID: "c", Status: "closed"})
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadSlow())
	g.Seed(bd.Bead{ID: "c", Status: "closed"}) // the load's send replaced the graph with what it loaded
	m.tab = tabGraph
	m = m.pickGraph("status")
	d := m.modals[len(m.modals)-1]
	d.cur = 0 // any
	m = m.pop()
	m, cmd := d.act(m, d)
	if !m.tabAt(tabGraph).(graphTab).searching || !m.loading || cmd == nil {
		t.Fatalf("pick: searching %v loading %v cmd %v", m.tabAt(tabGraph).(graphTab).searching, m.loading, cmd != nil)
	}
	m = runLoad(t, m, m.loadSlow())
	if !slices.Contains(ids(m.beads), "c") || m.tabAt(tabGraph).(graphTab).searching {
		t.Errorf("beads %v searching %v, want every closed bead read", ids(m.beads), m.tabAt(tabGraph).(graphTab).searching)
	}
}
