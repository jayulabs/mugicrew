package contexts

import (
	"fmt"
	"os"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

// TestMain runs every test on the sealed floor behind the failing-bd fence (ADR 0467): none
// reaches the live Bead Graph or the bd CLI, and one that runs bd fails the binary with the leak
// verdict. A test that wants a graph seeds its own bdtest fake.
func TestMain(m *testing.M) {
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("contexts")
	restoreCore := bd.Use(bdtest.Floor())
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("contexts", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}
