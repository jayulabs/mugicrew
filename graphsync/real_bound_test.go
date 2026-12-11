package graphsync

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/backup"
	bdpkg "jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/history"
)

// boundedPair is two scratch Devices on a full-history sync database, each with a backup
// remote and a History window of one day, that Bounding judges against a clock it moves.
type boundedPair struct {
	t    *testing.T
	a, b *device
	mid  time.Time // the instant between the seed's commits and every later one
	at   time.Time // what Bounding takes for now
	cut  map[string]bool // beadsDirs whose live store shallow() has re-cut
}

func newBoundedPair(t *testing.T) *boundedPair {
	a, b := twoDevices(t)
	p := &boundedPair{t: t, a: a, b: b, cut: map[string]bool{}}
	for _, d := range []*device{a, b} {
		d.mugicrew = filepath.Join(d.dir, ".git", "mugicrew") // where the verb's git common dir puts it
		os.MkdirAll(filepath.Join(d.dir, ".mugicrew"), 0o755)
		if err := os.WriteFile(filepath.Join(d.dir, ".mugicrew", "config.toml"), []byte("[history]\nwindow_days = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		remote := filepath.Join(t.TempDir(), "backup")
		os.MkdirAll(remote, 0o755)
		d.sql("CALL DOLT_REMOTE('add', 'backup', 'file://" + remote + "')")
	}
	time.Sleep(50 * time.Millisecond)
	p.mid = time.Now()
	time.Sleep(50 * time.Millisecond)
	p.at = p.mid.Add(24 * time.Hour) // a window of 1 day starting at mid
	// the scratch servers keep their data outside beadsDir, where the shallow marker is read
	origShallow := backup.LiveShallow
	backup.LiveShallow = func(dir string) bool { return p.cut[dir] }
	t.Cleanup(func() { backup.LiveShallow = origShallow })
	t.Cleanup(history.Stub(history.Seams{
		GraphRow: func(string) (string, bdpkg.RowState, error) { return "root", bdpkg.RowConfirmed, nil },
		Swap:     func(string, string, backup.Relay, int, func() bool) error { return nil }, // the scratch servers are not bd's
		Now:      func() time.Time { return p.at },
	}))
	return p
}

// bound is mugicrew history bound as d, the clock at p.at.
func (p *boundedPair) bound(d *device) {
	p.t.Helper()
	p.t.Chdir(d.dir)
	if out, err := history.Bound(d.beadsDir, d.dir, d.mugicrew, "cli"); out != history.Bounded || err != nil {
		p.t.Fatalf("%s: Bound = %v, %v", d.name, out, err)
	}
}

// shallow re-cuts d's live store with dolt clone --depth from the sync database, as
// install.md's second-Device procedure does, then re-adds the sync and backup remotes
// the clone does not carry. Its live store holds ghost chunks from then on.
func (p *boundedPair) shallow(d *device, syncURL string, depth int) {
	p.t.Helper()
	meta, err := os.ReadFile(filepath.Join(d.beadsDir, "metadata.json"))
	if err != nil {
		p.t.Fatal(err)
	}
	m := regexp.MustCompile(`"dolt_database":\s*"([^"]+)"`).FindStringSubmatch(string(meta))
	if m == nil {
		p.t.Fatalf("%s: no dolt_database in metadata.json", d.name)
	}
	bk := strings.TrimSpace(mustRow(p.t, d, "select url from dolt_remotes where name = 'backup'")[0])
	d.sql("CALL DOLT_PUSH('backup', 'main')") // another Device's backup push, so the remote holds main to seed a relay from
	srv := filepath.Join(filepath.Dir(d.dir), "srv"+strings.TrimPrefix(d.name, "dev")) // the server's data dir, as twoDevices made it
	run(p.t, srv, nil, "dolt", "sql", "-q", "DROP DATABASE "+m[1])
	run(p.t, srv, nil, "dolt", "sql", "-q", "CALL DOLT_CLONE('--remote','sync','--depth','"+fmt.Sprint(depth)+"','"+syncURL+"','"+m[1]+"')")
	d.sql("CALL DOLT_REMOTE('add', 'backup', '" + bk + "')")
	// the swap restores the relay remotes (Spec FR 10) the re-cut clone does not carry
	for _, r := range []backup.Relay{backup.BackupRelayAt(d.mugicrew), backup.SyncRelayAt(d.mugicrew)} {
		if r.StoreExists() {
			if err := r.EnsureRemote(d.beadsDir); err != nil {
				p.t.Fatal(err)
			}
			d.sql("CALL DOLT_FETCH('" + r.RemoteName() + "')")
		}
	}
	p.cut[d.beadsDir] = true
}

// held is how many commits the bare store at url holds: the deepest dolt clone --depth that succeeds.
func held(t *testing.T, url string) int {
	t.Helper()
	n := 0
	for ; n < 200; n++ {
		cmd := exec.Command("dolt", "clone", "--depth", fmt.Sprint(n+1), url, "c")
		cmd.Dir = t.TempDir()
		if cmd.Run() != nil {
			break
		}
	}
	return n
}

// Spec D4 step 3, FR 4, 10 against real Dolt: two Devices whose backup and sync relays are
// bounded keep syncing through the full sync database, for a fast-forward, a true merge and
// a conflict hold, and a Device bounded past everything it held still comes back and syncs.
func TestRealBoundedDevicesKeepSyncingThroughTheFullSyncDatabase(t *testing.T) {
	p := newBoundedPair(t)
	a, b := p.a, p.b
	syncURL := ""
	root := a.id("root")

	// both Devices have synced and hold the whole history, then each is bounded
	for i := 0; i < 8; i++ {
		a.bd("create", fmt.Sprintf("p2-a%d", i), "--type", "task", "-q")
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B: %v %v", out, err)
	}
	for i := 0; i < 8; i++ { // B pushes too, so its sync relay's main is at its tip
		b.bd("create", fmt.Sprintf("p2-b%d", i), "--type", "task", "-q")
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B: %v %v", out, err)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	syncURL = strings.TrimSpace(strings.Join(mustRow(t, a, "select url from dolt_remotes where name = 'sync'"), ""))
	full := held(t, syncURL)
	// What the real swap leaves each Device: a live store cut with dolt clone --depth, holding
	// ghost chunks, before its first Bounding: the backup relay store is seeded, not pushed into empty.
	for _, d := range []*device{a, b} {
		depth, _, err := history.Depth(d.beadsDir, p.mid) // what the real swap cuts the live store to
		if err != nil {
			t.Fatal(err)
		}
		p.shallow(d, syncURL, depth)
		if n := strings.TrimSpace(mustRow(t, d, "select count(*) from dolt_log('main')")[0]); n == fmt.Sprint(full) {
			t.Fatalf("%s: the live store still holds the whole history (%s commits)", d.name, n)
		}
	}
	for _, d := range []*device{a, b} {
		sr := backup.SyncRelayAt(d.mugicrew)
		if n := held(t, sr.StoreURL()); n < full {
			t.Fatalf("%s: the sync relay starts with %d of %d commits", d.name, n, full)
		}
		p.bound(d)
		if n := held(t, sr.StoreURL()); n >= full || n < 2 {
			t.Errorf("%s: the sync relay holds %d commits after Bounding, the sync database %d", d.name, n, full)
		}
	}
	if n := held(t, syncURL); n != full {
		t.Errorf("Bounding changed the sync database: %d commits, was %d", n, full)
	}

	// fast-forward
	a.bd("create", "ff", "--type", "task", "-q")
	if out, res, err := a.sync(trigA); out != Synced || err != nil || res.Pushed == 0 {
		t.Fatalf("A pushes after Bounding: %v %+v %v", out, res, err)
	}
	if out, res, err := b.sync(trigB); out != Synced || err != nil || res.Pulled == 0 {
		t.Fatalf("B fast-forwards after Bounding: %v %+v %v", out, res, err)
	}
	if !strings.Contains(b.titles(), "ff") {
		t.Errorf("B lacks A's bead: %s", b.titles())
	}

	// B offline: A bounds to a window that no longer reaches B's last commit while B is away,
	// then B comes back and syncs through the sync database, which keeps what A's copies dropped
	b.bd("create", "b-offline", "--type", "task", "-q")
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B: %v %v", out, err)
	}
	time.Sleep(50 * time.Millisecond)
	away := time.Now()
	time.Sleep(50 * time.Millisecond)
	a.bd("create", "a-while-b-away", "--type", "task", "-q")
	a.bd("create", "a-while-b-away-2", "--type", "task", "-q")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	p.at = away.Add(24 * time.Hour)
	p.bound(a)
	if n := held(t, backup.SyncRelayAt(a.mugicrew).StoreURL()); n < 2 || n > 8 {
		t.Errorf("A's sync relay holds %d commits, none from before B went away", n)
	}
	if out, res, err := b.sync(trigB); out != Synced || err != nil || res.Pulled == 0 {
		t.Fatalf("B back after A's window passed its last commit: %v %+v %v", out, res, err)
	}
	if !strings.Contains(b.titles(), "a-while-b-away-2") {
		t.Errorf("B lacks what A wrote while it was away: %s", b.titles())
	}

	// true merge
	a.bd("create", "m-a", "--type", "task", "-q")
	b.bd("create", "m-b", "--type", "task", "-q")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, res, err := b.sync(trigB); out != Synced || err != nil || res.Pulled == 0 || res.Pushed == 0 {
		t.Fatalf("B merges after Bounding: %v %+v %v", out, res, err)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if a.titles() != b.titles() || !strings.Contains(a.titles(), "m-a") || !strings.Contains(a.titles(), "m-b") {
		t.Errorf("both Devices hold both edits: A %q B %q", a.titles(), b.titles())
	}

	// a conflict hold, classified as an edit on both
	a.bd("update", root, "--title", "root-from-a")
	b.bd("update", root, "--title", "root-from-b")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	out, _, err := b.sync(trigB)
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("B holds on the edit after Bounding: %v %v", out, err)
	}
	l, err := List(b.beadsDir)
	if err != nil || len(l.Edits) != 1 || l.Edits[0].Bead != root {
		t.Fatalf("B lists the one edit: %+v %v", l, err)
	}
	for _, f := range l.Edits[0].Rows[0].Fields {
		if f.Name == "title" && (f.Base != "root" || f.Ours != "root-from-b" || f.Theirs != "root-from-a") {
			t.Errorf("base, ours and theirs: %+v", f)
		}
	}
}

func mustRow(t *testing.T, d *device, q string) []string {
	t.Helper()
	rows, err := backup.Query(d.beadsDir, q)
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %q: %v %v", d.name, q, rows, err)
	}
	return rows[0]
}
