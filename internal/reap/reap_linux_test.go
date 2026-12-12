//go:build linux

package reap

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func start(t *testing.T, dir string, name string, args ...string) *exec.Cmd {
	t.Helper()
	c := exec.Command(name, args...)
	c.Dir = dir
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	return c
}

func gone(c *exec.Cmd) bool {
	done := make(chan struct{})
	go func() { c.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(3 * time.Second):
		return false
	}
}

func TestReapKillsHoldersAndSparesOutsiders(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	cwd := start(t, dir, "sleep", "300")
	file := filepath.Join(dir, "f")
	os.WriteFile(file, nil, 0o644)
	fd := start(t, outside, "sh", "-c", "exec 3<"+file+"; exec sleep 300")
	control := start(t, outside, "sleep", "300")
	time.Sleep(200 * time.Millisecond)

	abs, _ := filepath.EvalSymlinks(dir)
	r := &reaper{proc: "/proc", grace: 5 * time.Second, bound: 2 * time.Second, errorf: t.Errorf,
		signal: func(pid int, sig syscall.Signal) { syscall.Kill(pid, sig) }}
	r.reap(abs)

	if !gone(cwd) || !gone(fd) {
		t.Fatal("holders survived")
	}
	if syscall.Kill(control.Process.Pid, 0) != nil {
		t.Fatal("control process was killed")
	}
}

func TestReapEscalatesToSIGKILL(t *testing.T) {
	dir := t.TempDir()
	c := start(t, dir, "sh", "-c", "trap '' TERM; while :; do sleep 1; done")
	time.Sleep(300 * time.Millisecond)
	abs, _ := filepath.EvalSymlinks(dir)
	r := &reaper{proc: "/proc", grace: 300 * time.Millisecond, bound: 2 * time.Second, errorf: t.Errorf,
		signal: func(pid int, sig syscall.Signal) { syscall.Kill(pid, sig) }}
	r.reap(abs)
	if !gone(c) {
		t.Fatal("SIGTERM-ignoring holder survived")
	}
}

func TestReapReportsSurvivor(t *testing.T) {
	dir := t.TempDir()
	c := start(t, dir, "sleep", "300")
	abs, _ := filepath.EvalSymlinks(dir)
	var msgs []string
	r := &reaper{proc: "/proc", grace: 50 * time.Millisecond, bound: 50 * time.Millisecond,
		errorf: func(f string, a ...any) { msgs = append(msgs, strings.TrimSpace(sprintf(f, a...))) },
		signal: func(int, syscall.Signal) {}}
	r.reap(abs)
	if len(msgs) != 1 || !strings.Contains(msgs[0], itoa(c.Process.Pid)) || !strings.Contains(msgs[0], "sleep 300") {
		t.Fatalf("msgs = %q", msgs)
	}
}
