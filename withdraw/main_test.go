package withdraw

import (
	"fmt"
	"os"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

// TestMain runs every test on the sealed floor behind the failing-bd fence (ADR 0467): none
// reaches the live Bead Graph or the bd CLI, and one that runs bd fails the binary with the
// leak verdict. A test that wants a graph seeds its own bdtest fake with seeded. BEADS_DIR is
// pointed at a package temp dir after the floor and fence, so a test that takes the real
// liveness holds without seeding never takes them under the live graph's directory.
func TestMain(m *testing.M) {
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("withdraw")
	restoreCore := bd.Use(bdtest.Floor())
	beadsDir, err := os.MkdirTemp("", "withdraw-beads")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("BEADS_DIR", beadsDir)
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("withdraw", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	os.RemoveAll(guardDir)
	os.RemoveAll(beadsDir)
	os.Exit(code)
}
