package remnant

import (
	"fmt"
	"os"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git/gittest"
)

// TestMain runs the package on the sealed floor behind the shared bd fence (ADR 0470): a
// test that seeds no fake reads nothing and fails on a write, and none reaches the live
// graph. It runs in a scratch repo, so the land lock inside AppendLines and
// NewRemnantOffshoot flocks a scratch repo, and discards the event log, so CarryOrdering's
// record never reaches the Workspace.
func TestMain(m *testing.M) {
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("remnant")
	restoreCore := bd.Use(bdtest.Floor())
	eventlogtest.Discard()
	cleanRepo := gittest.EnterScratchRepo("remnant-test-*")
	code := m.Run()
	cleanRepo()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("remnant", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}
