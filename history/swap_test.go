package history

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/internal/reap"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
	"jayulabs.org/mugicrew/location"
)

// bdScratch is a Device with a real bd server store (bd init --server) holding dated commits,
// a bead, and a full-history file:// backup remote.
type bdScratch struct {
	*scratch
}

func newBDScratch(t *testing.T, days, window int) *bdScratch {
	t.Helper()
	for _, tool := range []string{"dolt", "bd"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool + " on PATH")
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	sh(t, home, "dolt", "config", "--global", "--add", "user.name", "t")
	sh(t, home, "dolt", "config", "--global", "--add", "user.email", "t@t")
	sh(t, home, "git", "config", "--global", "user.name", "t")
	sh(t, home, "git", "config", "--global", "user.email", "t@t")
	root := t.TempDir()
	sh(t, root, "git", "init", "-q", ".")
	os.MkdirAll(filepath.Join(root, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(root, ".mugicrew", "config.toml"), []byte(fmt.Sprintf("[history]\nwindow_days = %d\n", window)), 0o644)
	s := &scratch{root: root, beadsDir: filepath.Join(root, ".beads"), mugicrew: filepath.Join(root, ".git", "mugicrew"),
		remote: filepath.Join(t.TempDir(), "remote"), window: window}
	os.MkdirAll(s.remote, 0o755)
	t.Setenv("BEADS_DIR", s.beadsDir)
	t.Chdir(root)
	origRow := graphRow
	graphRow = func(string) (string, bd.RowState, error) { return "root", bd.RowConfirmed, nil }
	t.Cleanup(func() { graphRow = origRow })
	reap.Reap(t, root)
	sh(t, root, "bd", "init", "--server", "-p", "hb", "--non-interactive")
	t.Cleanup(func() { exec.Command("bd", "dolt", "stop").Run() })
	sh(t, root, "bd", "create", "first", "-t", "task")
	sh(t, root, "bd", "create", "second", "-t", "task")
	s.sql(t, "CREATE TABLE hist (id int primary key, n int)")
	for d := days; d >= 0; d-- {
		s.commits++
		date := time.Now().UTC().Add(-time.Duration(d)*24*time.Hour - time.Hour).Format("2006-01-02T15:04:05")
		s.sql(t, fmt.Sprintf("INSERT INTO hist VALUES (%d, %d); CALL DOLT_COMMIT('-A', '-m', 'c%d', '--date', '%s')", s.commits, d, s.commits, date))
	}
	s.sql(t, "CALL DOLT_REMOTE('add', 'backup', 'file://"+s.remote+"')")
	t.Cleanup(bd.PinActor("me@devA"))
	if err := location.Own(s.beadsDir); err != nil {
		t.Fatal(err)
	}
	return &bdScratch{s}
}

func (s *bdScratch) recordPath(t *testing.T) string {
	t.Helper()
	db, err := bd.DoltDatabase(s.beadsDir)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(liveStore(s.beadsDir, db), ".dolt", location.File)
}

// The swap carries the old store's location record, so the re-cut graph still reads Owned.
func TestSwapCarriesTheLocationRecord(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	want, err := os.ReadFile(s.recordPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	got, err := os.ReadFile(s.recordPath(t))
	if err != nil || string(got) != string(want) {
		t.Errorf("record after the swap = %q, %v; want %q", got, err, want)
	}
	if v, err := location.Check(s.beadsDir); err != nil || !v.Owned() {
		t.Errorf("Check after the swap = %+v, %v; want Owned", v, err)
	}
}

// An old store with no record leaves the re-cut with none: the swap never owns.
func TestSwapOfAnUnrecordedStoreCreatesNoRecord(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	if err := os.Remove(s.recordPath(t)); err != nil {
		t.Fatal(err)
	}
	stubLocation(t, location.Verdict{Kind: location.Owned}) // let the backup push through
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if _, err := os.Stat(s.recordPath(t)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("record after the swap: %v; want none", err)
	}
}

// A record that cannot be carried fails the swap at the clone step and the old store stays.
func TestSwapRollsBackWhenTheRecordCannotBeCarried(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	stubLocation(t, location.Verdict{Kind: location.Owned})
	rp := s.recordPath(t)
	os.Chmod(rp, 0)
	t.Cleanup(func() { os.Chmod(rp, 0o644) })
	if f, err := os.Open(rp); err == nil {
		f.Close()
		t.Skip("the record is readable despite mode 0 (running as root?)")
	}
	before, headBefore := s.logCount(t), s.head(t)
	out, err := s.bound(t)
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if rec, ok := ReadRecord(s.mugicrew); !ok || rec.OK || rec.Step != StepClone {
		t.Errorf("record = %+v, %v; want step %s", rec, ok, StepClone)
	}
	if got := s.logCount(t); got != before || s.head(t) != headBefore {
		t.Errorf("the old store is not intact: %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task") // still serving
}

func (s *bdScratch) bd(t *testing.T, args ...string) string {
	t.Helper()
	return strings.TrimSpace(sh(t, s.root, "bd", args...))
}

func (s *bdScratch) head(t *testing.T) string {
	rows, err := backup.Query(s.beadsDir, "select dolt_hashof('main')")
	if err != nil || len(rows) == 0 {
		t.Fatal(err)
	}
	return rows[0][0]
}

// remotes is the store's name and url pairs, sorted, the relays' left out (a push creates them).
func (s *bdScratch) remotes(t *testing.T) string {
	t.Helper()
	rows, err := backup.Query(s.beadsDir, "select name, url from dolt_remotes order by name")
	if err != nil {
		t.Fatal(err)
	}
	var keep [][]string
	for _, r := range rows {
		if r[0] != backup.RelayRemote && r[0] != backup.SyncRelayRemote {
			keep = append(keep, r)
		}
	}
	return fmt.Sprint(keep)
}

func (s *bdScratch) logCount(t *testing.T) int {
	rows, err := backup.Query(s.beadsDir, "select count(*) from dolt_log('main')")
	if err != nil || len(rows) == 0 {
		t.Fatal(err)
	}
	var n int
	fmt.Sscan(rows[0][0], &n)
	return n
}

// The swap bounds the live store to the window and keeps its beads, main's head and the backup path.
func TestSwapBoundsTheLiveStore(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	s.sql(t, "CALL DOLT_REMOTE('add', 'origin', 'file://"+filepath.Join(t.TempDir(), "elsewhere")+"')")
	remotesBefore := s.remotes(t)
	before := s.logCount(t)
	headBefore, countBefore := s.head(t), s.bd(t, "count")
	wantDepth, _, err := Depth(s.beadsDir, time.Now().Add(-7*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if got := s.remotes(t); got != remotesBefore {
		t.Errorf("remotes after the swap:\n%s\nwant:\n%s", got, remotesBefore)
	}
	after := s.logCount(t)
	if after >= before {
		t.Errorf("live store holds %d commits, was %d", after, before)
	}
	// bd's own commits sit under the dated ones with today's date, so the window's depth is
	// larger than a daily count: the swap cuts exactly to it
	if after > wantDepth+2 {
		t.Errorf("live store holds %d commits, want about the window's %d", after, wantDepth)
	}
	if got := s.head(t); got != headBefore {
		t.Errorf("main's head moved: %s -> %s", headBefore, got)
	}
	if got := s.bd(t, "count"); got != countBefore {
		t.Errorf("bd count = %s, was %s", got, countBefore)
	}
	s.bd(t, "create", "third", "-t", "task")
	if got := s.bd(t, "list", "--json"); !strings.Contains(got, "third") || !strings.Contains(got, "first") {
		t.Errorf("bd list after the swap: %s", got)
	}
	if _, err := os.Stat(asideDir(s.beadsDir)); err == nil {
		t.Error("old store left aside after a good swap")
	}
	if rec, ok := ReadRecord(s.mugicrew); !ok || !rec.OK {
		t.Errorf("record = %+v, %v", rec, ok)
	}
	if n, _, err := backup.Unpushed(s.beadsDir); err != nil || n > 1 {
		t.Errorf("Unpushed = %d, %v", n, err)
	}
	// a backup push afterwards still reaches the full-history remote
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push after the swap = %v, %v", out, err)
	}
	if n := countCommits(t, cloneOf(t, "file://"+s.remote)); n < before {
		t.Errorf("the backup remote holds %d commits, want at least %d", n, before)
	}
	// run again: the live store is within its window, nothing to swap
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("second Bound = %v, %v", out, err)
	}
}

// A fault at each swap step puts the old store back, serving, and records the step.
func TestSwapFaultsRollBack(t *testing.T) {
	for _, tc := range []struct {
		step   string
		inject func() func()
	}{
		{StepMigrate, func() func() { return failBd("migrate") }},
		{StepCount, func() func() { return failBd("count") }},
		{StepRemotes, func() func() {
			orig := readdRemotes
			readdRemotes = func(string, string, []remote) error { return errors.New("remote re-add refused\nmore") }
			return func() { readdRemotes = orig }
		}},
	} {
		t.Run(tc.step, func(t *testing.T) {
			s := newBDScratch(t, 40, 7)
			before, headBefore, countBefore := s.logCount(t), s.head(t), s.bd(t, "count")
			undo := tc.inject()
			out, err := s.bound(t)
			undo()
			if out != Failed || err == nil {
				t.Fatalf("Bound = %v, %v", out, err)
			}
			rec, ok := ReadRecord(s.mugicrew)
			if !ok || rec.OK || rec.Step != tc.step || rec.SetAside != "" {
				t.Errorf("record = %+v, %v; want step %s", rec, ok, tc.step)
			}
			if got := s.logCount(t); got != before {
				t.Errorf("live store holds %d commits, was %d: the old store is not back", got, before)
			}
			if got := s.head(t); got != headBefore {
				t.Errorf("main's head %s, was %s", got, headBefore)
			}
			if got := s.bd(t, "count"); got != countBefore {
				t.Errorf("bd count = %s, was %s", got, countBefore)
			}
			s.bd(t, "create", "after", "-t", "task") // serving, writable
			if _, err := os.Stat(asideDir(s.beadsDir)); err == nil {
				t.Error("old store still aside after a good rollback")
			}
			// the next run succeeds and clears the failure
			if out, err := s.bound(t); out != Bounded || err != nil {
				t.Fatalf("retry = %v, %v", out, err)
			}
			if rec, _ := ReadRecord(s.mugicrew); !rec.OK {
				t.Errorf("record after the retry = %+v", rec)
			}
		})
	}
}

// failBd makes the bd subcommand sub fail on its first call (a count call with the server
// stopped for the swap is the second, so count fails only after the swap).
func failBd(sub string) func() {
	orig := bdRun
	calls := 0
	bdRun = func(beadsDir string, args ...string) (string, error) {
		if args[0] == sub {
			calls++
			if sub != "count" || calls == 2 {
				return "", errors.New("injected " + sub + " failure\nsecond line")
			}
			if sub == "count" {
				return orig(beadsDir, args...)
			}
		}
		return orig(beadsDir, args...)
	}
	return func() { bdRun = orig }
}

// A rollback that itself fails leaves the old store aside and records its path.
func TestSwapFailedRollbackKeepsTheOldStoreAside(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	undoBd := failBd("migrate")
	orig := rename
	moves := 0
	rename = func(a, b string) error {
		moves++
		if moves == 3 { // the rollback's move back
			return errors.New("injected rename failure")
		}
		return orig(a, b)
	}
	out, err := s.bound(t)
	rename = orig
	undoBd()
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	rec, ok := ReadRecord(s.mugicrew)
	wantAside := filepath.Join(asideDir(s.beadsDir), "hb")
	if !ok || rec.OK || rec.Step != StepMigrate || rec.SetAside != wantAside {
		t.Fatalf("record = %+v, %v; want step migrate and set-aside %s", rec, ok, wantAside)
	}
	if _, err := os.Stat(filepath.Join(wantAside, ".dolt")); err != nil {
		t.Errorf("the old store is not at %s: %v", wantAside, err)
	}
}

// A bd write landing between the re-cut and the server stop is not lost: the head check
// compares the re-cut with the old store as stopped, so the swap rolls back at the head step.
func TestSwapRollsBackWhenAWriteLandsBeforeTheStop(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before := s.logCount(t)
	orig := bdRun
	wrote := false
	bdRun = func(beadsDir string, args ...string) (string, error) {
		if !wrote && len(args) == 2 && args[0] == "dolt" && args[1] == "stop" {
			wrote = true
			if _, err := orig(beadsDir, "create", "late", "-t", "task"); err != nil {
				t.Errorf("late create: %v", err)
			}
		}
		return orig(beadsDir, args...)
	}
	out, err := s.bound(t)
	bdRun = orig
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if rec, ok := ReadRecord(s.mugicrew); !ok || rec.OK || rec.Step != StepHead {
		t.Errorf("record = %+v, %v; want step %s", rec, ok, StepHead)
	}
	if got := s.logCount(t); got < before {
		t.Errorf("live store holds %d commits, was %d: the old store is not back", got, before)
	}
	if got := s.bd(t, "list", "--json"); !strings.Contains(got, "late") {
		t.Errorf("the late bead is lost: %s", got)
	}
}

// A session dispatched during the re-cuts has the last word: the idle guard is read right
// before the server stops, and a busy answer leaves the live store and server alone, writes
// no failure record and no OK record (so the next idle due tick takes the swap).
func TestSwapSkippedWhenASessionWentLiveDuringTheRecuts(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before, headBefore := s.logCount(t), s.head(t)
	asked := 0
	out, err := BoundIdle(s.beadsDir, s.root, s.mugicrew, "loop", func() bool { asked++; return false })
	if out != Held || err != nil {
		t.Fatalf("BoundIdle = %v, %v", out, err)
	}
	if asked != 1 {
		t.Errorf("idle asked %d times, want 1", asked)
	}
	if got := s.logCount(t); got != before || s.head(t) != headBefore {
		t.Errorf("live store changed: %d commits, was %d", got, before)
	}
	if rec, ok := ReadRecord(s.mugicrew); ok {
		t.Errorf("a record was written: %+v", rec)
	}
	if _, err := os.Stat(asideDir(s.beadsDir)); err == nil {
		t.Error("an aside dir was left")
	}
	// idle again: the swap goes through
	if out, err := BoundIdle(s.beadsDir, s.root, s.mugicrew, "loop", func() bool { return true }); out != Bounded || err != nil {
		t.Fatalf("idle BoundIdle = %v, %v", out, err)
	}
	if got := s.logCount(t); got >= before {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
}

// lockFree reports whether bd's start mutex in beadsDir can be taken right now.
func lockFree(beadsDir string) bool {
	f, err := os.OpenFile(filepath.Join(beadsDir, "dolt-server.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return false
	}
	defer f.Close()
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil
}

// bd's start mutex is held from the stop until the store is back in place: no bd call can
// autostart a server on the store while it moves, and the swap's own start finds it free.
func TestSwapHoldsBdsStartMutexWhileTheStoreMoves(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	origRun, origRename := bdRun, rename
	t.Cleanup(func() { rename, bdRun = origRename, origRun })
	var heldAtRename []bool
	var freeAtStart bool
	rename = func(a, b string) error {
		heldAtRename = append(heldAtRename, !lockFree(s.beadsDir))
		return origRename(a, b)
	}
	bdRun = func(beadsDir string, args ...string) (string, error) {
		if len(args) == 2 && args[0] == "dolt" && args[1] == "start" && !freeAtStart {
			freeAtStart = lockFree(beadsDir)
		}
		return origRun(beadsDir, args...)
	}
	out, err := s.bound(t)
	if out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if len(heldAtRename) != 2 || !heldAtRename[0] || !heldAtRename[1] {
		t.Errorf("mutex held at the renames = %v, want held at both", heldAtRename)
	}
	if !freeAtStart {
		t.Error("the mutex was still held at bd dolt start")
	}
	if !lockFree(s.beadsDir) {
		t.Error("the mutex is still held after the swap")
	}
}

// A mutex that cannot be taken stops the swap before the store moves, with the server back up.
func TestSwapRefusesWhenTheStartMutexIsHeld(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before := s.logCount(t)
	orig := holdStart
	t.Cleanup(func() { holdStart = orig })
	holdStart = func(string) (func(), error) { return nil, errors.New("injected: mutex held") }
	out, err := s.bound(t)
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if got := s.logCount(t); got != before {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task") // serving
}

// A server that autostarted on the live store during the stop is found under the mutex: the
// swap rolls back with nothing moved and nothing deleted.
func TestSwapRollsBackWhenAServerHoldsTheLiveStore(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before, head := s.logCount(t), s.head(t)
	orig, origRename := storeHolders, rename
	renamed := false
	rename = func(a, b string) error { renamed = true; return origRename(a, b) }
	storeHolders = func(string) ([]int, error) { return []int{4242}, nil }
	out, err := s.bound(t)
	storeHolders, rename = orig, origRename
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if renamed {
		t.Error("the store was moved under a server")
	}
	if got := s.logCount(t); got != before || s.head(t) != head {
		t.Errorf("live store changed: %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task") // serving
}

// After the start, a server not holding the re-cut at the live path rolls the swap back
// before the old store is deleted.
func TestSwapRollsBackWhenNoServerHoldsTheRecut(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before := s.logCount(t)
	orig := storeHolders
	calls := 0
	storeHolders = func(dir string) ([]int, error) {
		calls++
		if calls == 1 {
			return orig(dir)
		}
		return nil, nil // the server serves the aside copy
	}
	out, err := s.bound(t)
	storeHolders = orig
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if got := s.logCount(t); got != before {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task")
}

// rollbackFault fails the swap after its own start, with a bd count mismatch.
func rollbackFault() func() { return failBd("count") }

// A bd call cannot autostart a server between the rollback's stop and its delete: the mutex
// is held there, and the rollback ends serving the restored store.
func TestRollbackHoldsBdsStartMutexWhileTheStoreMoves(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before, head := s.logCount(t), s.head(t)
	undo := rollbackFault()
	t.Cleanup(undo)
	failing := bdRun
	origRename := rename
	t.Cleanup(func() { rename = origRename })
	stops, startsFree := 0, []bool{}
	var heldAfterStop []bool
	var heldAtRename []bool
	bdRun = func(beadsDir string, args ...string) (string, error) {
		if len(args) == 2 && args[0] == "dolt" && args[1] == "stop" {
			stops++
		}
		if len(args) == 2 && args[0] == "dolt" && args[1] == "start" {
			startsFree = append(startsFree, lockFree(beadsDir))
		}
		return failing(beadsDir, args...)
	}
	origHolders := storeHolders
	t.Cleanup(func() { storeHolders = origHolders })
	holderChecks := 0
	storeHolders = func(dir string) ([]int, error) {
		if holderChecks++; holderChecks == 2 { // the rollback's check, after its stop
			heldAfterStop = append(heldAfterStop, !lockFree(s.beadsDir)) // the race window
		}
		return origHolders(dir)
	}
	rename = func(a, b string) error {
		heldAtRename = append(heldAtRename, !lockFree(s.beadsDir))
		return origRename(a, b)
	}
	out, err := s.bound(t)
	bdRun = failing
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if stops != 2 {
		t.Errorf("server stopped %d times, want 2", stops)
	}
	if len(heldAfterStop) != 1 || !heldAfterStop[0] {
		t.Errorf("mutex held after the rollback's stop = %v, want held", heldAfterStop)
	}
	if len(heldAtRename) != 3 || !heldAtRename[2] {
		t.Errorf("mutex held at the renames = %v, want held at the rollback's", heldAtRename)
	}
	if n := len(startsFree); n != 2 || !startsFree[1] {
		t.Errorf("mutex free at each start = %v, want free at the rollback's", startsFree)
	}
	if got := s.logCount(t); got != before || s.head(t) != head {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task")
	if !lockFree(s.beadsDir) {
		t.Error("the mutex is still held after the swap")
	}
}

// A holder on the rollback's first check, then none: the rollback retries and restores.
func TestRollbackRetriesWhenAServerAutostartedAfterTheStop(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before, head := s.logCount(t), s.head(t)
	undo := rollbackFault()
	orig := storeHolders
	t.Cleanup(func() { storeHolders = orig })
	var calls int
	storeHolders = func(dir string) ([]int, error) {
		calls++
		switch calls {
		case 1: // the forward path's pre-move check sees the real server
			return orig(dir)
		case 2: // the rollback's first check
			return []int{4242}, nil
		}
		return orig(dir)
	}
	out, err := s.bound(t)
	undo()
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if got := s.logCount(t); got != before || s.head(t) != head {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task")
	if !lockFree(s.beadsDir) {
		t.Error("the mutex is still held after the swap")
	}
}

// A holder that never goes: the old store stays aside, nothing deleted, the error says where.
func TestRollbackLeavesTheOldStoreAsideWhenAServerHoldsTheLiveStore(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	undo := rollbackFault()
	orig := storeHolders
	t.Cleanup(func() { storeHolders = orig })
	calls := 0
	storeHolders = func(dir string) ([]int, error) {
		calls++
		if calls == 1 {
			return orig(dir)
		}
		return []int{4242}, nil
	}
	out, err := s.bound(t)
	undo()
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	wantAside := filepath.Join(asideDir(s.beadsDir), "hb")
	rec, ok := ReadRecord(s.mugicrew)
	if !ok || rec.SetAside != wantAside || rec.Step != StepCount {
		t.Fatalf("record = %+v, %v; want step count, set-aside %s", rec, ok, wantAside)
	}
	if !strings.Contains(err.Error(), "a server (pid [4242]) held the live store") {
		t.Errorf("error = %q", err)
	}
	if _, err := os.Stat(filepath.Join(wantAside, ".dolt")); err != nil {
		t.Errorf("the old store is not aside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(liveStore(s.beadsDir, "hb"), ".dolt")); err != nil {
		t.Errorf("the live store was deleted: %v", err)
	}
	if !lockFree(s.beadsDir) {
		t.Error("the mutex is still held after the swap")
	}
}

// The post-start holder check: none at first heals with one stop/start; never fails visibly.
func TestRollbackChecksTheRestoredStoreIsServed(t *testing.T) {
	for _, never := range []bool{false, true} {
		s := newBDScratch(t, 40, 7)
		undo := rollbackFault()
		orig := storeHolders
		calls := 0
		storeHolders = func(dir string) ([]int, error) {
			calls++
			// 1 forward pre-move, 2 rollback pre-delete, 3 post-start, 4 after the retry
			if calls == 3 || (never && calls == 4) {
				return nil, nil
			}
			return orig(dir)
		}
		out, err := s.bound(t)
		storeHolders = orig
		undo()
		if out != Failed || err == nil {
			t.Fatalf("Bound = %v, %v", out, err)
		}
		rec, _ := ReadRecord(s.mugicrew)
		got := strings.Contains(err.Error(), "did not restart on the restored store")
		if got != never || rec.Step != StepCount {
			t.Errorf("never=%v: record = %+v, err %q", never, rec, err)
		}
		if !lockFree(s.beadsDir) {
			t.Error("the mutex is still held after the swap")
		}
	}
}

// An unsupported lookup skips every holder check; the rollback still completes.
func TestRollbackSkipsHolderChecksWhereLookupIsUnsupported(t *testing.T) {
	s := newBDScratch(t, 40, 7)
	before := s.logCount(t)
	undo := rollbackFault()
	orig := storeHolders
	storeHolders = func(string) ([]int, error) { return nil, bdserver.ErrUnsupported }
	out, err := s.bound(t)
	storeHolders = orig
	undo()
	if out != Failed || err == nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if got := s.logCount(t); got != before {
		t.Errorf("live store holds %d commits, was %d", got, before)
	}
	s.bd(t, "create", "after", "-t", "task")
}
