// Package reap gives tests one call that kills every process holding a temp
// directory, so a test's bd or dolt sql-server never outlives it. Only tests
// import this package; it must not ship.
package reap

import "testing"

// Reap registers a t.Cleanup that kills every process whose working directory
// or an open file lies under dir. Call it right after creating dir and before
// starting any server under it: cleanups run last-in first-out, so it runs
// before Go removes a t.TempDir created earlier. dir must be unique to the
// test (such as a t.TempDir), never a shared parent like os.TempDir().
// Finding and reaping holders is never an error; a holder that survives
// SIGKILL is reported with t.Errorf. On non-Linux it does nothing.
func Reap(t testing.TB, dir string) {
	t.Helper()
	reap(t, dir)
}
