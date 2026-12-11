package bd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/git"
)

const (
	rootA = "0123456789abcdefghijklmnopqrstuv"
	rootB = "vutsrqponmlkjihgfedcba9876543210"
)

// fakeStore fakes the bd sql reads and the shallow marker for one test.
type fakeStore struct {
	row           string // "" is no row
	rowErr        error
	shallow       bool
	checkOut      string
	scanOut       string
	scans, checks int
	seeded        []string
}

func (f *fakeStore) install(t *testing.T) {
	t.Helper()
	t.Setenv("BEADS_DIR", t.TempDir())
	orun, odolt, osh := run, doltSQL, StoreShallow
	confirmedMu.Lock()
	confirmedRow = ""
	confirmedMu.Unlock()
	t.Cleanup(func() { run, doltSQL, StoreShallow = orun, odolt, osh })
	StoreShallow = func(string) bool { return f.shallow }
	run = func(args ...string) (string, error) {
		q := args[len(args)-1]
		switch {
		case q == graphRowSQL:
			if f.rowErr != nil {
				return "", f.rowErr
			}
			if f.row == "" {
				return "v", nil
			}
			return "v\n" + f.row, nil
		case strings.Contains(q, "commit_hash = "):
			f.checks++
			return f.checkOut, nil
		}
		f.scans++
		return f.scanOut, nil
	}
	doltSQL = func(dir, q string) (string, error) {
		f.seeded = append(f.seeded, q)
		return "", nil
	}
}

const (
	checkOK   = "parent_hash\n<nil>"
	checkMiss = "parent_hash"
)

func TestReadGraphRoot(t *testing.T) {
	cases := []struct {
		name       string
		f          fakeStore
		wantRoot   string
		wantErr    string // "unread", "mismatch" or ""
		wantScans  int
		wantChecks int
		wantSeeds  int
	}{
		{name: "row confirmed", f: fakeStore{row: rootA, checkOut: checkOK}, wantRoot: rootA, wantChecks: 1},
		{name: "row on a shallow store is trusted unchecked", f: fakeStore{row: rootA, shallow: true}, wantRoot: rootA},
		{name: "absent row, root present, seeds", f: fakeStore{scanOut: "commit_hash\n" + rootB}, wantRoot: rootB, wantScans: 1, wantSeeds: 1},
		{name: "absent row on a shallow store holds", f: fakeStore{shallow: true}, wantErr: "unread"},
		{name: "missing table is an absent row", f: fakeStore{rowErr: errors.New("table not found: mugicrew_graph"), scanOut: "commit_hash\n" + rootB}, wantRoot: rootB, wantScans: 1, wantSeeds: 1},
		{name: "row read fails retryably", f: fakeStore{rowErr: errors.New("boom")}, wantErr: "unread"},
		{name: "mismatch is hard and names both", f: fakeStore{row: rootA, checkOut: checkMiss, scanOut: "commit_hash\n" + rootB}, wantErr: "mismatch", wantChecks: 1, wantScans: 1},
		{name: "two roots is plain", f: fakeStore{scanOut: "commit_hash\n" + rootA + "\n" + rootB}, wantErr: "plain", wantScans: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.f
			f.install(t)
			got, err := readGraphRoot()
			if got != c.wantRoot || (err != nil) != (c.wantErr != "") {
				t.Fatalf("got %q, %v; want %q, err=%q", got, err, c.wantRoot, c.wantErr)
			}
			if err != nil {
				if unread := errors.Is(err, git.ErrGraphRootUnread); unread != (c.wantErr == "unread") {
					t.Errorf("retryable = %v: %v", unread, err)
				}
				if mm := errors.Is(err, ErrGraphIDMismatch); mm != (c.wantErr == "mismatch") {
					t.Errorf("mismatch = %v: %v", mm, err)
				}
				if c.wantErr == "mismatch" && (!strings.Contains(err.Error(), rootA) || !strings.Contains(err.Error(), rootB)) {
					t.Errorf("should name both hashes: %v", err)
				}
			}
			if f.scans != c.wantScans || f.checks != c.wantChecks || len(f.seeded) != c.wantSeeds {
				t.Errorf("scans=%d checks=%d seeds=%d, want %d %d %d", f.scans, f.checks, len(f.seeded), c.wantScans, c.wantChecks, c.wantSeeds)
			}
			if c.wantSeeds == 1 && !strings.Contains(f.seeded[0], c.wantRoot) {
				t.Errorf("seed SQL lacks the root: %q", f.seeded[0])
			}
		})
	}
}

func TestReadGraphRootConfirmsOncePerProcess(t *testing.T) {
	f := &fakeStore{row: rootA, checkOut: checkOK}
	f.install(t)
	for range 3 {
		if got, err := readGraphRoot(); err != nil || got != rootA {
			t.Fatalf("%q %v", got, err)
		}
	}
	if f.checks != 1 {
		t.Errorf("checks = %d, want 1", f.checks)
	}
}

func TestSeedSQLIsFrozenAndCommitsAlone(t *testing.T) {
	q := graphRowSeedSQL(rootA)
	for _, want := range []string{"CREATE TABLE IF NOT EXISTS mugicrew_graph", "INSERT IGNORE", "'" + rootA + "'", "DOLT_ADD('mugicrew_graph')", "mugicrew: graph id"} {
		if !strings.Contains(q, want) {
			t.Errorf("seed SQL lacks %q: %s", want, q)
		}
	}
	if strings.Contains(q, "-A") || strings.Contains(strings.ToLower(q), "metadata") {
		t.Errorf("seed must commit only its table, never bd's metadata: %s", q)
	}
}

func TestCheckGraphRowStates(t *testing.T) {
	cases := []struct {
		name string
		f    fakeStore
		want RowState
		row  string
	}{
		{"confirmed", fakeStore{row: rootA, checkOut: checkOK}, RowConfirmed, rootA},
		{"present on a shallow store", fakeStore{row: rootA, shallow: true}, RowShallow, rootA},
		{"absent, root present", fakeStore{}, RowAbsent, ""},
		{"absent on a bounded copy", fakeStore{shallow: true}, RowAbsentBounded, ""},
		{"mismatch", fakeStore{row: rootA, checkOut: checkMiss}, RowMismatch, rootA},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.f
			f.install(t)
			row, st, err := CheckGraphRow(os.Getenv("BEADS_DIR"))
			if err != nil || st != c.want || row != c.row {
				t.Errorf("got %q %v %v, want %q %v", row, st, err, c.row, c.want)
			}
		})
	}
	t.Run("read failure is retryable", func(t *testing.T) {
		f := fakeStore{rowErr: errors.New("down")}
		f.install(t)
		if _, _, err := CheckGraphRow(""); !errors.Is(err, ErrGraphRootUnread) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestStoreShallowReadsGhostObjects(t *testing.T) {
	dir := t.TempDir()
	if !StoreShallow(dir) {
		t.Error("an unlocatable store counts as shallow")
	}
	os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(`{"dolt_database":"db"}`), 0o644)
	noms := filepath.Join(dir, "dolt", "db", ".dolt", "noms")
	os.MkdirAll(noms, 0o755)
	if StoreShallow(dir) {
		t.Error("no ghostObjects.txt is a full store")
	}
	os.WriteFile(filepath.Join(noms, "ghostObjects.txt"), nil, 0o644)
	if !StoreShallow(dir) {
		t.Error("ghostObjects.txt marks a shallow store")
	}
}

// timeoutStderr is bd's pool read timeout as the research doc records it
// (docs/research/bd-sql-read-timeout-source-and-per-call-override.md); the
// fallback's match reads this text.
const timeoutStderr = "[mysql] 2026/12/08 17:05:07 packets.go:58 read tcp 127.0.0.1:35490->127.0.0.1:41833: i/o timeout\nError: query error: invalid connection"

func TestIsPoolReadTimeoutPinsBdsText(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"query error form":  {errors.New("bd sql: exit status 1: " + timeoutStderr), true},
		"reading rows form": {errors.New("i/o timeout\nError: reading rows: invalid connection"), true},
		"timeout only":      {errors.New("i/o timeout"), false},
		"invalid only":      {errors.New("invalid connection"), false},
		"other":             {errors.New("connection refused"), false},
	} {
		if got := isPoolReadTimeout(c.err); got != c.want {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestColdScanFallsBackToDoltClientOnlyOnPoolTimeout(t *testing.T) {
	cases := []struct {
		name      string
		route1    error
		route2Out string
		route2Err error
		wantRoute bool
		wantRoot  string
		wantErr   bool
		retryable bool
	}{
		{name: "timeout runs route 2", route1: errors.New(timeoutStderr), route2Out: "commit_hash\n" + rootB + "\n", wantRoute: true, wantRoot: rootB},
		{name: "other failure skips route 2", route1: errors.New("connection refused"), wantErr: true, retryable: true},
		{name: "route 2 failure is retryable", route1: errors.New(timeoutStderr), route2Err: errors.New("dolt down"), wantRoute: true, wantErr: true, retryable: true},
		{name: "route 2 two roots stays plain", route1: errors.New(timeoutStderr), route2Out: "commit_hash\n" + rootA + "\n" + rootB + "\n", wantRoute: true, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("BEADS_DIR", dir)
			orun, odolt := run, doltSQL
			t.Cleanup(func() { run, doltSQL = orun, odolt })
			run = func(...string) (string, error) { return "", c.route1 }
			var routed bool
			doltSQL = func(d, q string) (string, error) {
				routed = true
				if d != dir || q != graphRootSQL {
					t.Errorf("route 2 got dir %q query %q", d, q)
				}
				return c.route2Out, c.route2Err
			}
			got, err := scanGraphRoot(dir)
			if (err != nil) != c.wantErr || got != c.wantRoot {
				t.Fatalf("got %q, %v; want %q, err=%v", got, err, c.wantRoot, c.wantErr)
			}
			if err != nil && errors.Is(err, ErrGraphRootUnread) != c.retryable {
				t.Errorf("retryable = %v, want %v: %v", !c.retryable, c.retryable, err)
			}
			if err != nil && c.retryable && c.wantRoute && !strings.Contains(err.Error(), "dolt client") {
				t.Errorf("error should name the dolt-client route: %v", err)
			}
			if routed != c.wantRoute {
				t.Errorf("route 2 ran = %v, want %v", routed, c.wantRoute)
			}
		})
	}
}

func TestSeedGraphRootCommitsThroughFallback(t *testing.T) {
	dir := t.TempDir()
	orun, odolt := run, doltSQL
	t.Cleanup(func() { run, doltSQL = orun, odolt })
	run = func(args ...string) (string, error) {
		return "", errors.New("query error: i/o timeout: invalid connection")
	}
	var seeded string
	doltSQL = func(d, q string) (string, error) {
		if q == graphRootSQL {
			return "commit_hash\n" + rootA, nil
		}
		seeded = q
		return "", nil
	}
	got, err := SeedGraphRoot(dir)
	if err != nil || got != rootA {
		t.Fatalf("got %q, %v", got, err)
	}
	if seeded != graphRowSeedSQL(rootA) {
		t.Errorf("seed = %q", seeded)
	}
}

func TestSeedGraphRootToleratesAnotherDevicesIdenticalSeed(t *testing.T) {
	orun, odolt := run, doltSQL
	t.Cleanup(func() { run, doltSQL = orun, odolt })
	run = func(...string) (string, error) { return "commit_hash\n" + rootA, nil }
	doltSQL = func(string, string) (string, error) { return "", errors.New("nothing to commit") }
	if got, err := SeedGraphRoot(t.TempDir()); err != nil || got != rootA {
		t.Fatalf("got %q, %v", got, err)
	}
}
