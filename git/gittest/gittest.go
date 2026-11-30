// Package gittest holds the git setup shared by the tests of packages that take the land lock.
package gittest

import (
	"os"
	"os/exec"
	"testing"
)

// EnterScratchRepo chdirs into a fresh empty git repo and returns a func that removes it.
// The land lock lives in the cwd's git common dir, so a test run in a scratch repo
// neither needs a checkout (the nix sandbox has none) nor locks the live one. It panics
// on failure, for a TestMain.
func EnterScratchRepo(pattern string) (cleanup func()) {
	scratch, err := os.MkdirTemp("", pattern)
	if err != nil {
		panic(err)
	}
	if out, err := exec.Command("git", "-C", scratch, "init", "-q").CombinedOutput(); err != nil {
		panic(string(out))
	}
	if err := os.Chdir(scratch); err != nil {
		panic(err)
	}
	return func() { os.RemoveAll(scratch) }
}

// InScratchRepo is EnterScratchRepo for one test: it chdirs into a fresh git repo until the
// test ends, so a test that takes the real land lock locks neither the live checkout nor a
// sandbox with none.
func InScratchRepo(t testing.TB) {
	t.Helper()
	scratch := t.TempDir()
	if out, err := exec.Command("git", "-C", scratch, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(scratch)
}
