package bd

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExecBdDeadlineKillsAndReportsTimeout(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bd"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	SetDeadline(200 * time.Millisecond)
	t.Cleanup(func() { SetDeadline(0) })
	start := time.Now()
	_, err := execBd("", "list")
	if !errors.Is(err, ErrTimeout) || time.Since(start) > 10*time.Second {
		t.Errorf("err %v after %s", err, time.Since(start))
	}
	if retryable(err) {
		t.Error("a timeout must not retry")
	}
}

func TestExecBdErrorBeforeDeadlineIsItsOwn(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "bd"), []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	SetDeadline(5 * time.Second)
	t.Cleanup(func() { SetDeadline(0) })
	if _, err := execBd("", "list"); err == nil || errors.Is(err, ErrTimeout) {
		t.Errorf("err %v", err)
	}
}
