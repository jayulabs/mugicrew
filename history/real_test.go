package history

import (
	"bytes"
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/internal/reap"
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
	reap.Reap(t, data)
	reap.DieWithParent(cmd)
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

// pushedTo makes the scratch's destination hold a dolt-init repo (plus a table commit when
// real), and returns the head the destination's main now has.
func (s *scratch) pushedTo(t *testing.T, real bool) string {
	t.Helper()
	src := t.TempDir()
	sh(t, src, "dolt", "init")
	if real {
		sh(t, src, "dolt", "sql", "-q", "create table x (id int primary key)")
		sh(t, src, "dolt", "add", ".")
		sh(t, src, "dolt", "commit", "-m", "x")
	}
	sh(t, src, "dolt", "remote", "add", "r", "file://"+s.remote)
	sh(t, src, "dolt", "push", "r", "main")
	return s.destHead(t)
}

func (s *scratch) destHead(t *testing.T) string {
	t.Helper()
	out := sh(t, cloneOf(t, "file://"+s.remote), "dolt", "sql", "-r", "csv", "-q", "select hashof('main')")
	return strings.TrimSpace(strings.Split(out, "\n")[1])
}

// --force seeds a destination whose main is only Dolt's empty starting commit, naming its hash.
func TestForceSeedsOverAnEmptyStartingCommit(t *testing.T) {
	s := newScratch(t, 3, 7)
	old := s.pushedTo(t, false)
	out, overwritten, _, err := backup.SyncForce(s.beadsDir, "cli", "")
	if out != backup.Pushed || err != nil || overwritten != old {
		t.Fatalf("SyncForce = %v, %q, %v; want Pushed over %q", out, overwritten, err, old)
	}
	if got := countCommits(t, cloneOf(t, "file://"+s.remote)); got != s.commits+1 {
		t.Errorf("destination holds %d commits, want the graph's %d", got, s.commits+1)
	}
}

// --force over a destination with real history refuses and leaves it untouched.
func TestForceRefusesADestinationWithRealHistory(t *testing.T) {
	s := newScratch(t, 3, 7)
	old := s.pushedTo(t, true)
	out, overwritten, _, err := backup.SyncForce(s.beadsDir, "cli", "")
	if out != backup.Failed || err == nil || err.Error() != backup.ErrForceRefused.Error() || overwritten != "" {
		t.Fatalf("SyncForce = %v, %q, %v; want a refusal", out, overwritten, err)
	}
	if got := s.destHead(t); got != old {
		t.Errorf("destination moved from %s to %s", old, got)
	}
}

func (s *scratch) shallowLive(t *testing.T) {
	t.Helper()
	orig := backup.LiveShallow
	backup.LiveShallow = func(string) bool { return true }
	t.Cleanup(func() { backup.LiveShallow = orig })
}

// A bounded Device never adopts a destination whose main is only the empty starting commit: the
// push fails in two sentences, the relay keeps no manifest, and a rerun fails the same way.
func TestBoundedRelaySeedNeverAdoptsTheEmptyStartingCommit(t *testing.T) {
	for _, withSync := range []bool{true, false} {
		t.Run(fmt.Sprintf("syncRemote=%v", withSync), func(t *testing.T) {
			s := newScratch(t, 3, 7)
			if withSync {
				s.sql(t, "CALL DOLT_REMOTE('add', 'sync', 'file://"+filepath.Join(t.TempDir(), "sync")+"')")
			}
			head := s.pushedTo(t, false)
			s.shallowLive(t)
			rl := backup.BackupRelayAt(s.mugicrew)
			for run := 0; run < 2; run++ {
				out, err := backup.Sync(s.beadsDir, "cli")
				if out != backup.Failed || err == nil {
					t.Fatalf("run %d: Sync = %v, %v; want Failed", run, out, err)
				}
				msg := err.Error()
				if strings.Contains(msg, "no common ancestor") || !strings.Contains(msg, head) || !strings.Contains(msg, s.remote) {
					t.Errorf("run %d: first sentence wrong: %q", run, msg)
				}
				if withSync == strings.Contains(msg, "--seed-from") {
					t.Errorf("run %d: second sentence wrong for withSync=%v: %q", run, withSync, msg)
				}
				if !withSync && !strings.HasSuffix(msg, backup.NoSyncRemoteSentence) {
					t.Errorf("run %d: want the FR 12 sentence, got %q", run, msg)
				}
				if hasManifest(rl.Store()) {
					t.Fatalf("run %d: the relay adopted the empty starting commit", run)
				}
			}
			if got := s.destHead(t); got != head {
				t.Errorf("destination moved from %s to %s", head, got)
			}
		})
	}
}

// --force on a bounded Device with no sync remote is refused, for an empty starting commit and
// for a destination with no Dolt data, and nothing reaches the destination.
func TestBoundedForceWithNoSyncRemoteRefuses(t *testing.T) {
	s := newScratch(t, 3, 7)
	s.shallowLive(t)
	head := s.pushedTo(t, false)
	out, _, _, err := backup.SyncForce(s.beadsDir, "cli", "")
	if out != backup.Failed || err == nil || !strings.HasSuffix(err.Error(), backup.NoSyncRemoteSentence) {
		t.Fatalf("SyncForce over the empty starting commit = %v, %v", out, err)
	}
	if got := s.destHead(t); got != head {
		t.Errorf("destination moved from %s to %s", head, got)
	}

	s2 := newScratch(t, 3, 7)
	s2.shallowLive(t)
	out, _, _, err = backup.SyncForce(s2.beadsDir, "cli", "")
	if out != backup.Failed || err == nil || !strings.HasSuffix(err.Error(), backup.NoSyncRemoteSentence) {
		t.Fatalf("SyncForce over no Dolt data = %v, %v", out, err)
	}
	if hasManifest(backup.BackupRelayAt(s2.mugicrew).Store()) {
		t.Error("the relay was seeded")
	}
}

// A bounded Device whose graph has a full-history sync remote seeds a fresh destination from a
// whole clone of it under --force: the destination ends with the sync database's history plus
// the live head, even when the sync database is ahead of live main, and the relay's oldest is
// the root's date.
func TestBoundedForceSeedsFromTheSyncDatabase(t *testing.T) {
	for _, tc := range []struct {
		name     string
		emptyDst bool // a dolt init destination, else no Dolt data
		ahead    bool // the sync database holds a commit live main lacks
	}{
		{"empty starting commit", true, false},
		{"empty starting commit, sync ahead", true, true},
		{"no Dolt data", false, false},
		{"no Dolt data, sync ahead", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScratch(t, 3, 7)
			_, syncURL := s.withSyncRelay(t)
			s.shallowLive(t)
			if tc.ahead {
				c := cloneOf(t, syncURL)
				sh(t, c, "dolt", "sql", "-q", "insert into t values (9999, 1)")
				sh(t, c, "dolt", "add", ".")
				sh(t, c, "dolt", "commit", "-m", "sibling")
				sh(t, c, "dolt", "push", "origin", "main")
			}
			if tc.emptyDst {
				s.pushedTo(t, false)
			}
			out, _, _, err := backup.SyncForce(s.beadsDir, "cli", "")
			if out != backup.Pushed || err != nil {
				t.Fatalf("SyncForce = %v, %v", out, err)
			}
			live := strings.TrimSpace(strings.Split(s.sql(t, "select hashof('main')"), "\n")[1])
			if got := s.destHead(t); got != live {
				t.Errorf("destination main %s, want the live head %s", got, live)
			}
			if got := countCommits(t, cloneOf(t, "file://"+s.remote)); got < s.commits+1 {
				t.Errorf("destination holds %d commits, want the sync database's %d", got, s.commits+1)
			}
			rl := backup.BackupRelayAt(s.mugicrew)
			if hasGhosts(rl.Store()) {
				t.Error("the relay store is shallow")
			}
			b, err := os.ReadFile(filepath.Join(filepath.Dir(rl.Store()), backup.OldestFile))
			oldest, perr := backup.ParseDate(strings.TrimSpace(string(b)))
			if err != nil || perr != nil || time.Since(oldest) < 3*24*time.Hour {
				t.Errorf("relay oldest %q (%v, %v); want the root's date", b, err, perr)
			}
			// a later run never forces: the relay push is plain
			s.commit(t, 0)
			if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
				t.Errorf("next Sync = %v, %v", out, err)
			}
		})
	}
}

// A bounded Device with no sync remote seeds a fresh destination from a whole file:// copy of the
// graph named by --seed-from: the destination ends with live main's head over the source's
// history, whether the source is level with, behind or beside live main; the relay is whole, its
// oldest is the root's date and the next plain Sync pushes unforced.
func TestBoundedForceSeedsFromANamedSource(t *testing.T) {
	for _, tc := range []struct {
		name     string
		emptyDst bool // a dolt init destination, else no Dolt data
		behind   bool // live main holds a commit the source lacks
		ahead    bool // the source holds a commit live main lacks
	}{
		{"empty starting commit", true, false, false},
		{"no Dolt data", false, false, false},
		{"empty starting commit, source behind", true, true, false},
		{"no Dolt data, source behind", false, true, false},
		{"empty starting commit, source beside", true, false, true},
		{"no Dolt data, source beside", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScratch(t, 3, 7)
			srcDir := filepath.Join(t.TempDir(), "source")
			os.MkdirAll(srcDir, 0o755)
			s.sql(t, "CALL DOLT_REMOTE('add', 'src', 'file://"+srcDir+"'); CALL DOLT_PUSH('src', 'main'); CALL DOLT_REMOTE('remove', 'src')")
			srcURL := "file://" + srcDir
			if tc.behind {
				s.commit(t, 0)
			}
			if tc.ahead {
				c := cloneOf(t, srcURL)
				sh(t, c, "dolt", "sql", "-q", "insert into t values (9999, 1)")
				sh(t, c, "dolt", "add", ".")
				sh(t, c, "dolt", "commit", "-m", "sibling")
				sh(t, c, "dolt", "push", "origin", "main")
			}
			s.shallowLive(t)
			old := ""
			if tc.emptyDst {
				old = s.pushedTo(t, false)
			}
			out, overwritten, source, err := backup.SyncForce(s.beadsDir, "cli", srcURL)
			if out != backup.Pushed || err != nil || source != srcURL || overwritten != old {
				t.Fatalf("SyncForce = %v, %q, %q, %v; want over %q from %q", out, overwritten, source, err, old, srcURL)
			}
			live := strings.TrimSpace(strings.Split(s.sql(t, "select hashof('main')"), "\n")[1])
			if got := s.destHead(t); got != live {
				t.Errorf("destination main %s, want the live head %s", got, live)
			}
			if got := countCommits(t, cloneOf(t, "file://"+s.remote)); got < s.commits+1 {
				t.Errorf("destination holds %d commits, want the source's %d", got, s.commits+1)
			}
			rl := backup.BackupRelayAt(s.mugicrew)
			if hasGhosts(rl.Store()) {
				t.Error("the relay store is shallow")
			}
			b, err := os.ReadFile(filepath.Join(filepath.Dir(rl.Store()), backup.OldestFile))
			oldest, perr := backup.ParseDate(strings.TrimSpace(string(b)))
			if err != nil || perr != nil || time.Since(oldest) < 3*24*time.Hour {
				t.Errorf("relay oldest %q (%v, %v); want the root's date", b, err, perr)
			}
			s.commit(t, 0)
			if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
				t.Errorf("next Sync = %v, %v", out, err)
			}
		})
	}
}

// --seed-from is refused in one sentence, before any push, whenever the named source would not be
// used: the graph has a sync remote, the relay already holds chunks, the live store is whole, or
// the destination holds data. Nothing moves, and the source's credential never appears.
func TestSeedFromRefusesWhenTheSourceWouldNotBeUsed(t *testing.T) {
	const src = "https://seeduser:seedpass@example.invalid/old"
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, s *scratch) (head string)
		want  string
	}{
		{"sync remote", func(t *testing.T, s *scratch) string {
			s.withSyncRelay(t)
			s.shallowLive(t)
			return s.pushedTo(t, false)
		}, "sync remote"},
		{"relay holds chunks", func(t *testing.T, s *scratch) string {
			if out, err := backup.Sync(s.beadsDir, "cli"); out != backup.Pushed || err != nil {
				t.Fatalf("Sync = %v, %v", out, err)
			}
			s.shallowLive(t)
			return s.destHead(t)
		}, "already holds data"},
		{"live store whole", func(t *testing.T, s *scratch) string {
			return s.pushedTo(t, false)
		}, "is whole"},
		{"destination holds data", func(t *testing.T, s *scratch) string {
			s.shallowLive(t)
			return s.pushedTo(t, true)
		}, "destination"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newScratch(t, 3, 7)
			head := tc.setup(t, s)
			store := backup.BackupRelayAt(s.mugicrew).Store()
			had := hasManifest(store)
			out, _, _, err := backup.SyncForce(s.beadsDir, "cli", src)
			if out != backup.Failed || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("SyncForce = %v, %v; want a refusal mentioning %q", out, err, tc.want)
			}
			if msg := err.Error(); strings.Contains(msg, "seedpass") || strings.Contains(msg, "seeduser") || !strings.Contains(msg, "example.invalid") || strings.Contains(msg, "\n") {
				t.Errorf("refusal %q leaks the credential or is not one sentence naming the source", msg)
			}
			if got := s.destHead(t); got != head {
				t.Errorf("destination moved from %s to %s", head, got)
			}
			if hasManifest(store) != had {
				t.Errorf("relay manifest presence changed from %v", had)
			}
		})
	}
}

// seedSource pushes the scratch graph's whole history to a fresh file:// source and returns its url.
func (s *scratch) seedSource(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "source")
	os.MkdirAll(dir, 0o755)
	s.sql(t, "CALL DOLT_REMOTE('add', 'src', 'file://"+dir+"'); CALL DOLT_PUSH('src', 'main'); CALL DOLT_REMOTE('remove', 'src')")
	return "file://" + dir
}

// boundaryAt makes the live boundary the commit n commits below main's head (a whole harness
// store stands in for a shallow one), returning its hash.
func (s *scratch) boundaryAt(t *testing.T, n int) string {
	t.Helper()
	out := s.sql(t, fmt.Sprintf("select commit_hash from dolt_log('main') limit 1 offset %d", n))
	h := strings.TrimSpace(strings.Split(out, "\n")[1])
	orig := backup.LiveBoundary
	backup.LiveBoundary = func(string) ([]string, error) { return []string{h}, nil }
	t.Cleanup(func() { backup.LiveBoundary = orig })
	return h
}

// A plain dolt clone of a shallow store records no ghosts but cannot walk its log past the
// boundary, so the whole guard rests on the failed walk (and on a ghosts file where one exists).
func TestPlainCloneOfAShallowSourceRecordsNoGhostsButCannotWalk(t *testing.T) {
	s := newScratch(t, 5, 30)
	src := s.seedSource(t)
	shallow := t.TempDir()
	sh(t, shallow, "dolt", "clone", "--depth", "2", src, "c")
	store := filepath.Join(t.TempDir(), "store")
	if err := backup.AdoptClone(filepath.Join(shallow, "c"), store); err != nil {
		t.Fatal(err)
	}
	if !hasGhosts(store) {
		t.Fatal("a --depth clone's store holds no ghosts")
	}
	c := cloneOf(t, "file://"+store)
	if hasGhosts(c + "/.dolt/noms") {
		t.Error("a plain clone of a shallow source records ghosts: the guard can test for them alone")
	}
	cmd := exec.Command("dolt", "sql", "-q", "select commit_hash from dolt_log('main')")
	cmd.Dir = c
	if err := cmd.Run(); err == nil {
		t.Error("a plain clone of a shallow source walks its whole log")
	}
}

// On a shallow live store the boundary query returns the oldest commit main holds, and a merge
// straddling the cut gives each commit with a missing parent.
func TestBoundaryCommitsAreThoseWithAParentMissingFromTheLog(t *testing.T) {
	s := newScratch(t, 5, 30)
	src := s.seedSource(t)
	parent := t.TempDir()
	sh(t, parent, "dolt", "clone", "--depth", "3", src, "g")
	c := filepath.Join(parent, "g")
	q := func() []string {
		out := sh(t, c, "dolt", "sql", "-r", "csv", "-q", "select commit_hash, parents from dolt_log('main', '--parents')")
		rows, err := backup.ParseRows(out)
		if err != nil {
			t.Fatal(err)
		}
		return backup.BoundaryOf(rows)
	}
	oldest := strings.TrimSpace(strings.Split(sh(t, c, "dolt", "sql", "-r", "csv", "-q",
		"select commit_hash from dolt_log('main') order by date asc limit 1"), "\n")[1])
	if got := q(); len(got) != 1 || got[0] != oldest {
		t.Fatalf("boundary = %v, want only the oldest commit %s", got, oldest)
	}
	// a whole store has none
	whole := cloneOf(t, src)
	out := sh(t, whole, "dolt", "sql", "-r", "csv", "-q", "select commit_hash, parents from dolt_log('main', '--parents')")
	rows, _ := backup.ParseRows(out)
	if got := backup.BoundaryOf(rows); len(got) != 0 {
		t.Errorf("a whole store has boundary commits %v", got)
	}
	// a merge straddling the cut: two commits each listing a parent below it
	if got := backup.BoundaryOf([][]string{{"m", "a, g1"}, {"a", "b"}, {"b", "g2"}, {"top", "m"}}); len(got) != 2 || got[0] != "m" || got[1] != "b" {
		t.Errorf("boundary of a straddling merge = %v, want m and b", got)
	}
}

// The live server's boundary read returns the oldest commit main holds when live is shallow; here
// the harness store is whole, so it returns none.
func TestLiveBoundaryOfAWholeStoreIsEmpty(t *testing.T) {
	s := newScratch(t, 3, 7)
	got, err := backup.BoundaryCommits(s.beadsDir)
	if err != nil || len(got) != 0 {
		t.Fatalf("BoundaryCommits = %v, %v; want none", got, err)
	}
}

// A --seed-from source that is shallow, unrelated, or older than the boundary is refused in one
// sentence before adoption: the relay is not seeded, the destination does not move and no
// ghost-free manifest appears.
func TestSeedFromRefusesAWrongSource(t *testing.T) {
	for _, tc := range []string{"shallow", "unrelated", "older than the boundary"} {
		t.Run(tc, func(t *testing.T) {
			s := newScratch(t, 4, 30)
			var src, want string
			var boundary string
			switch tc {
			case "shallow":
				full := s.seedSource(t)
				parent := t.TempDir()
				sh(t, parent, "dolt", "clone", "--depth", "2", full, "c")
				store := filepath.Join(t.TempDir(), "store")
				if err := backup.AdoptClone(filepath.Join(parent, "c"), store); err != nil {
					t.Fatal(err)
				}
				src, want = "file://"+store, "is not a whole copy of the graph's history."
			case "unrelated":
				d := t.TempDir()
				sh(t, d, "dolt", "init")
				sh(t, d, "dolt", "sql", "-q", "create table z (id int primary key)")
				sh(t, d, "dolt", "add", ".")
				sh(t, d, "dolt", "commit", "-m", "z")
				r := filepath.Join(t.TempDir(), "r")
				os.MkdirAll(r, 0o755)
				sh(t, d, "dolt", "remote", "add", "r", "file://"+r)
				sh(t, d, "dolt", "push", "r", "main")
				src = "file://" + r
			case "older than the boundary":
				src = s.seedSource(t)
				s.commit(t, 0)
				s.commit(t, 0)
			}
			boundary = s.boundaryAt(t, 0) // the newest commit: neither an unrelated nor an older source holds it
			if tc != "shallow" {
				want = "does not hold the live store's boundary commit " + boundary + " on main."
			}
			s.shallowLive(t)
			head := s.pushedTo(t, false)
			out, _, source, err := backup.SyncForce(s.beadsDir, "cli", src)
			if out != backup.Failed || err == nil || source != "" || !strings.HasSuffix(err.Error(), want) ||
				strings.Count(err.Error(), ". ") != 0 {
				t.Fatalf("SyncForce = %v, %q, %v; want a refusal ending %q", out, source, err, want)
			}
			rl := backup.BackupRelayAt(s.mugicrew)
			if hasManifest(rl.Store()) {
				t.Error("the relay was seeded")
			}
			if _, err := os.Stat(rl.Store() + ".seed"); err == nil {
				t.Error("the scratch clone was left behind")
			}
			if got := s.destHead(t); got != head {
				t.Errorf("destination moved from %s to %s", head, got)
			}
		})
	}
}

// A source that holds the live boundary commit still seeds.
func TestSeedFromAcceptsASourceHoldingTheBoundary(t *testing.T) {
	s := newScratch(t, 4, 30)
	src := s.seedSource(t)
	s.boundaryAt(t, 3)
	s.shallowLive(t)
	out, _, source, err := backup.SyncForce(s.beadsDir, "cli", src)
	if out != backup.Pushed || err != nil || source != src {
		t.Fatalf("SyncForce = %v, %q, %v", out, source, err)
	}
}
