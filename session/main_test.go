package session

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/git"
)

// realIntegrateIn is integrateIn's production body, kept for the one test that runs it.
var realIntegrateIn = integrateIn

// TestMain runs every test on the sealed floor behind the failing-bd fence (ADR 0461, ADR 0463):
// none reaches the live Bead Graph or the bd CLI, and one that runs bd fails the binary with the
// leak verdict. A test that wants a graph seeds its own bdtest fake.
func TestMain(m *testing.M) {
	// A launcher child (TestLaunchTUIRealTmux, the nestedprefix cases) runs before the pin, fence
	// and floor: it reaches no bd, and exits without a leak verdict or a bdguard* dir.
	if sock := os.Getenv(launcherSock); sock != "" {
		launchTUI(sock, filepath.Dir(sock), os.Getenv(launcherExe))
		os.Exit(0)
	}
	// The real checkout's marker, resolved before any stub: a run that leaves it behind
	// changes how this Device's Work log behaves, so it fails the suite below.
	marker, markerBefore := "", false
	if dir, err := git.CommonDir(); err == nil {
		marker = filepath.Join(dir, "mugicrew", WorklogMarker)
		_, serr := os.Stat(marker)
		markerBefore = serr == nil
	}
	// Throwaway tmux servers get /bin/sh panes: killing one must not hang up a login shell mid-startup, which dumps core.
	os.Setenv("SHELL", "/bin/sh")
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("session")
	restoreCore := bd.Use(bdtest.Floor())
	// A forgotten integrateIn stub would fork this binary as `session.test integrate`, which runs
	// the whole suite as a child (CREW.md's backstop fork trap): refuse and fail the test instead.
	// The panic names the calling test in its stack.
	integrateIn = func(wt string, _ io.Writer) int {
		panic("integrateIn called unstubbed (cwd " + wt + "): install stubBackstop's integrateIn stub")
	}
	syncPublished = func(string) {}               // never reach a sync remote
	worklogEnabled = func() bool { return false } // never read the checkout's config or reach a graph
	worklogUsed = func() bool { return false }    // never read the checkout's marker
	worklogMarkUsed = func() {}                   // never write the checkout's marker
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("session", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	if marker != "" && !markerBefore {
		if _, err := os.Stat(marker); err == nil {
			fmt.Fprintf(os.Stderr, "session: the suite left the Work log marker %s in the real checkout; a test reached worklogMarkUsed unsealed\n", marker)
			code = 1
		}
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}

// A throwaway -f /dev/null server takes /bin/sh as its default-shell, whatever the human's $SHELL.
func TestThrowawayServerDefaultShell(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	t.Cleanup(func() { tmuxCmd(sock, "kill-server").Run() })
	if out, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-sh").CombinedOutput(); err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, out)
	}
	out, err := tmuxCmd(sock, "show-options", "-gv", "default-shell").CombinedOutput()
	if err != nil {
		t.Fatalf("tmux show-options: %v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "/bin/sh" {
		t.Errorf("default-shell = %q, want /bin/sh", got)
	}
}
