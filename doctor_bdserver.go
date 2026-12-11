package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"jayulabs.org/mugicrew/bdserver"
	"jayulabs.org/mugicrew/git"
)

// doctorHolderProbe is the bd sql-server row's probe, a var so tests stub it. It
// reads files and the process table only, never bd (ADR 0473).
var doctorHolderProbe = bdserver.Probe

// bdServerPre is the bd sql-server row's precondition (ADR 0302).
const bdServerPre = "the dolt sql-server holding the database is the one bd's pid and port files name"

// resolveBeadsDir finds the beads dir without bd (Spec D2): BEADS_DIR if set, else
// <root>/.beads, following .beads/redirect. ok is false, with why, when only bd
// could say (a route, or a redirect that doesn't resolve).
func resolveBeadsDir(root string) (dir, why string, ok bool) {
	dir = os.Getenv("BEADS_DIR")
	if dir == "" {
		dir = filepath.Join(root, ".beads")
	}
	for range 5 {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			return "", "the beads dir needs bd to resolve (no " + dir + ")", false
		}
		raw, err := os.ReadFile(filepath.Join(dir, "redirect"))
		if err != nil {
			return dir, "", true
		}
		target := strings.TrimSpace(string(raw))
		if target == "" {
			return "", "the beads dir needs bd to resolve (empty redirect in " + dir + ")", false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(dir), target)
		}
		dir = target
	}
	return "", "the beads dir needs bd to resolve (redirect loop)", false
}

// bdServerMismatch records that this doctor run's bd sql-server row FAILed (Spec
// D4). Every later row that calls bd's server reads it through bdMismatchSkip and
// skips without calling bd. checkBdSQLServer rewrites it on every run, so a re-check
// after doctor fix grades afresh; it is never read before that row runs.
var bdServerMismatch bool

const bdMismatchDetail = "bd sql-server mismatch"

// bdMismatchSkip is the skip row a bd-calling row returns while the bd sql-server
// row's FAIL stands.
func bdMismatchSkip(names ...string) []result {
	var out []result
	for _, n := range names {
		out = append(out, quiet(stSkip, n, bdMismatchDetail))
	}
	return out
}

// checkBdSQLServer is the bd sql-server row: the dolt sql-server holding the
// Workspace's database, graded by the port bd dials (ADR 0473). It runs before
// every row that calls bd.
func checkBdSQLServer(root string) []result {
	bdServerMismatch = false
	const name = "bd sql-server"
	skip := func(why string) []result { return []result{quiet(stSkip, name, why)} }
	if root == "" {
		return skip("no git repo")
	}
	beads, why, ok := resolveBeadsDir(root)
	if !ok {
		return skip(why)
	}
	server, err := bdserver.ServerMode(beads)
	if err != nil {
		return skip("metadata.json unreadable: " + err.Error())
	}
	if !server {
		return skip("not a server-mode store")
	}
	v := doctorHolderProbe(beads)
	switch v.Grade {
	case bdserver.Unsupported:
		return skip(v.Reason)
	case bdserver.Stopped:
		return []result{quiet(stOK, name, "stopped (no process holds the database)")}
	case bdserver.Healthy:
		return []result{quiet(stOK, name, fmt.Sprintf("pid %d on port %d", v.Holder, portOf(v)))}
	case bdserver.CannotTell:
		return []result{problem(stWarn, name, v.Reason, bdServerPre, bdServerFix(beads, v))}
	case bdserver.Warn:
		detail := fmt.Sprintf("pid %d holds the database on %s; bd dials port %d so bd works, but the pid file says %s and bd dolt stop would miss the holder",
			v.Holder, portList(v.Ports), v.Dial, fileSays(v.FilePID))
		if v.FilePort == "" && v.FilePID == strconv.Itoa(v.Holder) {
			detail = fmt.Sprintf("pid %d holds the database on %s and the pid file names it; the port file is absent, so bd dials config.yaml's port %d, which the holder listens on, and bd works",
				v.Holder, portList(v.Ports), v.Dial)
		}
		return []result{problem(stWarn, name, detail, bdServerPre, bdServerFix(beads, v))}
	}
	bdServerMismatch = true
	detail := fmt.Sprintf("pid %d holds the database on %s; pid file says %s, port file says %s: %s",
		v.Holder, portList(v.Ports), fileSays(v.FilePID), fileSays(v.FilePort), v.Shape)
	return []result{problem(stFail, name, detail, bdServerPre, bdServerFix(beads, v))}
}

// portOf is the healthy verdict's port: the port file's.
func portOf(v bdserver.Verdict) int {
	n, _ := strconv.Atoi(v.FilePort)
	return n
}

func fileSays(s string) string {
	if s == "" {
		return "absent"
	}
	return strconv.Quote(s)
}

func portList(ports []int) string {
	if len(ports) == 0 {
		return "no loopback port"
	}
	var s []string
	for _, p := range ports {
		s = append(s, "127.0.0.1:"+strconv.Itoa(p))
	}
	return strings.Join(s, ", ")
}

// bdServerFix is the row's fix. It is Safe only for a bd-spawned holder on exactly
// one loopback port, on Linux (ADR 0473 §3): mugicrew bdserver repoint re-points
// bd's files under bd's start mutex. The Manual steps stay as its fallback. Doctor
// never kills.
func bdServerFix(beads string, v bdserver.Verdict) fix {
	f := bdServerManual(beads, v)
	if v.Grade != bdserver.Warn && v.Grade != bdserver.Fail || doctorOS != "linux" || !v.Safe() {
		return f
	}
	exe := "mugicrew"
	if p, err := doctorExe(); err == nil && p != "" {
		exe = p
	}
	f.safe = []string{exe, "bdserver", "repoint", "--pid", strconv.Itoa(v.Holder), "--port", strconv.Itoa(v.Ports[0])}
	return f
}

// runBdServerRepoint is `mugicrew bdserver repoint --pid N --port P`, the Safe fix
// of the bd sql-server row. It never calls bd.
func runBdServerRepoint(argv []string, w io.Writer) error {
	if len(argv) == 0 || argv[0] != "repoint" {
		return errors.New("usage: mugicrew bdserver repoint --pid <holder> --port <port>")
	}
	fs := flag.NewFlagSet("bdserver repoint", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pid := fs.Int("pid", 0, "")
	port := fs.Int("port", 0, "")
	if err := fs.Parse(argv[1:]); err != nil || fs.NArg() != 0 || *pid <= 0 || *port <= 0 {
		return errors.New("usage: mugicrew bdserver repoint --pid <holder> --port <port>")
	}
	root, err := git.RepoRoot()
	if err != nil {
		return fmt.Errorf("bdserver repoint: %w", err)
	}
	beads, why, ok := resolveBeadsDir(root)
	if !ok {
		return fmt.Errorf("bdserver repoint: %s", why)
	}
	if err := bdserver.Repoint(beads, *pid, *port, doctorHolderProbe); err != nil {
		return fmt.Errorf("bdserver repoint: %w", err)
	}
	fmt.Fprintf(w, "bd's pid and port files now name pid %d on port %d\n", *pid, *port)
	return nil
}

func bdServerManual(beads string, v bdserver.Verdict) fix {
	if v.Holder == 0 {
		return manual("bd-sql-server",
			"find the process holding the database with `lsof "+filepath.Join(beads, "dolt", "<database>", ".dolt", "noms", "LOCK")+"`, then stop it or adopt it as below",
			"adopt a holder on purpose: `rm "+filepath.Join(beads, "dolt-server.pid")+"`, write its port to `"+filepath.Join(beads, "dolt-server.port")+"`, then `bd dolt start` (needs lsof on PATH)")
	}
	pid := strconv.Itoa(v.Holder)
	pf, portf := filepath.Join(beads, "dolt-server.pid"), filepath.Join(beads, "dolt-server.port")
	var steps []string
	steps = append(steps,
		fmt.Sprintf("holder: pid %s on %s; stop it if you started it by hand or with systemd", pid, portList(v.Ports)))
	if len(v.Ports) > 1 {
		steps = append(steps, fmt.Sprintf("or adopt it on purpose with a port you choose from %s: `rm %s`, write that port to `%s`, then `bd dolt start` (needs lsof on PATH)",
			portList(v.Ports), pf, portf))
		steps = append(steps, fmt.Sprintf("or `kill -TERM %s` and delete `%s` and `%s`; this drops every session's connection and skips bd's working-set flush", pid, pf, portf))
	} else {
		port := "its port"
		if len(v.Ports) == 1 {
			port = strconv.Itoa(v.Ports[0])
		}
		steps = append(steps, fmt.Sprintf("or adopt it on purpose: `rm %s`, write %s to `%s`, then `bd dolt start` (needs lsof on PATH)", pf, port, portf))
	}
	return manual("bd-sql-server", steps...)
}
