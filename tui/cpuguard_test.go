package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// tuiCPUBudget is the tui test binary's CPU budget in seconds (user plus system,
// this process only): 1.3 times the median of the guard's own logged readings
// inside the gate on the built code.
//
// Measured: median 48.6 s over 5 gate runs (45.5, 45.7, 48.6, 49.4, 51.2), Go
// 1.26.7, collector percent 400 (TestMain's SetGCPercent); 1.3 x 48.6 = 63.2.
// Re-measure, never scale, when the collector percent, Go version or gate host
// changes.
const tuiCPUBudget = 63.2

// cpuSeconds is this process's user plus system CPU time, read from getrusage
// (not runtime/metrics, whose collector figure is a wall-time estimate). Child
// processes are outside the reading.
func cpuSeconds() (float64, error) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, err
	}
	return float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6, nil
}

// cpuGuardFails decides whether the binary fails on its CPU reading: only when
// armed (the gate's check phase), over budget, not under -race and with GOGC
// unset (the collector setting the budget was measured at applied).
func cpuGuardFails(armed, overBudget, race, gogcSet bool) bool {
	return armed && overBudget && !race && !gogcSet
}

// cpuGuardVerdict returns the reading line (TestMain prints it) and the failure
// cause, "" when the binary passes on CPU. A failed reading says so in the line.
func cpuGuardVerdict(cpu float64, readErr error) (line, cause string) {
	line = fmt.Sprintf("tui test binary CPU %.1fs, budget %.1fs", cpu, tuiCPUBudget)
	if readErr != nil {
		line += fmt.Sprintf(" (getrusage failed: %v)", readErr)
	}
	if cpuGuardFails(os.Getenv("MUGICREW_TUI_CPU_GUARD") == "1", cpu > tuiCPUBudget, raceBuild, os.Getenv("GOGC") != "") {
		return line, line
	}
	return line, ""
}

// cpuLogEnv names a file the guard also appends its reading line to. go test's
// package-list mode drops a passing binary's stderr, so the gate's preCheck sets
// it and its postCheck prints the file into the build log.
const cpuLogEnv = "MUGICREW_TUI_CPU_LOG"

// appendCPULine appends line to the file at path; an empty path writes nothing.
func appendCPULine(path, line string) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := fmt.Fprintln(f, line)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

func TestAppendCPULine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cpu.log")
	for _, line := range []string{"first", "second"} {
		if err := appendCPULine(path, line); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != "first\nsecond\n" {
		t.Errorf("log = %q, want both lines appended", got)
	}
	if err := appendCPULine("", "x"); err != nil {
		t.Errorf("empty path: %v", err)
	}
}

func TestCPUGuardDecision(t *testing.T) {
	for _, c := range []struct {
		armed, over, race, gogc, want bool
	}{
		{true, true, false, false, true},
		{true, false, false, false, false},
		{false, true, false, false, false},
		{false, false, false, false, false},
		{true, true, true, false, false},
		{true, true, false, true, false},
		{true, true, true, true, false},
		{true, false, true, true, false},
	} {
		if got := cpuGuardFails(c.armed, c.over, c.race, c.gogc); got != c.want {
			t.Errorf("cpuGuardFails(armed=%v, over=%v, race=%v, gogc=%v) = %v, want %v", c.armed, c.over, c.race, c.gogc, got, c.want)
		}
	}
}
