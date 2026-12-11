package bdserver

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

// lsofPath is the lsof binary the darwin seam runs, a var so tests point it at a
// fake or a missing one. The parsing is OS-neutral so it is tested on Linux, but
// only proc_darwin.go wires it into Probe; it was never exercised against a real
// Mac, so a verdict from it is detection only (see RewriteSupported).
var lsofPath = "lsof"

// lsofIsDolt tells a dolt sql-server pid from another opener of LOCK, a var so tests
// need no real process.
var lsofIsDolt = isDolt

// runLsof runs lsof with args from / (so lsof's own cwd is never a candidate).
// A missing or unstartable lsof is ErrUnsupported. lsof exits 1 when it finds
// nothing, or can't read some pids: its output still counts if it ran.
func runLsof(args ...string) ([]byte, error) {
	cmd := exec.Command(lsofPath, args...)
	cmd.Dir = "/"
	out, err := cmd.Output()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return nil, ErrUnsupported
	}
	return out, nil
}

// lsofLockOwners is every dolt sql-server pid that has lock open, which stands in
// for /proc/locks' FLOCK owners: one pid is the holder, several are cannot-tell.
// Another opener, such as a dolt CLI, is not a holder.
func lsofLockOwners(lock string) ([]int, error) {
	out, err := runLsof("-nP", "-F", "p", "--", lock)
	if err != nil {
		return nil, err
	}
	var owners []int
	for _, pid := range parseLsofPids(out) {
		if lsofIsDolt(pid) {
			owners = append(owners, pid)
		}
	}
	return owners, nil
}

// lsofListeners is pid's LISTEN sockets.
func lsofListeners(pid int) ([]Listener, error) {
	out, err := runLsof("-a", "-p", strconv.Itoa(pid), "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pn")
	if err != nil {
		return nil, err
	}
	return parseLsofListeners(out), nil
}

// lsofCwd is pid's working directory.
func lsofCwd(pid int) (string, error) {
	out, err := runLsof("-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-F", "pn")
	if err != nil {
		return "", err
	}
	for _, l := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(l, "n"); ok {
			return p, nil
		}
	}
	return "", errors.New("no cwd")
}

// parseLsofPids reads `lsof -F p` output: one p<pid> record per process, deduped.
func parseLsofPids(out []byte) []int {
	var pids []int
	for _, l := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(l, "p"); ok {
			if n, err := strconv.Atoi(s); err == nil && n > 0 && !contains(pids, n) {
				pids = append(pids, n)
			}
		}
	}
	return pids
}

// parseLsofListeners reads the n records of `lsof -nP -F pn`: 127.0.0.1:3307,
// *:3307, [::1]:3307. The host is kept as lsof prints it, so only 127.0.0.1
// matches the loopback bd dials.
func parseLsofListeners(out []byte) []Listener {
	var ls []Listener
	for _, l := range strings.Split(string(out), "\n") {
		name, ok := strings.CutPrefix(l, "n")
		if !ok {
			continue
		}
		i := strings.LastIndex(name, ":")
		if i < 0 {
			continue
		}
		p, err := strconv.Atoi(name[i+1:])
		if err != nil || p <= 0 {
			continue
		}
		ls = append(ls, Listener{name[:i], p})
	}
	return ls
}

// parseProcArgs reads a KERN_PROCARGS2 buffer: little-endian int32 argc, exec
// path, NUL padding, then argc NUL-terminated argv strings.
func parseProcArgs(raw []byte) []string {
	if len(raw) < 4 {
		return nil
	}
	argc := int(binary.LittleEndian.Uint32(raw))
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil
	}
	rest = bytes.TrimLeft(rest[i:], "\x00")
	var argv []string
	for len(argv) < argc && len(rest) > 0 {
		j := bytes.IndexByte(rest, 0)
		if j < 0 {
			j = len(rest)
		}
		argv = append(argv, string(rest[:j]))
		rest = rest[min(j+1, len(rest)):]
	}
	return argv
}
