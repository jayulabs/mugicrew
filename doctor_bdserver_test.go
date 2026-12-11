package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
)

func serverMeta(t *testing.T, beads, body string) {
	t.Helper()
	if err := os.MkdirAll(beads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beads, "metadata.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const serverJSON = `{"dolt_mode":"server","dolt_database":"db"}`

func bdServerRow(t *testing.T) result {
	t.Helper()
	for _, r := range doctorRows() {
		if r.name == "bd sql-server" {
			return r
		}
	}
	t.Fatal("no bd sql-server row")
	return result{}
}

func TestDoctorBdSQLServerRowOrder(t *testing.T) {
	root := doctorWS(t)
	serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
	var names []string
	for _, r := range doctorRows() {
		names = append(names, r.name)
	}
	g, s, b := -1, -1, -1
	for i, n := range names {
		switch n {
		case "git repo":
			g = i
		case "bd sql-server":
			s = i
		case "bead graph":
			b = i
		}
	}
	if g < 0 || s != g+1 || b != s+1 {
		t.Errorf("order = %v", names)
	}
}

func TestDoctorBdSQLServerGrading(t *testing.T) {
	cases := []struct {
		name     string
		v        bdserver.Verdict
		st       status
		detail   []string
		fixHas   []string
		exitCode int
	}{
		{"healthy", bdserver.Verdict{Grade: bdserver.Healthy, Holder: 7, FilePort: "4000"}, stOK, []string{"pid 7", "port 4000"}, nil, 0},
		{"stopped", bdserver.Verdict{Grade: bdserver.Stopped}, stOK, []string{"stopped"}, nil, 0},
		{"warn", bdserver.Verdict{Grade: bdserver.Warn, Holder: 7, Ports: []int{4000}, Dial: 4000, FilePID: "9", FilePort: "4000"}, stWarn,
			[]string{"pid 7", "127.0.0.1:4000", "bd dolt stop would miss"}, []string{"pid 7", "4000", "dolt-server.pid", "bd dolt start", "lsof"}, 0},
		{"warn pid file names holder, port file absent", bdserver.Verdict{Grade: bdserver.Warn, Holder: 7, Ports: []int{4000}, Dial: 4000, FilePID: "7"}, stWarn,
			[]string{"pid 7", "port file is absent", "config.yaml's port 4000"}, []string{"pid 7", "4000", "dolt-server.pid", "bd dolt start", "lsof"}, 0},
		{"FAIL", bdserver.Verdict{Grade: bdserver.Fail, Holder: 7, Ports: []int{4000}, FilePID: "9", FilePort: "5555", Shape: bdserver.ShapeDeadPID}, stFail,
			[]string{"pid 7", "127.0.0.1:4000", `"9"`, `"5555"`, "dead process"}, []string{"pid 7", "4000", "bd dolt start"}, 1},
		{"FAIL several ports", bdserver.Verdict{Grade: bdserver.Fail, Holder: 7, Ports: []int{4000, 4001}, Shape: bdserver.ShapeAbsent}, stFail,
			[]string{"files absent", "4000", "4001"}, []string{"kill -TERM 7", "working-set flush", "port you choose"}, 1},
		{"cannot tell", bdserver.Verdict{Grade: bdserver.CannotTell, Reason: "cannot tell: 2 processes hold the database lock"}, stWarn,
			[]string{"cannot tell: 2 processes"}, []string{"lsof"}, 0},
		{"unsupported", bdserver.Verdict{Grade: bdserver.Unsupported, Reason: "cannot inspect processes"}, stSkip, []string{"cannot inspect processes"}, nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := doctorWS(t)
			serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
			doctorHolderProbe = func(string) bdserver.Verdict { return c.v }
			oldCheck := doctorGraphRootCheck // the Graph id row's own cases are in doctor_graphroot_test.go
			t.Cleanup(func() { doctorGraphRootCheck = oldCheck })
			doctorGraphRootCheck = func(string) (string, bd.RowState, error) { return testRoot, bd.RowConfirmed, nil }
			r := bdServerRow(t)
			if r.status != c.st {
				t.Fatalf("status = %v, want %v (%s)", r.status, c.st, r.detail)
			}
			for _, s := range c.detail {
				if !strings.Contains(r.detail, s) {
					t.Errorf("detail %q lacks %q", r.detail, s)
				}
			}
			if c.st == stWarn || c.st == stFail {
				if r.pre != bdServerPre || r.fix.safe != nil || r.fix.more != "docs/install.md#bd-sql-server" {
					t.Errorf("pre/fix = %q %+v", r.pre, r.fix)
				}
				steps := strings.Join(r.fix.steps, "\n")
				for _, s := range c.fixHas {
					if !strings.Contains(steps, s) {
						t.Errorf("fix %q lacks %q", steps, s)
					}
				}
			} else if r.pre != "" || len(r.fix.steps) != 0 {
				t.Errorf("quiet row carries pre/fix: %+v", r)
			}
			var out strings.Builder
			if code := runDoctor(&out); code != c.exitCode {
				t.Errorf("exit = %d, want %d\n%s", code, c.exitCode, out.String())
			}
		})
	}
}

func TestDoctorBdSQLServerSkips(t *testing.T) {
	probed := false
	stub := func(string) bdserver.Verdict { probed = true; return bdserver.Verdict{Grade: bdserver.Fail} }
	cases := []struct {
		name  string
		setup func(t *testing.T, root string)
		why   string
	}{
		{"embedded", func(t *testing.T, root string) {
			serverMeta(t, filepath.Join(root, ".beads"), `{"dolt_mode":"embedded"}`)
		}, "not a server-mode store"},
		{"unreadable metadata", func(t *testing.T, root string) {
			serverMeta(t, filepath.Join(root, ".beads"), `{nope`)
		}, "metadata.json unreadable"},
		{"no metadata", func(t *testing.T, root string) {
			os.MkdirAll(filepath.Join(root, ".beads"), 0o755)
		}, "metadata.json unreadable"},
		{"route needing bd", func(t *testing.T, root string) {}, "needs bd to resolve"},
		{"BEADS_DIR", func(t *testing.T, root string) {
			d := filepath.Join(t.TempDir(), "graph")
			serverMeta(t, d, `{"dolt_mode":"embedded"}`)
			serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
			t.Setenv("BEADS_DIR", d)
		}, "not a server-mode store"},
		{"redirect", func(t *testing.T, root string) {
			d := filepath.Join(t.TempDir(), "graph")
			serverMeta(t, d, `{"dolt_mode":"embedded"}`)
			serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
			os.WriteFile(filepath.Join(root, ".beads", "redirect"), []byte(d+"\n"), 0o644)
		}, "not a server-mode store"},
		{"redirect to nowhere", func(t *testing.T, root string) {
			os.MkdirAll(filepath.Join(root, ".beads"), 0o755)
			os.WriteFile(filepath.Join(root, ".beads", "redirect"), []byte("../gone\n"), 0o644)
		}, "needs bd to resolve"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := doctorWS(t)
			probed = false
			doctorHolderProbe = stub
			c.setup(t, root)
			r := bdServerRow(t)
			if r.status != stSkip || !strings.Contains(r.detail, c.why) || probed {
				t.Errorf("row = %+v probed=%v, want skip %q unprobed", r, probed, c.why)
			}
		})
	}
	t.Run("no git repo", func(t *testing.T) {
		if r := checkBdSQLServer("")[0]; r.status != stSkip || r.detail != "no git repo" {
			t.Errorf("row = %+v", r)
		}
	})
}

func TestResolveBeadsDirFollowsRelativeRedirectFromProjectRoot(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "proj", ".beads"), 0o755)
	os.MkdirAll(filepath.Join(root, "shared", ".beads"), 0o755)
	os.WriteFile(filepath.Join(root, "proj", ".beads", "redirect"), []byte("../shared/.beads\n"), 0o644)
	t.Setenv("BEADS_DIR", "")
	got, _, ok := resolveBeadsDir(filepath.Join(root, "proj"))
	if !ok || filepath.Clean(got) != filepath.Join(root, "shared", ".beads") {
		t.Errorf("got %q ok=%v", got, ok)
	}
}

// A FAIL row skips every later row that calls bd, naming "bd sql-server mismatch",
// and reaches bd through none of their stubs (Spec D4).
func TestDoctorBdSQLServerFailSkipsBdRows(t *testing.T) {
	root := doctorWS(t)
	serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
	defer bd.PinSyncRemote(true)()
	calls := 0
	doctorBD = func(string, ...string) (string, error) { calls++; return "", errors.New("bd called") }
	doctorActor = func() (string, bool) { calls++; return "a@b", false }
	doctorBackupRemote = func(string) (string, bool, error) { calls++; return "", false, nil }
	oldLand, oldUnstamped := doctorPushOpenLandings, doctorUnstamped
	defer func() { doctorPushOpenLandings, doctorUnstamped = oldLand, oldUnstamped }()
	doctorUnstamped = func() ([]bd.Bead, error) { calls++; return nil, nil }
	doctorPushOpenLandings = func(string) (string, error) { calls++; return "[]", nil }
	doctorHolderProbe = func(string) bdserver.Verdict { return bdserver.Verdict{Grade: bdserver.Fail} }

	byName := map[string]result{}
	for _, r := range doctorRows() {
		byName[r.name] = r
	}
	if byName["bd sql-server"].status != stFail {
		t.Fatalf("row = %+v", byName["bd sql-server"])
	}
	for _, n := range []string{"bead graph", "bd store", backupRow, backupStaleRow, "bd actor", "Device stamp backfill", syncRow, "task beads", "old-form specs"} {
		if r := byName[n]; r.status != stSkip || r.detail != "bd sql-server mismatch" {
			t.Errorf("%s = %+v, want skip bd sql-server mismatch", n, r)
		}
	}
	if r := pushWaiting(root)[0]; r.status != stSkip || r.detail != "bd sql-server mismatch" {
		t.Errorf("push landings = %+v", r)
	}
	if calls != 0 {
		t.Errorf("%d bd-reaching stub calls, want 0", calls)
	}

	// A second run in the same process with the probe now ok runs the bd rows.
	doctorHolderProbe = func(string) bdserver.Verdict { return bdserver.Verdict{Grade: bdserver.Stopped} }
	for _, r := range doctorRows() {
		if r.detail == "bd sql-server mismatch" {
			t.Errorf("stale mismatch leaked into the next run: %+v", r)
		}
	}
	if calls == 0 {
		t.Error("bd rows did not run after the probe turned ok")
	}
}

// A warn skips nothing: bd still works in that state.
func TestDoctorBdSQLServerWarnSkipsNothing(t *testing.T) {
	root := doctorWS(t)
	serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
	doctorHolderProbe = func(string) bdserver.Verdict { return bdserver.Verdict{Grade: bdserver.Warn, Holder: 1} }
	for _, r := range doctorRows() {
		if r.detail == "bd sql-server mismatch" {
			t.Errorf("warn skipped %+v", r)
		}
	}
}
