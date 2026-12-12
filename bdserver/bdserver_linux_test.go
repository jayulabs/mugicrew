package bdserver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// world is a fake beads dir plus a fake /proc tree.
type world struct {
	t       *testing.T
	beads   string
	proc    string
	locks   []string
	tcp     []string
	tcp6    []string
	nextIno int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, beads: t.TempDir(), proc: t.TempDir(), nextIno: 1000}
	w.write(filepath.Join(w.beads, "metadata.json"), `{"dolt_mode":"server","dolt_database":"db"}`)
	w.write(filepath.Join(w.beads, "dolt", "db", ".dolt", "noms", "LOCK"), "")
	orig := procDir
	procDir = w.proc
	t.Cleanup(func() { procDir = orig })
	return w
}

func (w *world) write(p, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) doltDir() string { return filepath.Join(w.beads, "dolt") }

// lockLine is a /proc/locks line for pid on the lock file, with the device's minor
// shifted by minorSkew.
func (w *world) lock(pid int, minorSkew uint32) {
	fi, err := os.Stat(filepath.Join(w.doltDir(), "db", ".dolt", "noms", "LOCK"))
	if err != nil {
		w.t.Fatal(err)
	}
	st := fi.Sys().(*syscall.Stat_t)
	w.locks = append(w.locks, fmt.Sprintf("%d: FLOCK  ADVISORY  WRITE %d %02x:%02x:%d 0 EOF",
		len(w.locks)+1, pid, unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))+minorSkew, st.Ino))
}

// proc lays pid with its cwd, argv and listening sockets (host hex, port).
type sock struct {
	hex  string
	port int
	v6   bool
}

func lo(port int) sock { return sock{"0100007F", port, false} }

func (w *world) proc1(pid int, cwd string, argv []string, socks ...sock) {
	dir := filepath.Join(w.proc, fmt.Sprint(pid))
	w.write(filepath.Join(dir, "cmdline"), strings.Join(argv, "\x00")+"\x00")
	if cwd != "" {
		if err := os.Symlink(cwd, filepath.Join(dir, "cwd")); err != nil {
			w.t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "fd"), 0o755); err != nil {
		w.t.Fatal(err)
	}
	for i, s := range socks {
		w.nextIno++
		if err := os.Symlink(fmt.Sprintf("socket:[%d]", w.nextIno), filepath.Join(dir, "fd", fmt.Sprint(i))); err != nil {
			w.t.Fatal(err)
		}
		row := fmt.Sprintf("%4d: %s:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 %d 1 0", i, s.hex, s.port, w.nextIno)
		if s.v6 {
			w.tcp6 = append(w.tcp6, row)
		} else {
			w.tcp = append(w.tcp, row)
		}
	}
}

// fdLink lays <proc>/<pid>/fd/<name> as a symlink to target, as an open file would be.
func (w *world) fdLink(pid int, name, target string) {
	dir := filepath.Join(w.proc, fmt.Sprint(pid), "fd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) lockFile() string { return filepath.Join(w.doltDir(), "db", ".dolt", "noms", "LOCK") }

func (w *world) flush() {
	hdr := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"
	w.write(filepath.Join(w.proc, "locks"), strings.Join(w.locks, "\n")+"\n")
	w.write(filepath.Join(w.proc, "net", "tcp"), hdr+strings.Join(w.tcp, "\n")+"\n")
	w.write(filepath.Join(w.proc, "net", "tcp6"), hdr+strings.Join(w.tcp6, "\n")+"\n")
}

func (w *world) files(pid, port string) {
	if pid != "" {
		w.write(filepath.Join(w.beads, "dolt-server.pid"), pid)
	}
	if port != "" {
		w.write(filepath.Join(w.beads, "dolt-server.port"), port)
	}
}

func (w *world) spawnArgv() []string {
	return []string{"/nix/dolt", "sql-server", "--config", filepath.Join(w.beads, "dolt-server-config.yaml")}
}

func TestProbe(t *testing.T) {
	const holder = 100
	cases := []struct {
		name      string
		setup     func(w *world)
		grade     Grade
		shape     Shape
		spawned   bool
		ports     []int
		dial      int
		reasonHas string
	}{
		{"healthy", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("100", "4000")
		}, Healthy, "", true, []int{4000}, 0, ""},
		{"stopped, no files", func(w *world) {}, Stopped, "", false, nil, 0, ""},
		{"stopped, stale files", func(w *world) {
			w.files("999", "5555")
		}, Stopped, "", false, nil, 0, ""},
		{"warn: port names holder, pid file wrong", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("999", "4000")
		}, Warn, "", true, []int{4000}, 4000, ""},
		{"warn: port file absent, config.yaml port dialled", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("100", "")
			w.write(filepath.Join(w.doltDir(), "config.yaml"), "listener:\n  host: 127.0.0.1\n  port: 4000\n")
		}, Warn, "", true, []int{4000}, 4000, ""},
		{"FAIL absent", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
		}, Fail, ShapeAbsent, true, []int{4000}, 0, ""},
		{"FAIL A dead pid", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("999", "5555")
		}, Fail, ShapeDeadPID, true, []int{4000}, 5555, ""},
		{"FAIL B live non-dolt pid", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.proc1(200, "/tmp", []string{"/bin/sleep", "100"})
			w.files("200", "5555")
		}, Fail, ShapeNonDolt, true, []int{4000}, 5555, ""},
		{"FAIL C live dolt, not the holder", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.proc1(200, "/elsewhere", []string{"/nix/dolt", "sql-server"}, lo(5555))
			w.files("200", "5555")
		}, Fail, ShapeOther, true, []int{4000}, 5555, ""},
		{"FAIL D holder pid, port it doesn't listen on", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("100", "5555")
		}, Fail, ShapeBadPort, true, []int{4000}, 5555, ""},
		{"FAIL D holder pid, port file absent, config port not the holder's", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("100", "")
			w.write(filepath.Join(w.doltDir(), "config.yaml"), "listener:\n  port: 5555\n")
		}, Fail, ShapeNoPort, true, []int{4000}, 5555, ""},
		{"not bd-spawned: cwd mismatch", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, "/srv/other", w.spawnArgv(), lo(4000))
			w.files("100", "4000")
		}, Healthy, "", false, []int{4000}, 0, ""},
		{"not bd-spawned: --config mismatch", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), []string{"/nix/dolt", "sql-server", "--config", "/etc/dolt.yaml"}, lo(4000))
			w.files("100", "4000")
		}, Healthy, "", false, []int{4000}, 0, ""},
		{"several loopback ports", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000), lo(4001))
			w.files("999", "4001")
		}, Warn, "", true, []int{4000, 4001}, 4001, ""},
		{"non-loopback listener ignored", func(w *world) {
			w.lock(holder, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000), sock{"00000000", 4002, false}, sock{"00000000000000000000000001000000", 4003, true})
			w.files("100", "4002")
		}, Fail, ShapeBadPort, true, []int{4000}, 4002, ""},
		{"lock differs only by device", func(w *world) {
			w.lock(holder, 1)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("999", "5555")
		}, Stopped, "", false, nil, 0, ""},
		{"dev skewed, holder has an fd to LOCK (btrfs)", func(w *world) {
			w.lock(holder, 1)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.fdLink(holder, "50", w.lockFile())
			w.files("100", "4000")
		}, Healthy, "", true, []int{4000}, 0, ""},
		{"dev skewed, fd links only to another file", func(w *world) {
			w.lock(holder, 1)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			other := filepath.Join(w.beads, "other")
			w.write(other, "")
			w.fdLink(holder, "50", other)
			w.files("100", "4000")
		}, Stopped, "", false, nil, 0, ""},
		{"dev skewed, fd directory unreadable", func(w *world) {
			w.lock(holder, 1)
			w.write(filepath.Join(w.proc, "100", "fd"), "not a directory")
		}, CannotTell, "", false, nil, 0, "pid 100"},
		{"dev skewed, holder's proc entry gone", func(w *world) {
			w.lock(holder, 1)
			w.files("100", "4000")
		}, Stopped, "", false, nil, 0, ""},
		{"two pids, matching dev and skewed dev confirmed by fd", func(w *world) {
			w.lock(holder, 0)
			w.lock(101, 1)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.proc1(101, w.doltDir(), w.spawnArgv())
			w.fdLink(101, "50", w.lockFile())
			w.files("100", "4000")
		}, CannotTell, "", false, nil, 0, "cannot tell: 2 processes"},
		{"several owners", func(w *world) {
			w.lock(holder, 0)
			w.lock(101, 0)
			w.proc1(holder, w.doltDir(), w.spawnArgv(), lo(4000))
			w.files("100", "4000")
		}, CannotTell, "", false, nil, 0, "cannot tell: 2 processes"},
		{"unreadable metadata.json", func(w *world) {
			os.Remove(filepath.Join(w.beads, "metadata.json"))
		}, CannotTell, "", false, nil, 0, "cannot tell: metadata.json unreadable"},
		{"holder's sockets unreadable", func(w *world) {
			w.lock(holder, 0)
		}, CannotTell, "", false, nil, 0, "cannot tell: reading pid 100's sockets"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			c.setup(w)
			w.flush()
			v := Probe(w.beads)
			if v.Grade != c.grade || v.Shape != c.shape {
				t.Fatalf("grade/shape = %v/%q, want %v/%q (%+v)", v.Grade, v.Shape, c.grade, c.shape, v)
			}
			if c.grade == CannotTell {
				if !strings.Contains(v.Reason, c.reasonHas) {
					t.Errorf("reason %q lacks %q", v.Reason, c.reasonHas)
				}
				return
			}
			if v.BdSpawned != c.spawned || fmt.Sprint(v.Ports) != fmt.Sprint(c.ports) {
				t.Errorf("spawned=%v ports=%v, want %v %v", v.BdSpawned, v.Ports, c.spawned, c.ports)
			}
			if c.grade >= Warn && v.Dial != c.dial && c.dial != 0 {
				t.Errorf("dial = %d, want %d", v.Dial, c.dial)
			}
		})
	}
}

func TestSafe(t *testing.T) {
	if (Verdict{Holder: 1, BdSpawned: true, Ports: []int{1}}).Safe() != true ||
		(Verdict{Holder: 1, BdSpawned: true, Ports: []int{1, 2}}).Safe() ||
		(Verdict{Holder: 1, Ports: []int{1}}).Safe() {
		t.Error("Safe wrong")
	}
}

func TestServerMode(t *testing.T) {
	d := t.TempDir()
	if _, err := ServerMode(d); err == nil {
		t.Error("missing metadata.json must error")
	}
	os.WriteFile(filepath.Join(d, "metadata.json"), []byte(`{"dolt_mode":"embedded"}`), 0o644)
	if ok, err := ServerMode(d); ok || err != nil {
		t.Errorf("embedded = %v, %v", ok, err)
	}
	os.WriteFile(filepath.Join(d, "metadata.json"), []byte(`{"dolt_mode":"server"}`), 0o644)
	if ok, err := ServerMode(d); !ok || err != nil {
		t.Errorf("server = %v, %v", ok, err)
	}
}
