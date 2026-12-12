package bdserver

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// RewriteSupported is true on Linux, where /proc/locks names the lock owner.
const RewriteSupported = true

// procDir is the process table root, a var so tests point it at a fake tree.
var procDir = "/proc"

// lockOwners is the pid of every FLOCK WRITE owner, in /proc/locks, of lock's
// inode. The dev field (hex major:minor) is only a fast path: a row whose dev
// equals the file's st_dev is accepted as is. A row whose inode matches but
// whose dev does not is confirmed by fd: its pid is kept only if one of its
// open fds is the same file as lock. This is what decides a dev mismatch
// because btrfs subvolumes report their own anonymous dev in stat, while
// /proc/locks reports the superblock's. A pid that has vanished is a stale row
// and dropped; a pid whose fd table can't be read is an error, never a guess.
// A missing lock file means no database yet: no owner.
func lockOwners(lock string) ([]int, error) {
	fi, err := os.Stat(lock)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock file unreadable: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, ErrUnsupported
	}
	major, minor, ino := uint64(unix.Major(uint64(st.Dev))), uint64(unix.Minor(uint64(st.Dev))), uint64(st.Ino)
	f, err := os.Open(filepath.Join(procDir, "locks"))
	if err != nil {
		return nil, fmt.Errorf("/proc/locks unreadable: %w", err)
	}
	defer f.Close()
	var pids []int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// 42: FLOCK  ADVISORY  WRITE 2222273 00:24:25372 0 EOF
		fs := strings.Fields(sc.Text())
		if len(fs) < 6 || fs[1] != "FLOCK" || fs[3] != "WRITE" {
			continue
		}
		parts := strings.Split(fs[5], ":")
		if len(parts) != 3 {
			continue
		}
		mj, e1 := strconv.ParseUint(parts[0], 16, 64)
		mn, e2 := strconv.ParseUint(parts[1], 16, 64)
		in, e3 := strconv.ParseUint(parts[2], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || in != ino {
			continue
		}
		pid, err := strconv.Atoi(fs[4])
		if err != nil {
			continue
		}
		if mj != major || mn != minor {
			ok, err := holdsFd(pid, fi)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		pids = append(pids, pid)
	}
	return pids, sc.Err()
}

// holdsFd reports whether one of pid's open fds is the file fi. A pid that is
// gone holds nothing; an fd table that can't be read is an error naming pid.
func holdsFd(pid int, fi os.FileInfo) (bool, error) {
	dir := filepath.Join(procDir, strconv.Itoa(pid), "fd")
	fds, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading pid %d's fds: %w", pid, err)
	}
	for _, fd := range fds {
		if st, err := os.Stat(filepath.Join(dir, fd.Name())); err == nil && os.SameFile(fi, st) {
			return true, nil
		}
	}
	return false, nil
}

// listeners is pid's LISTEN (0A) sockets: the /proc/net/tcp and tcp6 rows whose
// inode is one of the socket:[…] links in /proc/<pid>/fd.
func listeners(pid int) ([]Listener, error) {
	fds, err := os.ReadDir(filepath.Join(procDir, strconv.Itoa(pid), "fd"))
	if err != nil {
		return nil, err
	}
	inodes := map[string]bool{}
	for _, fd := range fds {
		l, err := os.Readlink(filepath.Join(procDir, strconv.Itoa(pid), "fd", fd.Name()))
		if err != nil {
			continue
		}
		if in, ok := strings.CutPrefix(l, "socket:["); ok {
			inodes[strings.TrimSuffix(in, "]")] = true
		}
	}
	var out []Listener
	for _, table := range []string{"tcp", "tcp6"} {
		f, err := os.Open(filepath.Join(procDir, "net", table))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) < 10 || fs[3] != "0A" || !inodes[fs[9]] {
				continue
			}
			addr, port, ok := strings.Cut(fs[1], ":")
			if !ok {
				continue
			}
			p, err := strconv.ParseUint(port, 16, 32)
			if err != nil {
				continue
			}
			out = append(out, Listener{hostOf(addr), int(p)})
		}
		f.Close()
	}
	return out, nil
}

// hostOf renders a /proc/net/tcp address. IPv4 is one little-endian hex word:
// 0100007F is 127.0.0.1. An IPv6 address is returned as its hex, so it never
// equals 127.0.0.1 (the IPv4-mapped loopback is not what bd dials).
func hostOf(hex string) string {
	if len(hex) != 8 {
		return hex
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return hex
	}
	return fmt.Sprintf("%d.%d.%d.%d", n&0xff, n>>8&0xff, n>>16&0xff, n>>24&0xff)
}

func procCwd(pid int) (string, error) {
	return os.Readlink(filepath.Join(procDir, strconv.Itoa(pid), "cwd"))
}

func procArgv(pid int) []string {
	raw, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "cmdline"))
	if err != nil || len(raw) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
}

func pidAlive(pid int) bool {
	_, err := os.Stat(filepath.Join(procDir, strconv.Itoa(pid)))
	return err == nil
}
