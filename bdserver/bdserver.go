// Package bdserver finds the dolt sql-server that holds a Workspace's bd
// database, from files and the process table alone, never through bd (ADR 0473).
// The decision logic is the prototype's probe (Spec mc-hkcm1 D1); process facts
// sit behind a per-OS seam (proc_linux.go, proc_other.go) as liveness's do.
package bdserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Shape is how a FAIL verdict's files disagree with the holder.
type Shape string

const (
	ShapeNone    Shape = ""
	ShapeAbsent  Shape = "files absent"
	ShapeDeadPID Shape = "A: the pid file names a dead process"
	ShapeNonDolt Shape = "B: the pid file names a live process that is not a dolt sql-server"
	ShapeOther   Shape = "C: the pid file names a live dolt sql-server that is not the holder"
	ShapeBadPort Shape = "D: the pid file names the holder, but the port file names a port it does not listen on"
	ShapeNoPort  Shape = "D: the pid file names the holder, the port file is absent, and the port bd dials instead (config.yaml's listener.port) is not one the holder listens on"
)

// Grade is a verdict's severity.
type Grade int

const (
	Healthy     Grade = iota // ok: the files name the holder
	Stopped                  // ok: no process holds the lock
	Warn                     // bd dials one of the holder's ports, the pid file is wrong
	Fail                     // bd dials a port the holder does not listen on
	CannotTell               // warn: the probe never guesses a holder
	Unsupported              // skip: this OS cannot be inspected
)

// Verdict is what Probe found.
type Verdict struct {
	Grade     Grade
	FilePID   string // dolt-server.pid's text, "" when absent
	FilePort  string // dolt-server.port's text, "" when absent
	Holder    int    // the lock owner's pid, 0 for none
	Cwd       string
	Cmdline   string
	Ports     []int // the holder's 127.0.0.1 LISTEN ports
	BdSpawned bool
	Dial      int // the port bd will dial, 0 when unknown
	Shape     Shape
	Reason    string // the CannotTell or Unsupported reason
}

// Safe reports whether the verdict meets the rewrite's conditions: a bd-spawned
// holder on exactly one loopback port (ADR 0473 §3), on an OS where the lock
// owner is derived unambiguously: never darwin.
func (v Verdict) Safe() bool {
	return RewriteSupported && v.Holder != 0 && v.BdSpawned && len(v.Ports) == 1
}

// ErrUnsupported is a seam's answer when the OS can't be inspected.
var ErrUnsupported = errors.New("cannot inspect processes")

// Listener is one LISTEN socket of a process.
type Listener struct {
	Host string
	Port int
}

// Probe reads beadsDir's server files and the process table. It never calls bd.
func Probe(beadsDir string) Verdict {
	doltDir := filepath.Join(beadsDir, "dolt")
	db, err := doltDatabase(beadsDir)
	if err != nil {
		return Verdict{Grade: CannotTell, Reason: "cannot tell: " + err.Error()}
	}
	lock := filepath.Join(doltDir, db, ".dolt", "noms", "LOCK")
	owners, err := lockOwners(lock)
	switch {
	case errors.Is(err, ErrUnsupported):
		return Verdict{Grade: Unsupported, Reason: err.Error()}
	case err != nil:
		return Verdict{Grade: CannotTell, Reason: "cannot tell: " + err.Error()}
	case len(owners) > 1:
		return Verdict{Grade: CannotTell, Reason: fmt.Sprintf("cannot tell: %d processes hold the database lock (%v)", len(owners), owners)}
	case len(owners) == 0:
		return Verdict{Grade: Stopped}
	}
	holder := owners[0]
	v := Verdict{Holder: holder}
	v.FilePID = readTrim(filepath.Join(beadsDir, "dolt-server.pid"))
	v.FilePort = readTrim(filepath.Join(beadsDir, "dolt-server.port"))
	v.Cwd, _ = procCwd(holder)
	v.Cmdline = strings.Join(procArgv(holder), " ")
	ls, err := listeners(holder)
	if err != nil {
		return Verdict{Grade: CannotTell, Holder: holder, Reason: fmt.Sprintf("cannot tell: reading pid %d's sockets: %v", holder, err)}
	}
	for _, l := range ls {
		if l.Host == "127.0.0.1" {
			v.Ports = append(v.Ports, l.Port)
		}
	}
	v.BdSpawned = sameDir(v.Cwd, doltDir) && hasConfigArg(procArgv(holder), filepath.Join(beadsDir, "dolt-server-config.yaml"))

	filePID, pidOK := atoi(v.FilePID)
	filePort, portOK := atoi(v.FilePort)
	if pidOK && filePID == holder && portOK && contains(v.Ports, filePort) {
		v.Grade = Healthy
		return v
	}
	switch {
	case portOK:
		v.Dial = filePort
	case v.FilePort == "":
		v.Dial = configPort(filepath.Join(doltDir, "config.yaml"))
	}
	if v.Dial != 0 && contains(v.Ports, v.Dial) {
		v.Grade = Warn
		return v
	}
	v.Grade = Fail
	v.Shape = shape(v, filePID, pidOK, holder)
	return v
}

func shape(v Verdict, filePID int, pidOK bool, holder int) Shape {
	switch {
	case v.FilePID == "":
		return ShapeAbsent
	case !pidOK || !pidAlive(filePID):
		return ShapeDeadPID
	case filePID == holder && v.FilePort == "":
		return ShapeNoPort
	case filePID == holder:
		return ShapeBadPort
	case !isDolt(filePID):
		return ShapeNonDolt
	default:
		return ShapeOther
	}
}

func isDolt(pid int) bool {
	argv := procArgv(pid)
	for i, a := range argv {
		if strings.HasSuffix(filepath.Base(a), "dolt") {
			for _, b := range argv[i+1:] {
				if b == "sql-server" {
					return true
				}
			}
		}
	}
	return false
}

// readMetadata is beadsDir's metadata.json fields the probe reads.
func readMetadata(beadsDir string) (db, mode string, err error) {
	raw, err := os.ReadFile(filepath.Join(beadsDir, "metadata.json"))
	if err != nil {
		return "", "", fmt.Errorf("metadata.json unreadable: %w", err)
	}
	var m struct {
		DB   string `json:"dolt_database"`
		Mode string `json:"dolt_mode"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", fmt.Errorf("metadata.json unreadable: %w", err)
	}
	return m.DB, m.Mode, nil
}

func doltDatabase(beadsDir string) (string, error) {
	db, _, err := readMetadata(beadsDir)
	if err != nil {
		return "", err
	}
	if db == "" {
		return "", errors.New("metadata.json names no dolt_database")
	}
	return db, nil
}

// ServerMode reports whether beadsDir's metadata.json reads "dolt_mode":"server".
// An unreadable file is an error, so the caller can skip with the reason.
func ServerMode(beadsDir string) (bool, error) {
	_, mode, err := readMetadata(beadsDir)
	return mode == "server", err
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

func atoi(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0
}

func contains(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return resolve(a) == resolve(b)
}

func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// hasConfigArg reports whether argv carries --config <path> (or --config=path).
func hasConfigArg(argv []string, path string) bool {
	for i, a := range argv {
		if a == "--config" && i+1 < len(argv) && sameFile(argv[i+1], path) {
			return true
		}
		if p, ok := strings.CutPrefix(a, "--config="); ok && sameFile(p, path) {
			return true
		}
	}
	return false
}

func sameFile(a, b string) bool { return resolve(a) == resolve(b) }

// configPort is listener.port from a dolt config.yaml, 0 when absent.
func configPort(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	in := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			in = trimmed == "listener:"
			continue
		}
		if in {
			if v, ok := strings.CutPrefix(trimmed, "port:"); ok {
				n, _ := atoi(strings.Trim(strings.TrimSpace(v), `"'`))
				return n
			}
		}
	}
	return 0
}
