package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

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
// cause, "" when the binary passes. r is the instruction reading, or nil when
// readErr says why it is unreadable; an unreadable reading is never over budget,
// so the guard stands down, armed or not, and the line says so.
func cpuGuardVerdict(r *instrReading, readErr error, cpu float64, armed, race, gogcSet bool) (line, cause string) {
	if r == nil || readErr != nil {
		state := "guard stood down"
		if armed {
			state = "armed guard stood down"
		}
		return fmt.Sprintf("tui test binary instructions unread: %v; %s; CPU %.1fs", readErr, state, cpu), ""
	}
	line = fmt.Sprintf("tui test binary instructions %.1fG (cpu_core %.1fG, cpu_atom %.1fG), budget %.1fG; CPU %.1fs",
		float64(r.Total())/1e9, float64(r.Core)/1e9, float64(r.Atom)/1e9, instrBudget/1e9, cpu)
	if cpuGuardFails(armed, float64(r.Total()) > instrBudget, race, gogcSet) {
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

func TestCPUGuardVerdict(t *testing.T) {
	over := instrReading{Core: 400e9, Atom: 200e9} // 600 G, past the 538.6 G budget
	under := instrReading{Core: 301.0e9, Atom: 111.3e9}
	unread := &instrError{Op: "open", PMU: "cpu_atom", Tid: 4242, Errno: syscall.EACCES}
	short := &instrError{Op: "read", PMU: "cpu_core", Tid: 7, Short: true}
	for _, c := range []struct {
		name              string
		r                 *instrReading
		err               error
		armed, race, gogc bool
		wantFail          bool
		wantIn, wantNotIn []string
	}{
		{name: "under budget, armed", r: &under, armed: true,
			wantIn: []string{"instructions 412.3G", "cpu_core 301.0G", "cpu_atom 111.3G", "budget 538.6G", "CPU 63.4s"}, wantNotIn: []string{"unread", "stood down"}},
		{name: "over budget armed fails", r: &over, armed: true, wantFail: true, wantIn: []string{"instructions 600.0G"}},
		{name: "over budget unarmed", r: &over},
		{name: "over budget under race", r: &over, armed: true, race: true},
		{name: "over budget with GOGC", r: &over, armed: true, gogc: true},
		{name: "unreadable open, armed, never fails", err: unread, armed: true,
			wantIn: []string{"instructions unread", "cpu_atom", "tid 4242", "EACCES", "guard stood down", "armed", "CPU 63.4s"}},
		{name: "unreadable open, unarmed", err: unread, wantIn: []string{"unread", "stood down"}, wantNotIn: []string{"armed"}},
		{name: "short read, armed", err: short, armed: true, wantIn: []string{"cpu_core", "tid 7", "short read", "stood down", "armed"}},
		{name: "plain error never fails", err: fmt.Errorf("boom"), armed: true, wantIn: []string{"boom", "stood down"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			line, cause := cpuGuardVerdict(c.r, c.err, 63.4, c.armed, c.race, c.gogc)
			if (cause != "") != c.wantFail {
				t.Errorf("cause = %q, wantFail %v", cause, c.wantFail)
			}
			for _, w := range c.wantIn {
				if !strings.Contains(line, w) {
					t.Errorf("line %q lacks %q", line, w)
				}
			}
			for _, w := range c.wantNotIn {
				if strings.Contains(line, w) {
					t.Errorf("line %q has %q", line, w)
				}
			}
		})
	}
}
