package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bddirect"
)

// gateSrc is a direct source: one probe string, the cycles it ran.
type gateSrc struct {
	probe        string
	down         bool
	cycles       int
	expiredAsked int
	reads        [][]bddirect.Read
	// the slow tier's direct reads: the skeleton, the beads by id, and what each ran
	skel      bd.Skeleton
	beads     map[string]bd.Bead
	slowReads int
	byIDReads [][]string
}

func (s *gateSrc) SlowCycle(_ context.Context, pick func(bd.Skeleton) []string) (bddirect.SlowCycle, error) {
	if s.down {
		return bddirect.SlowCycle{}, errors.New("dial refused")
	}
	s.slowReads++
	var got []bd.Bead
	for _, id := range pick(s.skel) {
		if b, ok := s.beads[id]; ok {
			got = append(got, b)
		}
	}
	return bddirect.SlowCycle{Probe: s.probe, Skeleton: s.skel, Beads: got}, nil
}

func (s *gateSrc) ByIDs(_ context.Context, ids []string) ([]bd.Bead, error) {
	if s.down {
		return nil, errors.New("dial refused")
	}
	s.byIDReads = append(s.byIDReads, ids)
	var got []bd.Bead
	for _, id := range ids {
		if b, ok := s.beads[id]; ok {
			got = append(got, b)
		}
	}
	return got, nil
}

func (s *gateSrc) Probe(context.Context) (string, error) {
	if s.down {
		return "", errors.New("dial refused")
	}
	return s.probe, nil
}

func (s *gateSrc) Cycle(_ context.Context, reads ...bddirect.Read) (bddirect.Cycle, error) {
	if s.down {
		return bddirect.Cycle{}, errors.New("dial refused")
	}
	s.cycles++
	s.reads = append(s.reads, reads)
	return bddirect.Cycle{Probe: s.probe, Rows: map[bddirect.Read][]bd.Bead{
		bddirect.OpenSet: {{ID: "open-" + s.probe, Status: "open"}},
		bddirect.Ready:   {{ID: "ready-" + s.probe, Status: "open"}},
	}}, nil
}

func (s *gateSrc) ExpiredDefer(context.Context) ([]string, error) {
	s.expiredAsked++
	return nil, nil
}

func installGate(t *testing.T, src *gateSrc, warns *[]string) {
	t.Helper()
	prev := gate
	gate = &bddirect.Gate{Src: src, Fallback: reads, Now: time.Now,
		Warn: func(msg string, _ ...any) { *warns = append(*warns, msg) }, Info: func(string, ...any) {}}
	t.Cleanup(func() { gate = prev })
}

func callsOf(t *testing.T, verb string) int {
	n := 0
	for _, c := range graph(t).Calls() {
		if strings.HasPrefix(c, verb) {
			n++
		}
	}
	return n
}

// An unchanged hash skips the graph reads; a change reads OpenSet once and never Ready.
func TestFastTierGatedReadsOncePerChange(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "fallback", Status: "open"})
	src := &gateSrc{probe: "h1"}
	var warns []string
	installGate(t, src, &warns)

	for range 3 {
		open, ready, gated, err := readFast()
		if err != nil || !gated {
			t.Fatalf("readFast = %v, gated %v", err, gated)
		}
		if !slices.Equal(idsIn(open), []string{"open-h1"}) || !slices.Equal(idsIn(ready), []string{"ready-h1"}) {
			t.Fatalf("rows open %v ready %v", idsIn(open), idsIn(ready))
		}
	}
	if src.cycles != 1 {
		t.Errorf("3 unchanged ticks ran %d cycles, want 1", src.cycles)
	}
	src.probe = "h2"
	open, _, _, _ := readFast()
	if src.cycles != 2 || idsIn(open)[0] != "open-h2" {
		t.Errorf("a change: cycles %d open %v, want one more cycle and the new rows", src.cycles, idsIn(open))
	}
	for _, r := range src.reads {
		if !slices.Equal(r, []bddirect.Read{bddirect.OpenReady}) {
			t.Errorf("cycle read %v, want OpenReady alone (no Ready read)", r)
		}
	}
	if n := callsOf(t, "Ready"); n != 0 {
		t.Errorf("bd ready called %d times on the gated path", n)
	}
	// The wake is the loop's: the TUI never checks for an expired defer or runs bd undefer.
	if src.expiredAsked != 0 || callsOf(t, "Undefer") != 0 || callsOf(t, "undefer") != 0 {
		t.Errorf("TUI woke defers: %d expired checks", src.expiredAsked)
	}
}

// The floor forces one read whatever the probe says.
func TestFastTierFloorReads(t *testing.T) {
	graph(t)
	src := &gateSrc{probe: "h"}
	var warns []string
	installGate(t, src, &warns)
	now := time.Now()
	gate.Now = func() time.Time { return now }
	readFast()
	now = now.Add(bddirect.Floor)
	readFast()
	if src.cycles != 2 {
		t.Errorf("cycles %d, want 2 (first + floor)", src.cycles)
	}
}

// A failed probe falls back to the bd reads and warns once.
func TestFastTierProbeFailureFallsBackWarnsOnce(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "viabd", Status: "open"})
	src := &gateSrc{probe: "h", down: true}
	var warns []string
	installGate(t, src, &warns)
	for range 3 {
		open, _, _, err := readFast()
		if err != nil || !slices.Equal(idsIn(open), []string{"viabd"}) {
			t.Fatalf("fallback open %v err %v", idsIn(open), err)
		}
	}
	if len(warns) != 1 {
		t.Errorf("warnings %v, want exactly one", warns)
	}
}

// A fast-tier load through the gate renders the gated sets and keeps non-graph refresh running.
func TestFastTierLoadUsesGatedFrontier(t *testing.T) {
	graph(t)
	src := &gateSrc{probe: "h"}
	var warns []string
	installGate(t, src, &warns)
	m := sized(t, 120, 30)
	m = runLoad(t, m, m.loadTier(false))
	if len(m.frontier) != 1 || m.frontier[0].ID != "ready-h" {
		t.Errorf("frontier %v, want the gated Ready", idsIn(m.frontier))
	}
	if n := callsOf(t, "Ready"); n != 0 {
		t.Errorf("bd ready called %d times", n)
	}
}

func idsIn(bs []bd.Bead) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}
