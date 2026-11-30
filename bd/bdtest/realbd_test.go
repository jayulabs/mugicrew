package bdtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
)

// TestRealBdContract runs the contract suite against real bd on a scratch embedded-Dolt graph
// it provisions itself. Opt-in like MUGICREW_NIX_TEST, so the Nix checkPhase needs neither bd
// nor a graph.
func TestRealBdContract(t *testing.T) {
	if os.Getenv("MUGICREW_BD_TEST") == "" {
		t.Skip("set MUGICREW_BD_TEST=1 to run the contract suite against a scratch bd graph")
	}
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	dir := t.TempDir()
	Contract(t, func(t *testing.T) bd.Core { return provisionScratch(t, dir) },
		func(t *testing.T, id, status, assignee string) {
			t.Helper()
			if _, err := bd.RunIn(dir, "update", id, "--status", status, "--assignee", assignee); err != nil {
				t.Fatalf("bd update %s --status %s --assignee %s: %v", id, status, assignee, err)
			}
		},
		func(t *testing.T) (string, string, string) {
			// bd where reads BEADS_DIR first, so the row lifts the scratch pin and env for itself.
			t.Cleanup(bd.PinGraph(""))
			old, had := os.LookupEnv("BEADS_DIR")
			os.Unsetenv("BEADS_DIR")
			t.Cleanup(func() {
				if had {
					os.Setenv("BEADS_DIR", old)
				}
			})
			outside := t.TempDir()
			if out, err := exec.Command("git", "init", "-q", outside).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
			return dir, outside, filepath.Join(dir, ".beads")
		})
}

// A provisioning check that does not resolve to the scratch graph aborts before any write.
func TestVerifyScratchRefusesAForeignGraph(t *testing.T) {
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	if err := verifyScratch(t.TempDir(), filepath.Join(t.TempDir(), ".beads")); err == nil {
		t.Fatal("verifyScratch of a graph that is not there = nil, want a refusal")
	}
}

func TestLeakVerdict(t *testing.T) {
	if got := LeakVerdict("tui", ""); got != "" {
		t.Fatalf("empty log: %q", got)
	}
	got := LeakVerdict("tui", "list --all\nshow x\n")
	for _, want := range []string{"bd list --all", "bd show x", "tui tests must not run bd"} {
		if !strings.Contains(got, want) {
			t.Errorf("verdict %q lacks %q", got, want)
		}
	}
}

func TestFenceBdLogsACallAndFailsIt(t *testing.T) {
	dir, logPath, restore := FenceBd("demo")
	defer os.RemoveAll(dir)
	defer restore()
	out, err := exec.Command("bd", "list", "--all").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "fenced off in demo tests") {
		t.Fatalf("fenced bd = %q, %v; want a failure naming demo", out, err)
	}
	if logged, _ := os.ReadFile(logPath); string(logged) != "list --all\n" {
		t.Fatalf("log = %q", logged)
	}
}

func TestRealBdSkipsWithoutTheEnv(t *testing.T) {
	if os.Getenv("MUGICREW_BD_TEST") != "" {
		t.Skip("the env is set: RealBd would run for real")
	}
	ran := false
	t.Run("sub", func(t *testing.T) {
		defer func() { ran = !t.Skipped() }()
		RealBd(t)
	})
	if ran {
		t.Fatal("RealBd did not skip")
	}
}

// A floor installed over the process never seals the scratch guard: verifyScratch reaches the
// CLI's bd where itself.
func TestVerifyScratchReachesTheCLIUnderAFloor(t *testing.T) {
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	t.Cleanup(bd.Use(Floor()))
	err := verifyScratch(t.TempDir(), filepath.Join(t.TempDir(), ".beads"))
	if err == nil || strings.Contains(err.Error(), "sealed") {
		t.Fatalf("verifyScratch under a floor = %v, want a scratch mismatch, not a seal", err)
	}
}
