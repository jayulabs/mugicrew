package tui

import (
	"strings"
	"syscall"
	"testing"
)

func pairRows(n uint64, coreCPUs, atomCPUs []int) []pmuRow {
	var rows []pmuRow
	for _, c := range coreCPUs {
		rows = append(rows, pmuRow{CPU: c, Core: 7 * n, Atom: 0})
	}
	for _, c := range atomCPUs {
		rows = append(rows, pmuRow{CPU: c, Core: 0, Atom: 7 * n})
	}
	return rows
}

func TestPMUSelfCheckVerdict(t *testing.T) {
	const n = pmuProbeN
	right := pairRows(n, []int{0, 1, 2, 3}, []int{4, 5, 6, 7})
	wrongFallback := []pmuRow{} // an unregistered id falls back to cpu_core: both ids own 0-3, none owns 4-7
	for c := 0; c < 4; c++ {
		wrongFallback = append(wrongFallback, pmuRow{CPU: c, Core: 7 * n, Atom: 7 * n})
	}
	for c := 4; c < 8; c++ {
		wrongFallback = append(wrongFallback, pmuRow{CPU: c})
	}
	missing := pairRows(n, []int{0, 1, 2, 3}, []int{4, 5, 6})
	missing = append(missing, pmuRow{CPU: 7})
	bothSame := []pmuRow{}
	for c := 0; c < 8; c++ {
		bothSame = append(bothSame, pmuRow{CPU: c, Core: 7 * n, Atom: 7 * n})
	}
	coreOnly := pairRows(n, []int{0, 1, 2, 3}, nil)
	noisy := pairRows(n, []int{0, 1, 2, 3}, []int{4, 5, 6, 7})
	noisy[0].Atom = 7 * n / 50 // 2% of the owner: over the 1% bound
	short := pairRows(n, []int{0, 1, 2, 3}, []int{4, 5, 6, 7})
	short[5].Atom = n - 1 // owner under N
	slack := pairRows(n, []int{0, 1, 2, 3}, []int{4, 5, 6, 7})
	slack[1].Atom = 7 * n / 200 // 0.5%: tolerated

	for _, c := range []struct {
		name    string
		rows    []pmuRow
		openErr error
		wantErr []string // empty: passes
	}{
		{name: "right pair passes", rows: right},
		{name: "small noise on the other counter passes", rows: slack},
		{name: "unregistered id falls back to cpu_core", rows: wrongFallback, wantErr: []string{"cpu 0", "cpu_core", "cpu_atom"}},
		{name: "missing PMU, a cpu owned by none", rows: missing, wantErr: []string{"cpu 7", "no counter"}},
		{name: "both ids resolve to one PMU", rows: bothSame, wantErr: []string{"cpu 0", "both"}},
		{name: "probe open ENOENT", openErr: &instrError{Op: "probe open", PMU: "cpu_atom", Errno: syscall.ENOENT}, wantErr: []string{"cpu_atom", "ENOENT"}},
		{name: "mask covers one core type only", rows: coreOnly, wantErr: []string{"cpu_atom", "owns no cpu"}},
		{name: "other counter over 1%", rows: noisy, wantErr: []string{"cpu 0", "both"}},
		{name: "owner under N", rows: short, wantErr: []string{"cpu 5", "no counter"}},
		{name: "no cpus", wantErr: []string{"no cpu"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := pmuSelfCheckVerdict(c.rows, c.openErr)
			if len(c.wantErr) == 0 {
				if err != nil {
					t.Fatalf("want pass, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("want failure, got pass")
			}
			for _, w := range c.wantErr {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("cause %q lacks %q", err, w)
				}
			}
		})
	}
}

// TestPMUSelfCheckHost runs the real probe: it passes on a host whose pinned ids
// are right, and a wrong id stands it down with the cause. It skips, with the
// cause, wherever the real-id self-check fails (refused counters, moved ids).
func TestPMUSelfCheckHost(t *testing.T) {
	if err := pmuSelfCheck(pmuCore, pmuAtom); err != nil {
		// Any self-check failure is a logged stand-down, never a failed
		// land (Spec FR8, FR9): skip with the cause.
		t.Skipf("self-check stands the guard down on this host: %v", err)
	}
	err := pmuSelfCheck(pmuCore, 9999) // no such PMU
	if err == nil {
		t.Fatal("a wrong id passed the self-check")
	}
	if !strings.Contains(err.Error(), "cpu_atom") {
		t.Errorf("cause %q does not name cpu_atom", err)
	}
}
