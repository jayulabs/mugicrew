//go:build unix

package bdserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func fakeProbe(v Verdict) func(string) Verdict { return func(string) Verdict { return v } }

func readFile(t *testing.T, p string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(p)
	return string(b), err == nil
}

func TestRepointWritesExactBytesAndIsIdempotent(t *testing.T) {
	if !RewriteSupported {
		t.Skip("Repoint is Manual on this OS (RewriteSupported is false): no rewrite to assert")
	}
	dir := t.TempDir()
	p := fakeProbe(Verdict{Holder: 42, BdSpawned: true, Ports: []int{3307}})
	for i := 0; i < 2; i++ {
		if err := Repoint(dir, 42, 3307, p); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if s, _ := readFile(t, filepath.Join(dir, "dolt-server.pid")); s != "42" {
			t.Errorf("pid file = %q", s)
		}
		if s, _ := readFile(t, filepath.Join(dir, "dolt-server.port")); s != "3307" {
			t.Errorf("port file = %q", s)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
}

func TestRepointIsManualWhereRewriteUnsupported(t *testing.T) {
	if RewriteSupported {
		t.Skip("the rewrite is supported on this OS; the Manual outcome does not apply")
	}
	dir := t.TempDir()
	p := fakeProbe(Verdict{Holder: 42, BdSpawned: true, Ports: []int{3307}})
	err := Repoint(dir, 42, 3307, p)
	if err == nil || !strings.Contains(err.Error(), "Manual on this OS") {
		t.Fatalf("err = %v", err)
	}
	for _, f := range []string{"dolt-server.pid", "dolt-server.port"} {
		if _, ok := readFile(t, filepath.Join(dir, f)); ok {
			t.Errorf("%s written", f)
		}
	}
}

func TestRepointRefusesWhenReprobeDisagrees(t *testing.T) {
	for name, v := range map[string]Verdict{
		"other pid":      {Holder: 43, BdSpawned: true, Ports: []int{3307}},
		"not bd-spawned": {Holder: 42, Ports: []int{3307}},
		"other port":     {Holder: 42, BdSpawned: true, Ports: []int{3308}},
		"extra port":     {Holder: 42, BdSpawned: true, Ports: []int{3307, 3308}},
		"stopped":        {Grade: Stopped},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			err := Repoint(dir, 42, 3307, fakeProbe(v))
			if err == nil || !strings.Contains(err.Error(), "wrote nothing") {
				t.Fatalf("err = %v", err)
			}
			for _, f := range []string{"dolt-server.pid", "dolt-server.port"} {
				if _, ok := readFile(t, filepath.Join(dir, f)); ok {
					t.Errorf("%s written", f)
				}
			}
		})
	}
}

func TestRepointTimesOutOnHeldLock(t *testing.T) {
	if !RewriteSupported {
		t.Skip("Repoint is Manual on this OS (RewriteSupported is false): no rewrite to assert")
	}
	old := LockWait
	LockWait = 100 * time.Millisecond
	t.Cleanup(func() { LockWait = old })
	dir := t.TempDir()
	f, err := os.OpenFile(filepath.Join(dir, "dolt-server.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	probed := false
	start := time.Now()
	err = Repoint(dir, 42, 3307, func(string) Verdict { probed = true; return Verdict{} })
	if err == nil || !strings.Contains(err.Error(), "still held") || probed || time.Since(start) > 2*time.Second {
		t.Fatalf("err = %v, probed = %v, took %v", err, probed, time.Since(start))
	}
	if _, ok := readFile(t, filepath.Join(dir, "dolt-server.pid")); ok {
		t.Error("pid written")
	}
}

func TestRepointRefusesAnUnsafeVerdict(t *testing.T) {
	dir := t.TempDir()
	err := Repoint(dir, 42, 3307, fakeProbe(Verdict{Holder: 42, Ports: []int{3307}}))
	if err == nil || !strings.Contains(err.Error(), "wrote nothing") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := readFile(t, filepath.Join(dir, "dolt-server.pid")); ok {
		t.Error("pid file written")
	}
}

func TestHoldStartLockExcludesUntilReleased(t *testing.T) {
	old := LockWait
	LockWait = 100 * time.Millisecond
	t.Cleanup(func() { LockWait = old })
	dir := t.TempDir()
	release, err := HoldStartLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := HoldStartLock(dir); err == nil || !strings.Contains(err.Error(), "still held") {
		t.Fatalf("second hold: %v", err)
	}
	release()
	release2, err := HoldStartLock(dir)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	release2()
}
