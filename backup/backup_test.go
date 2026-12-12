package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stub scripts SQL: out keyed by a substring of the statement; every statement is kept.
func stub(t *testing.T, out map[string]string, err error) *[]string {
	t.Helper()
	orig := SQL
	t.Cleanup(func() { SQL = orig })
	var seen []string
	SQL = func(_, q string) (string, error) {
		seen = append(seen, q)
		if err != nil {
			return "", err
		}
		for k, v := range out {
			if strings.Contains(q, k) {
				return v, nil
			}
		}
		return "", nil
	}
	return &seen
}

func TestRemote(t *testing.T) {
	stub(t, map[string]string{"dolt_remotes": "url\nfile:///mnt/bk\n"}, nil)
	if url, ok, err := Remote("b"); err != nil || !ok || url != "file:///mnt/bk" {
		t.Errorf("present: %q %v %v", url, ok, err)
	}
	stub(t, map[string]string{"dolt_remotes": "url\n"}, nil)
	if _, ok, err := Remote("b"); err != nil || ok {
		t.Errorf("absent: ok %v err %v", ok, err)
	}
	stub(t, nil, errors.New("down"))
	if _, _, err := Remote("b"); err == nil {
		t.Error("a runner error must surface")
	}
}

func TestUnpushed(t *testing.T) {
	marked := "1"
	stubFn := func(out map[string]string) *[]string {
		out["dolt_remote_branches"] = "count(*)\n" + marked + "\n"
		return stub(t, out, nil)
	}
	stubFn(map[string]string{"dolt_log": "count(*),min(date)\n0,\n"})
	if n, old, err := Unpushed("b"); err != nil || n != 0 || !old.IsZero() {
		t.Errorf("zero: %d %v %v", n, old, err)
	}
	seen := stubFn(map[string]string{"dolt_log": "count(*),min(date)\n3,2026-10-28 01:02:03.5\n"})
	n, old, err := Unpushed("b")
	if err != nil || n != 3 || !old.Equal(time.Date(2026, 10, 28, 1, 2, 3, 500_000_000, time.UTC)) {
		t.Errorf("N: %d %v %v", n, old, err)
	}
	if got := (*seen)[len(*seen)-1]; !strings.Contains(got, "dolt_log('remotes/backup_relay/pushed..main')") {
		t.Errorf("marked read: %q", got)
	}
	marked = "0" // no mark: all of main
	seen = stubFn(map[string]string{"dolt_log": "count(*),min(date)\n9,2026-10-01 00:00:00\n"})
	if n, old, err := Unpushed("b"); err != nil || n != 9 || old.IsZero() {
		t.Errorf("no mark: %d %v %v", n, old, err)
	}
	if got := (*seen)[len(*seen)-1]; !strings.Contains(got, "dolt_log('main')") {
		t.Errorf("unmarked read: %q", got)
	}
}

func TestPushCallIsCredentialFreeToTheRelay(t *testing.T) {
	if got := pushCall(false); got != "CALL DOLT_PUSH('backup_relay', 'main')" {
		t.Errorf("pushCall = %q", got)
	}
}

func TestStale(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		oldest time.Time
		want   bool
	}{
		{"just under 24h", now.Add(-24*time.Hour + time.Minute), false},
		{"just over 24h", now.Add(-24*time.Hour - time.Minute), true},
		{"zero unpushed", time.Time{}, false},
	} {
		if got := Stale(tc.oldest, now); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestSameFilesystem(t *testing.T) {
	beads := t.TempDir()
	if !SameFilesystem("file://"+beads, beads) {
		t.Error("same dir not same filesystem")
	}
	if !SameFilesystem("file://"+filepath.Join(beads, "not", "yet"), beads) {
		t.Error("uncreated child should resolve via nearest parent")
	}
	if SameFilesystem("https://dolt.example/db", beads) {
		t.Error("non-file URL counted as same filesystem")
	}
	if fi, err := os.Stat("/dev/shm"); err == nil && fi.IsDir() {
		if SameFilesystem("file:///dev/shm", beads) == SameFilesystem("file://"+beads, beads) {
			t.Skip("/dev/shm shares a device with the temp dir")
		}
	}
}

func TestRemoteByNameQueriesTheNamedRemoteOnly(t *testing.T) {
	seen := stub(t, map[string]string{"dolt_remotes": "url\nfile:///x\n"}, nil)
	url, ok, err := RemoteByName("b", "sync")
	if err != nil || !ok || url != "file:///x" {
		t.Fatalf("sync: %q %v %v", url, ok, err)
	}
	if q := (*seen)[0]; !strings.Contains(q, "name = 'sync'") {
		t.Errorf("query must name the remote: %s", q)
	}
	// Remote (the backup's) asks for backup only, so a graph holding just a
	// sync remote has no backup remote.
	seen = stub(t, map[string]string{"name = 'backup'": "url\n"}, nil)
	if _, ok, _ := Remote("b"); ok {
		t.Error("a sync remote must not read as a backup remote")
	}
	if !strings.Contains((*seen)[0], "name = 'backup'") {
		t.Errorf("Remote must ask for backup: %v", *seen)
	}
}

func TestRelayIsParameterized(t *testing.T) {
	b := relayAt("/g/mugicrew")
	if b.store != "/g/mugicrew/backup-relay/store" || b.remote != "backup_relay" || b.pushed != "pushed" || b.dest != "backup" || b.branch != "main" {
		t.Errorf("backup relay changed: %+v", b)
	}
	s := relayIn("/g/mugicrew", "sync-relay", "sync_relay", "synced", "sync", "main")
	if s.store != "/g/mugicrew/sync-relay/store" || s.remote != "sync_relay" || s.dest != "sync" {
		t.Errorf("sync relay: %+v", s)
	}
	seen := stub(t, map[string]string{"dolt_remotes": "url\n"}, nil)
	dir := t.TempDir()
	s = relayIn(dir, "sync-relay", "sync_relay", "synced", "sync", "main")
	if err := s.ensureRemote("b"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(*seen, "\n")
	if !strings.Contains(joined, "'sync_relay'") || strings.Contains(joined, "backup_relay") {
		t.Errorf("ensureRemote must use the relay's own remote name: %s", joined)
	}
}

func TestQuoteEscapesBackslashAndQuote(t *testing.T) {
	if got, want := Quote(`a\'b`), `'a\\''b'`; got != want {
		t.Fatalf("Quote = %s, want %s", got, want)
	}
}
