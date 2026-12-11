package history

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/location"
)

// stubLocation makes the backup push's location check answer v for the test.
func stubLocation(t *testing.T, v location.Verdict) {
	t.Helper()
	orig := backup.CheckLocation
	backup.CheckLocation = func(string) (location.Verdict, error) { return v, nil }
	t.Cleanup(func() { backup.CheckLocation = orig })
}

// TestBoundRefusesWhenTheBackupPushIsRefused: a copy never re-cuts on a backup it did not push.
func TestBoundRefusesWhenTheBackupPushIsRefused(t *testing.T) {
	s := newScratch(t, 3, 7)
	stubLocation(t, location.Verdict{Kind: location.Unowned})
	swapped := false
	swap = func(string, string, backup.Relay, int, func() bool) error { swapped = true; return nil }
	events := eventlogtest.Capture(t)
	out, err := Bound(s.beadsDir, s.root, s.mugicrew, "cli")
	var ref *Refusal
	if out != Refused || !errors.As(err, &ref) || !strings.Contains(ref.Reason, "mugicrew remotes own") {
		t.Fatalf("Bound = %v, %v; want a refusal naming mugicrew remotes own", out, err)
	}
	if swapped {
		t.Error("the live swap ran")
	}
	if _, err := os.Stat(backup.BackupRelayAt(s.mugicrew).StoreURL()[len("file://"):]); err == nil {
		t.Error("the backup relay was touched")
	}
	if _, ok := ReadRecord(s.mugicrew); ok {
		t.Error("a refusal wrote a record")
	}
	for _, n := range eventlogtest.Names(*events) {
		if strings.HasPrefix(n, "history.") {
			t.Errorf("a refusal emitted %s", n)
		}
	}
}

func sh(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out.String())
	}
	return out.String()
}

// scratch is one scratch Device: a git repo (the Workspace root), a dolt sql-server serving
// a database of dated commits, a beads dir pointing at it, and a full-history file:// backup remote.
type scratch struct {
	root, beadsDir, mugicrew, remote string
	window                           int
	commits                          int
}

// newScratch builds a Device whose graph holds one commit a day for the last days days
// (plus the seed), with a [history] window_days of window; BEADS_DIR is a scratch dir.
func newScratch(t *testing.T, days, window int) *scratch {
	t.Helper()
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("no dolt on PATH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"DOLT_REMOTE_PASSWORD", "DOLT_REMOTE_USER"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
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
	origRow := graphRow
	graphRow = func(string) (string, bd.RowState, error) { return "root", bd.RowConfirmed, nil }
	origSwap := swap
	swap = func(string, string, backup.Relay, int, func() bool) error { return nil } // these stores are not bd's: relay-only
	t.Cleanup(func() { graphRow = origRow; swap = origSwap })
	os.MkdirAll(s.beadsDir, 0o755)
	os.MkdirAll(s.remote, 0o755)
	t.Setenv("BEADS_DIR", s.beadsDir)
	t.Chdir(root)

	data := filepath.Join(t.TempDir(), "srv")
	os.MkdirAll(data, 0o755)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := exec.Command("dolt", "sql-server", "-H", "127.0.0.1", "-P", fmt.Sprint(port))
	cmd.Dir = data
	sh(t, data, "dolt", "init", "--name", "t", "--email", "t@t") // a root repo the server tolerates beside its dbs
	sh(t, data, "dolt", "sql", "-q", "create database g")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for i := 0; ; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			break
		} else if i > 100 {
			t.Fatal("dolt sql-server did not come up")
		}
		time.Sleep(100 * time.Millisecond)
	}
	os.WriteFile(filepath.Join(s.beadsDir, "dolt-server.port"), []byte(fmt.Sprint(port)), 0o644)
	os.WriteFile(filepath.Join(s.beadsDir, "metadata.json"), []byte(`{"dolt_database":"g","dolt_mode":"server"}`), 0o644)

	s.sql(t, "CREATE TABLE t (id int primary key, n int)")
	for d := days; d >= 0; d-- {
		s.commit(t, d)
	}
	s.sql(t, "CALL DOLT_REMOTE('add', 'backup', 'file://"+s.remote+"')")
	stubLocation(t, location.Verdict{Kind: location.Owned}) // this store is not bd's, so it has no record to own
	return s
}

func (s *scratch) sql(t *testing.T, q string) string {
	t.Helper()
	out, err := backup.SQL(s.beadsDir, q)
	if err != nil {
		t.Fatalf("sql %q: %v", q, err)
	}
	return out
}

// commit makes one commit dated daysAgo days ago.
func (s *scratch) commit(t *testing.T, daysAgo int) {
	t.Helper()
	s.commits++
	date := time.Now().UTC().Add(-time.Duration(daysAgo)*24*time.Hour - time.Hour).Format("2006-01-02T15:04:05")
	s.sql(t, fmt.Sprintf("INSERT INTO t VALUES (%d, %d); CALL DOLT_COMMIT('-A', '-m', 'c%d', '--date', '%s')", s.commits, daysAgo, s.commits, date))
}

func (s *scratch) bound(t *testing.T) (Outcome, error) {
	t.Helper()
	return Bound(s.beadsDir, s.root, s.mugicrew, "cli")
}

// countCommits counts the commits main reaches in a clone of a full store.
func countCommits(t *testing.T, dir string) int {
	t.Helper()
	return strings.Count(sh(t, dir, "dolt", "log", "--oneline"), "\n")
}

// heldDepth is how many commits a bounded store holds: the deepest dolt clone --depth that
// succeeds (a plain clone of a bounded store cannot walk its own dolt_log).
func heldDepth(t *testing.T, url string) int {
	t.Helper()
	n := 0
	for ; n < 100; n++ {
		parent := t.TempDir()
		cmd := exec.Command("dolt", "clone", "--depth", fmt.Sprint(n+1), url, "c")
		cmd.Dir = parent
		if cmd.Run() != nil {
			break
		}
	}
	return n
}

func cloneOf(t *testing.T, url string) string {
	t.Helper()
	parent := t.TempDir()
	sh(t, parent, "dolt", "clone", url, "c")
	return filepath.Join(parent, "c")
}

// Over dated commits and a short window, the verb bounds the backup relay; a backup push
// afterwards still holds every commit and the root, and Unpushed reads right after the re-cut.
func TestBoundBoundsTheBackupRelayAndKeepsTheRemoteWhole(t *testing.T) {
	s := newScratch(t, 40, 7)
	events := eventlogtest.Capture(t)
	total := s.commits

	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	if n := heldDepth(t, rl.StoreURL()); n < 8 || n > 12 {
		t.Errorf("the relay holds %d commits after a 7-day window over %d daily commits", n, total)
	}
	if n := countCommits(t, cloneOf(t, "file://"+s.remote)); n < total {
		t.Errorf("the backup remote holds %d commits, want every one of %d", n, total)
	}
	if n, _, err := backup.Unpushed(s.beadsDir); err != nil || n != 0 {
		t.Errorf("Unpushed = %d, %v after the re-cut", n, err)
	}
	// a later write still pushes through the bounded relay, and the remote keeps everything
	s.commit(t, 0)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push after the re-cut = %v, %v", out, err)
	}
	if n := countCommits(t, cloneOf(t, "file://"+s.remote)); n < total+1 {
		t.Errorf("the backup remote holds %d commits, want %d", n, total+1)
	}
	if rec, ok := ReadRecord(s.mugicrew); !ok || !rec.OK {
		t.Errorf("record = %+v, %v", rec, ok)
	}
	names := strings.Join(eventlogtest.Names(*events), ",")
	if !strings.Contains(names, "history.bounded") {
		t.Errorf("events %s lack history.bounded", names)
	}
	// run again: still bounds (due or not), and a store already within the window is left alone
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("second Bound = %v, %v", out, err)
	}
}

// A window longer than the history leaves the relay whole.
func TestBoundSkipsARelayAlreadyWithinTheWindow(t *testing.T) {
	s := newScratch(t, 3, 30)
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if n := heldDepth(t, backup.BackupRelayAt(s.mugicrew).StoreURL()); n < s.commits {
		t.Errorf("relay holds %d commits, want %d", n, s.commits)
	}
}

// A re-cut asking for more depth than its source holds fails cleanly and leaves the copy as it was.
func TestRecutDeeperThanItsSourceFailsAndLeavesTheCopy(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	before := heldDepth(t, rl.StoreURL())
	err := RecutStore(rl.StoreURL(), rl.Store(), 100)
	if err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Fatalf("RecutStore deeper than source = %v, want a shallow clone error", err)
	}
	if after := heldDepth(t, rl.StoreURL()); after != before {
		t.Errorf("the copy holds %d commits after the failed re-cut, was %d", after, before)
	}
	if _, err := os.Stat(rl.Store() + ".recut"); err == nil {
		t.Error("scratch dir left behind")
	}
}

// A failure writes the durable record and a history.failed event; a later success overwrites the record.
func TestBoundFailureIsRecordedAndClearedByASuccess(t *testing.T) {
	s := newScratch(t, 10, 7)
	events := eventlogtest.Capture(t)
	realSQL := backup.SQL
	backup.SQL = func(b, q string) (string, error) {
		if strings.Contains(q, "DOLT_PUSH") {
			return "", fmt.Errorf("push refused\nsecond line")
		}
		return realSQL(b, q)
	}
	out, err := s.bound(t)
	backup.SQL = realSQL
	if out != Failed || err == nil || !strings.Contains(err.Error(), StepPush) {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	rec, ok := ReadRecord(s.mugicrew)
	if !ok || rec.OK || rec.Step != StepPush || rec.Err != "push refused" {
		t.Errorf("record = %+v, %v", rec, ok)
	}
	if names := strings.Join(eventlogtest.Names(*events), ","); !strings.Contains(names, "history.failed") {
		t.Errorf("events %s lack history.failed", names)
	}
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("later Bound = %v, %v", out, err)
	}
	if rec, _ := ReadRecord(s.mugicrew); !rec.OK || rec.Step != "" || rec.Err != "" {
		t.Errorf("record after a success = %+v", rec)
	}
}

// The verb refuses an unseeded store, a missing backup remote and a non-server store, each naming the reason.
func TestBoundRefuses(t *testing.T) {
	s := newScratch(t, 3, 7)
	events := eventlogtest.Capture(t)
	for _, tc := range []struct {
		name, want string
		arrange    func() func()
	}{
		{"no Graph id row", "Graph id is not committed", func() func() {
			graphRow = func(string) (string, bd.RowState, error) { return "", bd.RowAbsent, nil }
			return func() {}
		}},
		{"bounded copy with no row", "Graph id is not committed", func() func() {
			graphRow = func(string) (string, bd.RowState, error) { return "", bd.RowAbsentBounded, nil }
			return func() {}
		}},
		{"mismatched row", "not this Bead Graph's root", func() func() {
			graphRow = func(string) (string, bd.RowState, error) { return "x", bd.RowMismatch, nil }
			return func() {}
		}},
		{"non-server store", "not a server", func() func() {
			meta := filepath.Join(s.beadsDir, "metadata.json")
			raw, _ := os.ReadFile(meta)
			os.WriteFile(meta, []byte(`{"dolt_database":"g","dolt_mode":"embedded"}`), 0o644)
			return func() { os.WriteFile(meta, raw, 0o644) }
		}},
		{"no backup remote", "no backup remote", func() func() {
			s.sql(t, "CALL DOLT_REMOTE('remove', 'backup')")
			return func() { s.sql(t, "CALL DOLT_REMOTE('add', 'backup', 'file://"+s.remote+"')") }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			graphRow = func(string) (string, bd.RowState, error) { return "root", bd.RowConfirmed, nil }
			undo := tc.arrange()
			defer undo()
			out, err := Bound(s.beadsDir, s.root, s.mugicrew, "cli")
			var ref *Refusal
			if out != Refused || !errors.As(err, &ref) || !strings.Contains(ref.Reason, tc.want) {
				t.Errorf("Bound = %v, %v; want a refusal naming %q", out, err, tc.want)
			}
			if _, ok := ReadRecord(s.mugicrew); ok {
				t.Error("a refusal wrote a record")
			}
		})
	}
	if names := eventlogtest.Names(*events); len(names) != 0 {
		t.Errorf("refusals emitted events %v", names)
	}
}

// A bounded restore from a full-history file:// source whose first guess falls short
// re-clones at double the depth, ends covering the window, and carries the Graph id row.
func TestCloneBoundedDoublesTheDepthUntilItCoversTheWindow(t *testing.T) {
	s := newScratch(t, 40, 7)
	s.sql(t, "CREATE TABLE mugicrew_graph (k varchar(16) primary key, v varchar(64)); INSERT INTO mugicrew_graph VALUES ('graph_id', 'abc'); CALL DOLT_COMMIT('-A', '-m', 'mugicrew: graph id')")
	s.commits++
	s.sql(t, "CALL DOLT_PUSH('backup', 'main')")
	window := 7 * 24 * time.Hour
	dest := filepath.Join(t.TempDir(), "clone")
	depth, err := CloneBounded("file://"+s.remote, dest, window, 1)
	if err != nil {
		t.Fatal(err)
	}
	if depth != 14 { // 7 falls short, 14 covers
		t.Fatalf("depth %d, want 14 (one doubling from the guess of 7)", depth)
	}
	held, oldest, err := walkClone(dest)
	if err != nil || held != 14 || oldest.After(time.Now().Add(-window)) {
		t.Fatalf("held %d oldest %v err %v: not covering the window", held, oldest, err)
	}
	if got := sh(t, dest, "dolt", "sql", "-r", "csv", "-q", "select v from mugicrew_graph"); !strings.Contains(got, "abc") {
		t.Fatalf("Graph id row unread: %q", got)
	}
	if got := sh(t, dest, "dolt", "sql", "-r", "csv", "-q", "select count(*) from t"); !strings.Contains(got, fmt.Sprint(s.commits-1)) {
		t.Fatalf("counts differ: %q want %d", got, s.commits-1)
	}
	// a first guess that already covers is kept; one deeper than the history holds ends at the whole
	if d, err := CloneBounded("file://"+s.remote, dest, window, 1000); err != nil || d != 7000 {
		t.Fatalf("generous guess: %d, %v", d, err)
	}
}

// withSyncRelay gives the scratch Device a full-history sync remote and a sync relay that
// holds main, as a Device that has synced does.
func (s *scratch) withSyncRelay(t *testing.T) (backup.Relay, string) {
	t.Helper()
	syncDir := filepath.Join(t.TempDir(), "sync")
	os.MkdirAll(syncDir, 0o755)
	s.sql(t, "CALL DOLT_REMOTE('add', 'sync', 'file://"+syncDir+"'); CALL DOLT_PUSH('sync', 'main')")
	sr := backup.SyncRelayAt(s.mugicrew)
	if err := sr.EnsureRemote(s.beadsDir); err != nil {
		t.Fatal(err)
	}
	s.sql(t, "CALL DOLT_PUSH('sync_relay', 'main')")
	return sr, "file://" + syncDir
}

// With a sync remote, the verb re-cuts the sync relay from its own store too; the sync
// database keeps every commit, the relay's remote and fetch state work after the re-cut, and
// a Device whose relay is behind the window's start fetches and pushes through it again.
func TestBoundBoundsTheSyncRelayAndLeavesTheSyncDatabaseWhole(t *testing.T) {
	s := newScratch(t, 40, 7)
	sr, syncURL := s.withSyncRelay(t)
	total := s.commits
	if n := heldDepth(t, sr.StoreURL()); n < total {
		t.Fatalf("the sync relay starts with %d commits, want %d", n, total)
	}
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if n := heldDepth(t, sr.StoreURL()); n < 8 || n > 12 {
		t.Errorf("the sync relay holds %d commits after a 7-day window over %d daily commits", n, total)
	}
	if n := countCommits(t, cloneOf(t, syncURL)); n < total {
		t.Errorf("the sync database holds %d commits, want every one of %d", n, total)
	}
	if got := s.sql(t, "select url from dolt_remotes where name = 'sync_relay'"); !strings.Contains(got, sr.StoreURL()) {
		t.Errorf("sync_relay remote after the re-cut: %q", got)
	}
	s.sql(t, "CALL DOLT_FETCH('sync_relay')")
	// a write pushes through the re-cut relay and its clone pulls it
	s.commit(t, 0)
	s.sql(t, "CALL DOLT_PUSH('sync_relay', 'main')")
	if err := sr.EnsureClone(syncURL); err != nil {
		t.Fatalf("the relay clone after the re-cut: %v", err)
	}
	if n := heldDepth(t, sr.StoreURL()); n < 9 || n > 14 {
		t.Errorf("the sync relay holds %d commits after a push through it", n)
	}
	// run again: a re-cut from the bounded relay's own store is as deep as before, never deeper
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("second Bound = %v, %v", out, err)
	}
	if n := heldDepth(t, sr.StoreURL()); n < 8 || n > 14 {
		t.Errorf("the sync relay holds %d commits after a second Bound", n)
	}
}

// A sync cycle holds sync.lock while it works in the sync relay's clone and against the server;
// Bound must not re-cut the relay or swap the live store under it. It returns Held and leaves
// every store as it was.
func TestBoundHeldWhileASyncHoldsTheSyncLock(t *testing.T) {
	s := newScratch(t, 40, 7)
	sr, _ := s.withSyncRelay(t)
	before := heldDepth(t, sr.StoreURL())
	lock, err := backup.FlockNB(filepath.Join(s.mugicrew, "sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	out, err := s.bound(t)
	if out != Held || err != nil {
		t.Fatalf("Bound = %v, %v; want Held, nil", out, err)
	}
	if n := heldDepth(t, sr.StoreURL()); n != before {
		t.Errorf("the sync relay was re-cut: %d commits, was %d", n, before)
	}
	if got := s.sql(t, "select count(*) from t"); got == "" { // the server still answers
		t.Errorf("the server did not answer after a held Bound")
	}
}

// A graph with a sync remote that has not synced yet (no relay store) is left without one.
func TestBoundWithASyncRemoteButNoSyncRelayStoreRunsTheRest(t *testing.T) {
	s := newScratch(t, 40, 7)
	s.sql(t, "CALL DOLT_REMOTE('add', 'sync', 'file://"+filepath.Join(t.TempDir(), "sync")+"')")
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if backup.SyncRelayAt(s.mugicrew).StoreExists() {
		t.Error("Bound created a sync relay store")
	}
}

// After a Bounding the backup relay's working clone is a --depth 1 clone, but Copies still reads
// the relay's oldest commit as the window boundary, not the date of the last push.
func TestCopiesReadsARecutRelaysOldestFromItsStoreNotItsClone(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	copies, err := Copies(s.beadsDir, s.mugicrew)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range copies {
		if c.Name != CopyBackupRelay {
			continue
		}
		age := time.Since(c.Oldest)
		if age < 6*24*time.Hour || age > 9*24*time.Hour {
			t.Errorf("backup relay oldest is %v old, want about the 7-day window boundary", age)
		}
		return
	}
	t.Fatalf("no backup relay row in %+v", copies)
}

func hasManifest(store string) bool {
	_, err := os.Stat(filepath.Join(store, "manifest"))
	return err == nil
}

func hasGhosts(store string) bool {
	_, err := os.Stat(filepath.Join(store, "ghostObjects.txt"))
	return err == nil
}

// A Device whose live store is shallow cannot push into a relay store that does not exist
// (Dolt refuses a shallow source into an empty store), so the missing store is seeded from the
// destination first, and backup push then succeeds and the remote still receives every commit.
func TestBackupPushRebuildsADeletedRelayStoreFromAShallowLiveStore(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("first push = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	if err := os.RemoveAll(filepath.Dir(rl.Store())); err != nil {
		t.Fatal(err)
	}
	orig := backup.LiveShallow
	backup.LiveShallow = func(string) bool { return true }
	t.Cleanup(func() { backup.LiveShallow = orig })

	s.commit(t, 0)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push with the relay deleted = %v, %v", out, err)
	}
	if !hasManifest(rl.Store()) {
		t.Error("the rebuilt relay store was not seeded from the backup remote")
	}
	if n := countCommits(t, cloneOf(t, "file://"+s.remote)); n < s.commits {
		t.Errorf("the backup remote holds %d commits, want %d", n, s.commits)
	}
}

// DOLT_REMOTE('add') on a file:// url creates the store directory empty, so a relay's first push
// finds the directory present; the seed keys on chunks, not on the directory.
func TestBackupPushSeedsAnEmptyRelayStoreDirFromAShallowLiveStore(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("first push = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	os.RemoveAll(filepath.Dir(rl.Store()))
	os.MkdirAll(rl.Store(), 0o755)
	orig := backup.LiveShallow
	backup.LiveShallow = func(string) bool { return true }
	t.Cleanup(func() { backup.LiveShallow = orig })

	s.commit(t, 0)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push with an empty relay store dir = %v, %v", out, err)
	}
	if !hasManifest(rl.Store()) {
		t.Error("the empty relay store dir was not seeded from the backup remote")
	}
}

// With a full live store the missing relay store is still created by the server's push, whole.
func TestBackupPushRebuildsADeletedRelayStoreFromAFullLiveStore(t *testing.T) {
	s := newScratch(t, 5, 7)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("first push = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	os.RemoveAll(filepath.Dir(rl.Store()))
	s.commit(t, 0)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push with the relay deleted = %v, %v", out, err)
	}
	if hasGhosts(rl.Store()) {
		t.Error("a full live store's relay was seeded shallow")
	}
}

// A shallow Device's first backup push to an empty destination has nothing to seed from.
func TestSeedFromAnEmptyDestinationIsNotAnError(t *testing.T) {
	s := newScratch(t, 3, 7)
	rl := backup.BackupRelayAt(s.mugicrew)
	orig := backup.LiveShallow
	backup.LiveShallow = func(string) bool { return true }
	t.Cleanup(func() { backup.LiveShallow = orig })
	if err := rl.Seed(s.beadsDir, "file://"+s.remote, backup.Creds{}); err != nil {
		t.Fatalf("Seed from an empty destination: %v", err)
	}
	if hasGhosts(rl.Store()) {
		t.Error("an empty destination seeded a shallow store")
	}
}

// A relay holding older history than the live store (a bounded restore, a --depth clone over an
// old relay) is re-cut by Bound and reported due, though the live store is within its window.
func TestBoundAndDueJudgeEachCopyByItsOwnOldestCommit(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil { // a full relay
		t.Fatalf("push = %v, %v", out, err)
	}
	orig := copies
	t.Cleanup(func() { copies = orig })
	copies = func(beadsDir, mugicrewDir string) ([]Copy, error) {
		cs, err := orig(beadsDir, mugicrewDir)
		for i := range cs {
			if cs[i].Name == CopyLive {
				cs[i].Oldest = time.Now().Add(-24 * time.Hour) // the live store alone is within the window
			}
		}
		return cs, err
	}
	if due, err := Due(s.beadsDir, s.root, s.mugicrew); err != nil || !due {
		t.Fatalf("Due = %v, %v, want the old relay to make it due", due, err)
	}
	if out, err := s.bound(t); out != Bounded || err != nil {
		t.Fatalf("Bound = %v, %v", out, err)
	}
	if n := heldDepth(t, backup.BackupRelayAt(s.mugicrew).StoreURL()); n > 12 {
		t.Errorf("the old relay still holds %d commits after Bound", n)
	}
}

// The seed gives a missing relay store as much history as the live store holds, so the swap's
// dolt clone --depth N from the relay is never deeper than the relay, and records the store's
// oldest commit so the relay's age is read from the store, not from its --depth 1 clone.
func TestSeededRelayHoldsAsDeepAsTheLiveStoreAndRecordsItsOldest(t *testing.T) {
	s := newScratch(t, 40, 7)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("first push = %v, %v", out, err)
	}
	rl := backup.BackupRelayAt(s.mugicrew)
	if err := os.RemoveAll(filepath.Dir(rl.Store())); err != nil {
		t.Fatal(err)
	}
	orig := backup.LiveShallow
	backup.LiveShallow = func(string) bool { return true }
	t.Cleanup(func() { backup.LiveShallow = orig })

	s.commit(t, 0)
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
		t.Fatalf("push with the relay deleted = %v, %v", out, err)
	}
	depth, _, err := Depth(s.beadsDir, time.Now().AddDate(0, 0, -s.window))
	if err != nil {
		t.Fatal(err)
	}
	if n := heldDepth(t, rl.StoreURL()); n < depth {
		t.Errorf("the seeded relay holds %d commits, fewer than the swap's depth %d", n, depth)
	}
	scratchDir := t.TempDir()
	sh(t, scratchDir, "dolt", "clone", "--depth", fmt.Sprint(depth), rl.StoreURL(), "swapped")
	oldest, err := relayOldest(rl)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(rl.Root(), backup.OldestFile)); err != nil {
		t.Errorf("the seed recorded no oldest file: %v", err)
	}
	if age := time.Since(oldest); age < 30*24*time.Hour {
		t.Errorf("the relay's oldest is %v old, want the live store's (about 40 days)", age)
	}
}

// TestRealACopiedGraphRefusesABackupPushWhileTheOwnedOriginalPushes: a cp -r of a real
// graph carries the original's remotes and location record, so the real Check refuses its
// backup push to the file:// remote and leaves it untouched; the owned original pushes.
func TestRealACopiedGraphRefusesABackupPushWhileTheOwnedOriginalPushes(t *testing.T) {
	s := newScratch(t, 1, 7)
	backup.CheckLocation = location.Check // newScratch stubbed it Owned; this test wants the real gate
	t.Cleanup(bd.PinActor("me@devA"))
	if err := os.MkdirAll(filepath.Join(s.beadsDir, "dolt", "g", ".dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := location.Own(s.beadsDir); err != nil {
		t.Fatal(err)
	}
	cpy := filepath.Join(t.TempDir(), ".beads")
	sh(t, filepath.Dir(cpy), "cp", "-r", s.beadsDir, cpy)

	if out, err := backup.Sync(cpy, "cli"); out != backup.Refused || !errors.Is(err, backup.ErrRefused) {
		t.Fatalf("the copy: %v %v; want Refused", out, err)
	}
	if ents, _ := os.ReadDir(s.remote); len(ents) != 0 {
		t.Fatalf("the refused copy reached the remote: %d entries", len(ents))
	}
	if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed {
		t.Fatalf("the original: %v %v; want Pushed", out, err)
	}
}
