package bdtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"jayulabs.org/mugicrew/bd"
)

const scratchPrefix = "bdct"

var (
	fenceMu  sync.Mutex
	fenceOld string // the PATH before FenceBd put the fence first; RealBd restores it
)

// FenceBd keeps a test package off the real bd: an executable named bd, first on PATH,
// appends its arguments as one line to a log and exits non-zero, so a leaking call fails
// fast and touches no graph. The stderr message avoids every pattern bd's retry list holds,
// so a leak is logged once per call. pkg names the package in that message. It returns the
// directory, the log's path and the PATH restore. A package's TestMain calls it once, reads
// the log after m.Run, and judges it with LeakVerdict.
func FenceBd(pkg string) (dir, logPath string, restore func()) {
	dir, err := os.MkdirTemp("", "bdguard")
	if err != nil {
		panic(err)
	}
	logPath = filepath.Join(dir, "bd.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + logPath + "'\necho 'bd is fenced off in " + pkg + " tests' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "bd"), []byte(script), 0o755); err != nil {
		panic(err)
	}
	old := os.Getenv("PATH")
	fenceMu.Lock()
	fenceOld = old
	fenceMu.Unlock()
	os.Setenv("PATH", dir+string(os.PathListSeparator)+old)
	return dir, logPath, func() { os.Setenv("PATH", old) }
}

// LeakVerdict is the message that fails the test binary for a fence log's content, or "" when
// no test ran bd.
func LeakVerdict(pkg, logged string) string {
	lines := strings.Split(strings.TrimSpace(logged), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return ""
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("bd " + l + "\n")
	}
	b.WriteString(pkg + " tests must not run bd")
	return b.String()
}

// RealBd is the one way past the fence for a test whose subject is real bd. It skips unless
// MUGICREW_BD_TEST is set (and a bd exists), restores the PATH the fence displaced, and
// points BEADS_DIR at a fresh scratch graph, all undone at the test's cleanup. It returns the
// CLI-Core restore separately: useCLI installs bd.CLI() for the test and hands the previous
// Core back at cleanup. A test whose re-exec'd child already keeps the CLI Core ignores it
// and takes only the skip and the PATH.
func RealBd(t *testing.T) (useCLI func()) {
	t.Helper()
	if os.Getenv("MUGICREW_BD_TEST") == "" {
		t.Skip("set MUGICREW_BD_TEST=1 to run a test against real bd on a scratch graph")
	}
	fenceMu.Lock()
	old := fenceOld
	fenceMu.Unlock()
	if old != "" {
		t.Setenv("PATH", old)
	}
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	restoreCore := bd.Use(bd.CLI()) // provisioning execs bd; a package on the sealed Floor would refuse it
	provisionScratch(t, t.TempDir())
	restoreCore()
	return func() {
		t.Helper()
		t.Cleanup(bd.Use(bd.CLI()))
	}
}

// provisionScratch points this process's bd at a fresh graph under dir and returns the real
// (cli) core. It writes nothing until bd provably resolves to that graph.
func provisionScratch(t *testing.T, dir string) bd.Core {
	t.Helper()
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "BEADS_DB" || strings.HasPrefix(k, "BEADS_DOLT_") {
			t.Setenv(k, "") // registers the restore
			os.Unsetenv(k)
		}
	}
	beadsDir := filepath.Join(dir, ".beads")
	t.Setenv("BEADS_DIR", beadsDir)
	t.Setenv("BEADS_ACTOR", Actor)
	t.Cleanup(bd.PinActor(Actor))
	t.Cleanup(bd.PinGraph(beadsDir))

	if _, err := bd.RunIn(dir, "init", "--prefix", scratchPrefix, "--non-interactive", "-q", "--skip-agents", "--skip-hooks"); err != nil {
		t.Fatalf("bd init: %v", err)
	}
	if err := verifyScratch(dir, beadsDir); err != nil {
		t.Fatal(err)
	}
	return bd.CLI()
}

// verifyScratch fails unless bd resolves to the scratch .beads with the scratch prefix.
func verifyScratch(dir, beadsDir string) error {
	defer bd.Use(bd.CLI())() // the CLI itself, so an installed floor or fake never seals this guard
	got, err := bd.CLI().GraphDir(dir)
	if err != nil {
		return fmt.Errorf("bd where: %w", err)
	}
	gotReal, err1 := filepath.EvalSymlinks(got)
	wantReal, err2 := filepath.EvalSymlinks(beadsDir)
	if err1 != nil || err2 != nil || gotReal != wantReal {
		return fmt.Errorf("bd resolves to %q, not the scratch graph %q: refusing to write", got, beadsDir)
	}
	prefix, err := bd.RunIn(dir, "config", "get", "issue_prefix")
	if err != nil || strings.TrimSpace(prefix) != scratchPrefix {
		return fmt.Errorf("scratch issue_prefix = %q (%v), want %q: refusing to write", prefix, err, scratchPrefix)
	}
	return nil
}
