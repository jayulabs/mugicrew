package tui

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// The PMU type ids of the gate host's two core PMUs, pinned because the nix
// sandbox has no /sys to read them from, and with no env override. cpu_core is
// fixed at PERF_TYPE_RAW by kernel code. cpu_atom is 10 only by registration
// order, which held on 7.2 and 7.3 and across boots. pmuSelfCheck guards both.
const (
	pmuCore = 4
	pmuAtom = 10
)

// instrBudget is the tui test binary's user-space instruction budget: the
// instructions retired by this process, summed over cpu_core and cpu_atom
// (ADR 0472).
//
// Measured in the gate (nix build, check phase, guard unarmed) on the code as
// built, before the race fix added stopScans and the scans WaitGroup to the
// test binary (a change far under the 30% margin, not re-measured): five readings of 414.0, 413.0, 415.1, 414.8 and 414.3 G, median
// 414.3 G; 1.3 x 414.3 = 538.6 G (about 30% regrowth). Go 1.26.7, collector
// percent 400 (TestMain's SetGCPercent), pinned PMU ids cpu_core 4 and cpu_atom
// 10. The split between the two PMUs moved 72 to 187 G cpu_atom across those
// runs while the total held. Re-measure, never scale, when the Go version, the
// collector setting or the gate host changes.
const instrBudget = 538.6e9

// instrReading is the instructions retired on each core PMU, summed over every
// counted thread and never scaled by enabled/running.
type instrReading struct{ Core, Atom uint64 }

// Total is the instructions over both PMUs.
func (r instrReading) Total() uint64 { return r.Core + r.Atom }

// instrError is a counter open or read that failed, naming the PMU, the tid and
// the errno (or a short read) for the log line.
type instrError struct {
	Op    string // "open" or "read"
	PMU   string
	Tid   int
	Errno syscall.Errno
	Short bool
}

func (e *instrError) Error() string {
	if e.Short {
		return fmt.Sprintf("%s %s tid %d: short read", e.Op, e.PMU, e.Tid)
	}
	return fmt.Sprintf("%s %s tid %d: %s", e.Op, e.PMU, e.Tid, unix.ErrnoName(e.Errno))
}

func pmuName(atom bool) string {
	if atom {
		return "cpu_atom"
	}
	return "cpu_core"
}

func selfTids() ([]int, error) {
	ents, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil, err
	}
	var tids []int
	for _, e := range ents {
		if t, err := strconv.Atoi(e.Name()); err == nil {
			tids = append(tids, t)
		}
	}
	return tids, nil
}

// pmuProbeN is the iteration count of the self-check's fixed loop.
const pmuProbeN = 1_000_000

// pmuRow is the self-check's reading on one CPU: what each pinned id's probe
// counter read while the loop ran pinned there.
type pmuRow struct {
	CPU        int
	Core, Atom uint64
}

// pmuSelfCheckVerdict is the pure verdict over the reading table. It passes only
// if every CPU is counted by exactly one probe counter reading at least
// pmuProbeN, the other under 1% of it, and each counter owns at least one CPU.
// openErr, a failed probe open, fails it first. The error names every offending
// CPU and id.
func pmuSelfCheckVerdict(rows []pmuRow, openErr error) error {
	if openErr != nil {
		return openErr
	}
	if len(rows) == 0 {
		return errors.New("pmu self-check: no cpu in the affinity mask")
	}
	var bad []string
	var coreOwns, atomOwns bool
	for _, r := range rows {
		coreOK, atomOK := r.Core >= pmuProbeN, r.Atom >= pmuProbeN
		switch {
		case !coreOK && !atomOK:
			bad = append(bad, fmt.Sprintf("cpu %d: no counter counted it (cpu_core %d, cpu_atom %d)", r.CPU, r.Core, r.Atom))
		case coreOK && r.Atom*100 >= r.Core, atomOK && r.Core*100 >= r.Atom:
			bad = append(bad, fmt.Sprintf("cpu %d: both cpu_core and cpu_atom counted it (%d, %d)", r.CPU, r.Core, r.Atom))
		case coreOK:
			coreOwns = true
		default:
			atomOwns = true
		}
	}
	if !coreOwns {
		bad = append(bad, "cpu_core owns no cpu")
	}
	if !atomOwns {
		bad = append(bad, "cpu_atom owns no cpu")
	}
	if len(bad) == 0 {
		return nil
	}
	return errors.New("pmu self-check: " + strings.Join(bad, "; "))
}
