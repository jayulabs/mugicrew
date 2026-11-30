package git

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A kill reports git's stderr verbatim and takes the whole group (a transport child) with it.
func TestRunDeadlineKillsTheGroupAndKeepsStderr(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	stub := "#!/bin/sh\necho 'fatal: still connecting' >&2\nsleep 30 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := RunDeadline(dir, 300*time.Millisecond, "fetch")
	if err == nil || !strings.Contains(err.Error(), "fatal: still connecting") {
		t.Fatalf("err = %v, want git's stderr verbatim", err)
	}
	raw, _ := os.ReadFile(pidFile)
	var pid int
	for _, c := range strings.TrimSpace(string(raw)) {
		pid = pid*10 + int(c-'0')
	}
	time.Sleep(100 * time.Millisecond)
	if pid == 0 || syscall.Kill(pid, 0) == nil {
		t.Errorf("child %d outlived the kill (or never started)", pid)
	}
}
