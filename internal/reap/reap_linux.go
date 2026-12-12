//go:build linux

package reap

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// reaper holds the seams: the /proc root, the signal sender and the waits.
type reaper struct {
	proc   string
	signal func(pid int, sig syscall.Signal)
	grace  time.Duration
	bound  time.Duration
	errorf func(format string, args ...any)
}

func reap(t testing.TB, dir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("reap: %v", err)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	r := &reaper{proc: "/proc", grace: 5 * time.Second, bound: 2 * time.Second, errorf: t.Errorf,
		signal: func(pid int, sig syscall.Signal) { _ = syscall.Kill(pid, sig) }}
	t.Cleanup(func() { r.reap(abs) })
}

func (r *reaper) reap(dir string) {
	holders := r.holders(dir)
	if len(holders) == 0 {
		return
	}
	for _, p := range holders {
		r.signal(p, syscall.SIGTERM)
	}
	left := r.wait(holders, r.grace)
	if len(left) == 0 {
		return
	}
	for _, p := range left {
		r.signal(p, syscall.SIGKILL)
	}
	for _, p := range r.wait(left, r.bound) {
		r.errorf("reap: pid %d survived SIGKILL: %s", p, r.cmdline(p))
	}
}

// holders lists every other process whose cwd or an fd link is dir or under it.
func (r *reaper) holders(dir string) []int {
	ents, err := os.ReadDir(r.proc)
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var out []int
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		if r.holds(pid, dir) {
			out = append(out, pid)
		}
	}
	return out
}

func (r *reaper) holds(pid int, dir string) bool {
	base := filepath.Join(r.proc, strconv.Itoa(pid))
	if under(readlink(filepath.Join(base, "cwd")), dir) {
		return true
	}
	fds, err := os.ReadDir(filepath.Join(base, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if under(readlink(filepath.Join(base, "fd", fd.Name())), dir) {
			return true
		}
	}
	return false
}

func readlink(p string) string {
	s, err := os.Readlink(p)
	if err != nil {
		return ""
	}
	return s
}

func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// wait polls until every pid has exited or d passes, returning those left.
func (r *reaper) wait(pids []int, d time.Duration) []int {
	deadline := time.Now().Add(d)
	for {
		var left []int
		for _, p := range pids {
			if r.alive(p) {
				left = append(left, p)
			}
		}
		if len(left) == 0 || time.Now().After(deadline) {
			return left
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// alive is false for a vanished process and for a zombie awaiting its parent.
func (r *reaper) alive(pid int) bool {
	b, err := os.ReadFile(filepath.Join(r.proc, strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	if i < 0 || i+2 >= len(s) {
		return true
	}
	return s[i+2] != 'Z' && s[i+2] != 'X'
}

func (r *reaper) cmdline(pid int) string {
	b, err := os.ReadFile(filepath.Join(r.proc, strconv.Itoa(pid), "cmdline"))
	if err != nil {
		return fmt.Sprintf("<unreadable: %v>", err)
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
}
