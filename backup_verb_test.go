package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/internal/isolate"
	"jayulabs.org/mugicrew/location"
)

// backupWorld runs the verb in a temp git repo with backup.SQL scripted and the
// default slog logger writing JSON into events.
type backupWorld struct {
	args []string // after "push"; the flags a run passes

	remote   string // dolt_remotes' url column rows, "" for none
	unpushed string // dolt_log row: "N,date"
	pushErr  error  // the server's push to the relay
	// relayURL is what the graph's backup_relay remote points at ("" = this clone's store).
	relayURL string
	// noRelayRemote leaves the graph without a backup_relay remote.
	noRelayRemote bool
	// doltFail maps a dolt CLI command line (space-joined args) to its failure.
	doltFail map[string]error
	// doltOut maps a dolt CLI command line to the output it prints.
	doltOut map[string]string
	// preClone makes the relay's clone exist before the run.
	preClone bool
	// fetchErr fails the server's fetch of the relay.
	fetchErr error
	dolt     []doltCall
	// remoteErr and unpushedErr fail the dolt_remotes and dolt_log reads.
	remoteErr, unpushedErr error
	calls                  []string
	events                 bytes.Buffer
	// envFile, when set, is the body of ~/.config/mugicrew/backup.env.
	envFile string
	// liveShallow makes the live store read as a --depth copy, so the verb seeds the relay.
	liveShallow bool
	// verdict is the location record's answer; nil reads as Owned.
	verdict *location.Verdict
	// destEmpty makes the destination's main read as Dolt's empty starting commit (hash
	// emptyHead); otherwise a main the branch listing shows holds real history.
	destEmpty bool
	// noSync makes the graph's sync remote read as absent.
	noSync bool
}

const emptyHead = "c25i2k0hbsg575r6um7hcqooc7la90dq"

type doltCall struct {
	dir  string
	args string
	env  []string
}

func (w *backupWorld) run(t *testing.T, holdLock bool, env map[string]string) (int, string, string) {
	t.Helper()
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(repo)
	isolate.Dirs(t)
	if w.envFile != "" {
		home, _ := os.UserHomeDir()
		p := filepath.Join(home, ".config", "mugicrew", "backup.env")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(w.envFile), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The host's store must not leak in: a bounded one reads shallow and sends every push down
	// the seed path.
	t.Setenv("BEADS_DIR", filepath.Join(repo, "scratch-beads"))
	for k, v := range env {
		t.Setenv(k, v)
	}
	t.Setenv("DOLT_REMOTE_USER", env["DOLT_REMOTE_USER"])
	if holdLock {
		dir := filepath.Join(repo, ".git", "mugicrew")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(filepath.Join(dir, "backup.lock"), os.O_RDWR|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
	}
	store := filepath.Join(repo, ".git", "mugicrew", "backup-relay", "store")
	if w.preClone {
		if err := os.MkdirAll(store, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(repo, ".git", "mugicrew", "backup-relay", "clone", ".dolt"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	origSQL, origDolt, origLog, origShallow := backup.SQL, backup.Dolt, slog.Default(), backup.LiveShallow
	t.Cleanup(func() {
		backup.SQL, backup.Dolt, backup.LiveShallow = origSQL, origDolt, origShallow
		slog.SetDefault(origLog)
	})
	backup.LiveShallow = func(string) bool { return w.liveShallow }
	origCheck := backup.CheckLocation
	t.Cleanup(func() { backup.CheckLocation = origCheck })
	backup.CheckLocation = func(string) (location.Verdict, error) {
		if w.verdict != nil {
			return *w.verdict, nil
		}
		return location.Verdict{Kind: location.Owned}, nil
	}
	backup.Dolt = func(dir string, env []string, args ...string) (string, error) {
		line := strings.Join(args, " ")
		w.dolt = append(w.dolt, doltCall{dir, line, env})
		if args[0] == "clone" {
			os.MkdirAll(filepath.Join(dir, args[len(args)-1], ".dolt", "noms"), 0o755)
		}
		for k, err := range w.doltFail {
			if strings.HasPrefix(line, k) {
				return "", err
			}
		}
		if strings.HasPrefix(line, "sql -r csv -q select dolt_hashof_db(") {
			if w.destEmpty {
				return "root,head,parents\n" + backup.EmptyRootHash + "," + emptyHead + ",\"\"\n", nil
			}
			return "root,head,parents\nsomeroot,somehead,parenthash\n", nil
		}
		return w.doltOut[line], nil
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(&w.events, nil)))
	backup.SQL = func(_, q string) (string, error) {
		w.calls = append(w.calls, q)
		switch {
		case strings.Contains(q, "count(*) from dolt_log('main')"):
			return "count(*)\n3\n", nil
		case strings.Contains(q, "'backup_relay'") && strings.Contains(q, "dolt_remotes"):
			if w.noRelayRemote {
				return "url\n", nil
			}
			if w.relayURL != "" {
				return "url\n" + w.relayURL + "\n", nil
			}
			return "url\nfile://" + store + "\n", nil
		case strings.Contains(q, "dolt_remote_branches"):
			return "count(*)\n1\n", nil
		case w.noSync && strings.Contains(q, "dolt_remotes") && strings.Contains(q, "'"+backup.SyncRemoteName+"'"):
			return "url\n", nil
		case strings.Contains(q, "dolt_remotes"):
			if w.remoteErr != nil {
				return "", w.remoteErr
			}
			if w.remote == "" {
				return "url\n", nil
			}
			return "url\n" + w.remote + "\n", nil
		case strings.Contains(q, "dolt_log"):
			if w.unpushedErr != nil {
				return "", w.unpushedErr
			}
			return "count(*),min(date)\n" + w.unpushed + "\n", nil
		}
		if strings.Contains(q, "DOLT_PUSH") {
			return "", w.pushErr
		}
		if strings.Contains(q, "DOLT_FETCH") {
			return "", w.fetchErr
		}
		return "", nil
	}
	var out, errb bytes.Buffer
	rc := runBackup(append([]string{"push"}, w.args...), &out, &errb)
	return rc, out.String() + errb.String(), w.events.String()
}

func TestBackupPushVerb(t *testing.T) {
	cases := []struct {
		name      string
		w         backupWorld
		hold      bool
		env       map[string]string
		rc        int
		msg       string // substring of output
		event     string // "" for none
		wantPush  bool
		wantInCmd string // substring of the destination push's dolt line
	}{
		{name: "held lock", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00"}, hold: true, rc: 0, msg: "another push"},
		{name: "no remote", w: backupWorld{}, rc: 1, msg: "install.md's Backup section"},
		{name: "nothing unpushed", w: backupWorld{remote: "file:///x", unpushed: "0,"}, rc: 0},
		{name: "success", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00"}, rc: 0, event: "backup.pushed", wantPush: true},
		{name: "success as user", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00"}, env: map[string]string{"DOLT_REMOTE_USER": "bob"}, rc: 0, event: "backup.pushed", wantPush: true, wantInCmd: "--user bob"},
		{name: "file user beats env user", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", envFile: "DOLT_REMOTE_USER=alice\n"}, env: map[string]string{"DOLT_REMOTE_USER": "bob"}, rc: 0, event: "backup.pushed", wantPush: true, wantInCmd: "--user alice"},
		{name: "unparseable file", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", envFile: "A=1\nhunter2 oops\n"}, rc: 1, msg: "backup.env line 2", event: "backup.failed"},
		{name: "file password scrubbed", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", envFile: "DOLT_REMOTE_PASSWORD='hunter2'\n", doltFail: map[string]error{"push --user": errors.New("denied with hunter2"), "push backup": errors.New("denied with hunter2")}}, rc: 1, msg: "denied with ***", event: "backup.failed", wantPush: true},
		{name: "broken file but nothing unpushed", w: backupWorld{remote: "file:///x", unpushed: "0,", envFile: "bad line\n"}, rc: 0},
		{name: "broken file but no remote", w: backupWorld{envFile: "bad line\n"}, rc: 1, msg: "install.md's Backup section"},
		{name: "broken file but held", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", envFile: "bad line\n"}, hold: true, rc: 0, msg: "another push"},
		{name: "remote unreadable", w: backupWorld{remoteErr: errors.New("no server")}, rc: 1, msg: "no server", event: "backup.failed"},
		{name: "unpushed unreadable", w: backupWorld{remote: "file:///x", unpushedErr: errors.New("unknown ref")}, rc: 1, msg: "unknown ref", event: "backup.failed"},
		{name: "failure", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", doltFail: map[string]error{"push backup": errors.New("permission denied for https://bob:hunter2@host/db")}}, rc: 1, msg: "permission denied", event: "backup.failed", wantPush: true},
		{name: "server push to relay fails", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", pushErr: errors.New("store gone")}, rc: 1, msg: "store gone", event: "backup.failed"},
		{name: "clone build fails", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", doltFail: map[string]error{"clone": errors.New("no clone")}}, rc: 1, msg: "no clone", event: "backup.failed"},
		{name: "mark push fails", w: backupWorld{remote: "file:///x", unpushed: "2,2026-10-28 01:00:00", doltFail: map[string]error{"push origin": errors.New("mark denied")}}, rc: 1, msg: "mark denied", event: "backup.failed", wantPush: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rc, out, events := c.w.run(t, c.hold, c.env)
			if rc != c.rc {
				t.Errorf("rc = %d, want %d (%s)", rc, c.rc, out)
			}
			if !strings.Contains(out, c.msg) {
				t.Errorf("output %q lacks %q", out, c.msg)
			}
			if c.event == "" && events != "" {
				t.Errorf("unexpected event: %s", events)
			}
			if c.event != "" && !strings.Contains(events, `"msg":"`+c.event+`"`) {
				t.Errorf("events %q lack %s", events, c.event)
			}
			if c.event != "" && !strings.Contains(events, `"trigger":"cli"`) {
				t.Errorf("events %q lack the cli trigger", events)
			}
			pushed := false
			for _, d := range c.w.dolt {
				if strings.HasPrefix(d.args, "push ") && strings.HasSuffix(d.args, " backup main") {
					pushed = true
					if !strings.Contains(d.args, c.wantInCmd) {
						t.Errorf("push %q lacks %q", d.args, c.wantInCmd)
					}
				}
			}
			if pushed != c.wantPush {
				t.Errorf("pushed = %v, want %v", pushed, c.wantPush)
			}
			for _, q := range c.w.calls {
				if strings.Contains(q, "DOLT_PUSH") && q != "CALL DOLT_PUSH('backup_relay', 'main')" {
					t.Errorf("the server was asked to push %q", q)
				}
			}
			if strings.Contains(out+events, "hunter2") {
				t.Errorf("a credential leaked: %s %s", out, events)
			}
		})
	}
}

const oldestRead = "sql -r csv -q select min(date) from dolt_log('main')"
const wholeRead = "sql -r csv -q select count(*) from dolt_log('main', '--parents') where parents = ''"

// relayRun runs the verb for a graph with unpushed commits and returns the world.
func relayRun(t *testing.T, w backupWorld, env map[string]string) (*backupWorld, int, string) {
	t.Helper()
	if w.liveShallow && w.doltOut == nil {
		w.doltOut = map[string]string{}
	}
	if w.liveShallow && w.doltOut[oldestRead] == "" {
		w.doltOut[oldestRead] = "min(date)\n2026-11-01 00:00:00\n"
	}
	orig := backup.LiveBoundary
	backup.LiveBoundary = func(string) ([]string, error) { return nil, nil } // the stubbed server has no dolt_log to read
	t.Cleanup(func() { backup.LiveBoundary = orig })
	if w.liveShallow && w.doltOut[wholeRead] == "" { // a --seed-from clone is a whole copy unless a test says otherwise
		w.doltOut[wholeRead] = "count(*)\n1\n"
	}
	w.remote, w.unpushed = "https://bob@host/db", "2,2026-10-28 01:00:00"
	rc, out, _ := w.run(t, false, env)
	return &w, rc, out
}

func lines(w *backupWorld) []string {
	var l []string
	for _, d := range w.dolt {
		l = append(l, d.args)
	}
	return l
}

func TestBackupPushSequenceAndPasswordScope(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{envFile: "DOLT_REMOTE_USER=bob\nDOLT_REMOTE_PASSWORD=hunter2\n"}, map[string]string{"DOLT_REMOTE_PASSWORD": "stale"})
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	want := []string{
		"clone",
		"remote remove backup",
		"remote add backup https://bob@host/db",
		"pull origin main",
		"push --user bob backup main",
		"push origin main:pushed",
	}
	got := lines(w)
	if len(got) != len(want) {
		t.Fatalf("dolt lines %q, want %q", got, want)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("step %d = %q, want %q", i, got[i], want[i])
		}
	}
	for _, d := range w.dolt {
		pw := strings.Join(d.env, " ")
		if strings.HasSuffix(d.args, " backup main") {
			if pw != "DOLT_REMOTE_PASSWORD=hunter2" {
				t.Errorf("destination push env = %q", pw)
			}
		} else if pw != "" {
			t.Errorf("%q got env %q", d.args, pw)
		}
		if strings.Contains(d.args, "hunter2") || strings.Contains(d.args, "stale") {
			t.Errorf("password in args: %q", d.args)
		}
		if !strings.Contains(d.dir, "backup-relay") {
			t.Errorf("%q ran in %s", d.args, d.dir)
		}
	}
	// server: remote check, push to relay, unpushed reads, fetch last.
	var sqlSeq []string
	for _, q := range w.calls {
		if strings.Contains(q, "DOLT_") {
			sqlSeq = append(sqlSeq, q)
		}
		if strings.Contains(q, "hunter2") {
			t.Errorf("password in SQL: %s", q)
		}
	}
	if len(sqlSeq) != 2 || sqlSeq[0] != "CALL DOLT_PUSH('backup_relay', 'main')" || sqlSeq[1] != "CALL DOLT_FETCH('backup_relay')" {
		t.Errorf("server statements %q", sqlSeq)
	}
}

func TestBackupPushNoUserNoPassword(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{}, map[string]string{"DOLT_REMOTE_PASSWORD": ""})
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	for _, d := range w.dolt {
		if strings.Contains(d.args, "--user") || len(d.env) != 0 {
			t.Errorf("%q env %v", d.args, d.env)
		}
	}
}

func TestBackupPushFailedDestinationLeavesMarkAndFetch(t *testing.T) {
	w, rc, _ := relayRun(t, backupWorld{doltFail: map[string]error{"push backup": errors.New("rejected")}}, nil)
	if rc != 1 {
		t.Fatalf("rc %d", rc)
	}
	for _, l := range lines(w) {
		if strings.HasPrefix(l, "push origin") {
			t.Errorf("mark pushed after a failed destination push")
		}
	}
	for _, q := range w.calls {
		if strings.Contains(q, "DOLT_FETCH") {
			t.Errorf("fetched after a failed destination push")
		}
	}
}

func TestBackupPushFetchFailure(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{fetchErr: errors.New("fetch broke")}, nil)
	if rc != 1 || !strings.Contains(out, "fetch broke") || !strings.Contains(w.events.String(), "backup.failed") {
		t.Errorf("rc %d out %s events %s", rc, out, w.events.String())
	}
}

func TestBackupRelayRepair(t *testing.T) {
	// existing clone that pulls: reused, no clone
	w, rc, _ := relayRun(t, backupWorld{preClone: true}, nil)
	if rc != 0 || strings.Contains(strings.Join(lines(w), "|"), "clone") {
		t.Errorf("healthy clone: rc %d %q", rc, lines(w))
	}
	// a clone that cannot pull is rebuilt
	w, rc, _ = relayRun(t, backupWorld{preClone: true, doltFail: map[string]error{"pull": errors.New("diverged")}}, nil)
	if rc != 1 {
		t.Errorf("a clone that never pulls must fail the push, rc %d", rc)
	}
	if !strings.Contains(strings.Join(lines(w), "|"), "clone") {
		t.Errorf("broken clone not rebuilt: %q", lines(w))
	}
	// a backup_relay remote at another URL is repointed
	w, rc, _ = relayRun(t, backupWorld{relayURL: "file:///elsewhere"}, nil)
	var sawRemove, sawAdd bool
	for _, q := range w.calls {
		sawRemove = sawRemove || strings.Contains(q, "DOLT_REMOTE('remove', 'backup_relay')")
		sawAdd = sawAdd || strings.Contains(q, "DOLT_REMOTE('add', 'backup_relay', 'file://")
	}
	if rc != 0 || !sawRemove || !sawAdd {
		t.Errorf("repoint: rc %d remove %v add %v", rc, sawRemove, sawAdd)
	}
	// a missing remote is added
	w, rc, _ = relayRun(t, backupWorld{noRelayRemote: true}, nil)
	sawAdd = false
	for _, q := range w.calls {
		sawAdd = sawAdd || strings.Contains(q, "DOLT_REMOTE('add', 'backup_relay'")
	}
	if rc != 0 || !sawAdd {
		t.Errorf("missing remote: rc %d add %v", rc, sawAdd)
	}
}

func TestBackupUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := runBackup([]string{"pull"}, &out, &errb); rc != 1 || !strings.Contains(errb.String(), "usage") {
		t.Errorf("rc %d: %s", rc, errb.String())
	}
}

func TestBackupPushForceScopedToDestination(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force"}}, nil)
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	n := 0
	for _, d := range w.dolt {
		if strings.Contains(d.args, "--force") {
			n++
			if !strings.HasPrefix(d.args, "push --force") || !strings.HasSuffix(d.args, " backup main") {
				t.Errorf("--force on %q", d.args)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d commands carry --force", n)
	}
	var sawMark bool
	for _, l := range lines(w) {
		sawMark = sawMark || strings.HasPrefix(l, "push origin main:pushed")
	}
	if !sawMark {
		t.Error("mark not written after a forced push")
	}
	for _, q := range w.calls {
		if strings.Contains(strings.ToLower(q), "force") {
			t.Errorf("server statement forced: %s", q)
		}
	}
}

func TestBackupPushWithoutForceNeverForces(t *testing.T) {
	w, rc, _ := relayRun(t, backupWorld{}, nil)
	if rc != 0 {
		t.Fatalf("rc %d", rc)
	}
	for _, d := range w.dolt {
		if strings.Contains(d.args, "force") {
			t.Errorf("forced: %q", d.args)
		}
	}
}

func TestBackupForceWithNothingUnpushedStillPushes(t *testing.T) {
	for _, force := range []bool{false, true} {
		w := backupWorld{remote: "https://bob@host/db", unpushed: "0,"}
		if force {
			w.args = []string{"--force"}
		}
		_, out, _ := w.run(t, false, nil)
		pushed := false
		for _, d := range w.dolt {
			pushed = pushed || strings.HasPrefix(d.args, "push ") && strings.HasSuffix(d.args, " backup main")
		}
		if pushed != force {
			t.Errorf("force=%v pushed=%v: %s", force, pushed, out)
		}
	}
}

func TestBackupLoopPathCannotForce(t *testing.T) {
	var _ func(string, string) (backup.Outcome, error) = backup.Sync // the loop's job type: no force parameter
}

func TestBackupUsageNamesForce(t *testing.T) {
	for _, argv := range [][]string{{}, {"push", "-f"}, {"push", "--force", "x"}} {
		var out, errb bytes.Buffer
		if rc := runBackup(argv, &out, &errb); rc != 1 || !strings.Contains(errb.String(), "--force") {
			t.Errorf("%v: rc %d: %s", argv, rc, errb.String())
		}
	}
}

func TestBackupForceRefusesDestinationWhoseMainHoldsMore(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, doltOut: map[string]string{
		"branch -r": "  remotes/backup/main\n  remotes/origin/main\n"}}, nil)
	if rc != 1 || !strings.Contains(out, "empty starting commit") || !strings.Contains(out, "tamper evidence") {
		t.Errorf("rc %d: %s", rc, out)
	}
	for _, l := range lines(w) {
		if strings.HasPrefix(l, "push ") {
			t.Errorf("pushed after refusal: %q", l)
		}
	}
	if !strings.Contains(w.events.String(), `"msg":"backup.failed"`) || strings.Contains(w.events.String(), "backup.pushed") {
		t.Errorf("events: %s", w.events.String())
	}
}

func TestBackupForceSeedsDestinationWithoutMain(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, doltOut: map[string]string{
		"branch -r": "  remotes/origin/main\n  remotes/backup/other\n"}}, nil)
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	var forced bool
	for _, l := range lines(w) {
		forced = forced || strings.HasPrefix(l, "push --force")
	}
	if !forced {
		t.Error("seed not pushed")
	}
	if strings.Contains(out, emptyHead) || strings.Contains(out, "empty starting commit") {
		t.Errorf("a hash line printed though nothing was overwritten: %s", out)
	}
}

func TestBackupForceSeedsOverEmptyStartingCommitAndPrintsItsHash(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, destEmpty: true, doltOut: map[string]string{
		"branch -r": "  remotes/backup/main\n  remotes/origin/main\n"}}, nil)
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	var forced bool
	for _, l := range lines(w) {
		forced = forced || strings.HasPrefix(l, "push --force")
	}
	if !forced {
		t.Error("seed not pushed")
	}
	if strings.Count(out, emptyHead) != 1 || strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Errorf("want one stdout line naming %s: %q", emptyHead, out)
	}
}

func TestBackupFailedSeedPrintsNoHash(t *testing.T) {
	_, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, destEmpty: true,
		doltOut:  map[string]string{"branch -r": "  remotes/backup/main\n"},
		doltFail: map[string]error{"push --force": errors.New("denied")}}, nil)
	if rc != 1 || strings.Contains(out, emptyHead) {
		t.Errorf("rc %d: %s", rc, out)
	}
}

func TestBackupPushSeedsRelayFromShallowLiveStore(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{liveShallow: true, doltOut: map[string]string{
		"sql -r csv -q select min(date) from dolt_log('main')": "min(date)\n2026-11-01 00:00:00\n"}}, nil)
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	var cloned, gced bool
	for _, l := range lines(w) {
		cloned = cloned || strings.HasPrefix(l, "clone --depth 3 ")
		gced = gced || l == "gc"
	}
	if !cloned || !gced {
		t.Errorf("seed not run (clone %v, gc %v): %v", cloned, gced, lines(w))
	}
}

func TestRefusedBackupPushTouchesNothing(t *testing.T) {
	for _, force := range []bool{false, true} {
		w := backupWorld{
			remote: "file:///x", unpushed: "2,2026-10-28 01:00:00",
			verdict: &location.Verdict{Kind: location.Moved, RecordedPath: "/orig/db", CurrentPath: "/copy/db"},
		}
		if force {
			w.args = []string{"--force"}
		}
		rc, out, events := w.run(t, false, nil)
		if rc != 1 || !strings.Contains(out, "moved from /orig/db") || !strings.Contains(out, "run `mugicrew remotes own` to push from here") {
			t.Errorf("force=%v: rc %d out %q", force, rc, out)
		}
		if len(w.dolt) != 0 {
			t.Errorf("force=%v: dolt CLI reached: %v", force, w.dolt)
		}
		for _, q := range w.calls {
			if strings.Contains(q, "DOLT_PUSH") || strings.Contains(q, "backup_relay") || strings.Contains(q, "dolt_log") {
				t.Errorf("force=%v: refused push reached %q", force, q)
			}
		}
		if !strings.Contains(events, `"msg":"backup.refused"`) || !strings.Contains(events, `"level":"WARN"`) ||
			!strings.Contains(events, `"recorded":"/orig/db"`) || !strings.Contains(events, `"current":"/copy/db"`) ||
			strings.Contains(events, "backup.failed") || strings.Contains(events, "backup.pushed") {
			t.Errorf("force=%v: events %s", force, events)
		}
	}
}

func TestNoRemoteAnswersBeforeTheRecordIsRead(t *testing.T) {
	w := backupWorld{verdict: &location.Verdict{Kind: location.Unowned}}
	rc, out, _ := w.run(t, false, nil)
	for _, q := range w.calls {
		if strings.Contains(q, "backup_relay") {
			t.Errorf("no-remote graph reached the relay: %q", q)
		}
	}
	if rc != 1 || !strings.Contains(out, "install.md's Backup section") || strings.Contains(out, "refused") {
		t.Errorf("rc %d out %q", rc, out)
	}
}

// relayForced counts the server's pushes to the relay that carry --force.
func relayForced(w *backupWorld) (forced, plain int) {
	for _, q := range w.calls {
		if !strings.Contains(q, "DOLT_PUSH") {
			continue
		}
		if strings.Contains(q, "--force") {
			forced++
		} else {
			plain++
		}
	}
	return
}

func wholeSyncClones(w *backupWorld) (n int) {
	for _, l := range lines(w) {
		if strings.HasPrefix(l, "clone ") && !strings.Contains(l, "--depth") && strings.Contains(l, "https://bob@host/db") {
			n++
		}
	}
	return
}

// Only the first relay push after a sync-database seed is forced: a seed from the destination, a
// whole live store, a run without --force and the loop's Sync never force it.
func TestBackupRelayPushForcedOnlyAfterASyncDatabaseSeed(t *testing.T) {
	for _, tc := range []struct {
		name       string
		w          backupWorld
		forced     int
		syncClones int
		refused    bool
	}{
		{"force over the empty starting commit", backupWorld{args: []string{"--force"}, liveShallow: true, destEmpty: true}, 1, 1, false},
		{"force over no Dolt data", backupWorld{args: []string{"--force"}, liveShallow: true,
			doltFail: map[string]error{"clone --depth": errors.New("contains no Dolt data")}}, 1, 1, false},
		{"force over a destination holding history", backupWorld{args: []string{"--force"}, liveShallow: true,
			doltOut: map[string]string{"branch -r": "  remotes/backup/main\n"}}, 0, 0, true},
		{"force on a whole live store", backupWorld{args: []string{"--force"}}, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, rc, out := relayRun(t, tc.w, nil)
			if (rc != 0) != tc.refused {
				t.Fatalf("rc %d: %s %v", rc, out, w.calls)
			}
			forced, plain := relayForced(w)
			if forced != tc.forced || forced+plain != 1 {
				t.Errorf("relay pushes: %d forced, %d plain; want %d forced of 1: %v", forced, plain, tc.forced, w.calls)
			}
			if got := wholeSyncClones(w); got != tc.syncClones {
				t.Errorf("%d whole clones, want %d: %v", got, tc.syncClones, lines(w))
			}
		})
	}
}

func TestBackupPushWithoutForceNeverSeedsFromTheSyncDatabase(t *testing.T) {
	w, rc, _ := relayRun(t, backupWorld{liveShallow: true, destEmpty: true}, nil)
	if forced, _ := relayForced(w); rc == 0 || forced != 0 || wholeSyncClones(w) != 0 {
		t.Errorf("rc %d, %d forced, %d whole clones", rc, forced, wholeSyncClones(w))
	}
}

func TestBackupLoopPathNeverForcesTheRelayPush(t *testing.T) {
	w := backupWorld{remote: "https://bob@host/db", unpushed: "2,2026-10-28 01:00:00", liveShallow: true, destEmpty: true}
	for _, run := range []func(string) error{
		func(d string) error { _, err := backup.Sync(d, "loop"); return err },
		func(d string) error {
			lock, err := backup.TakeLock()
			if err != nil {
				return err
			}
			defer lock.Close()
			_, err = backup.SyncHolding(lock, d, "bounding")
			return err
		},
	} {
		w.args = nil
		w.run(t, false, nil) // sets up the stubs; the verb's own run fails on the empty starting commit
		w.calls, w.dolt = nil, nil
		if err := run(os.Getenv("BEADS_DIR")); err == nil {
			t.Error("a loop push seeded over the empty starting commit")
		}
		if forced, _ := relayForced(&w); forced != 0 || wholeSyncClones(&w) != 0 {
			t.Errorf("%d forced relay pushes, %d whole clones", forced, wholeSyncClones(&w))
		}
	}
}

// The sync-database clone carries the backup.env password in that child's environment only,
// and a refusal's error is scrubbed of it.
func TestBackupSyncDatabaseCloneKeepsItsPasswordInTheChildEnvironment(t *testing.T) {
	_, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, liveShallow: true, destEmpty: true,
		envFile:  "DOLT_REMOTE_USER=bob\nDOLT_REMOTE_PASSWORD=hunter2\n",
		doltFail: map[string]error{"clone --user bob https://": errors.New("denied with hunter2")}}, nil)
	if rc != 1 || strings.Contains(out, "hunter2") || !strings.Contains(out, "denied with ***") {
		t.Errorf("rc %d: %s", rc, out)
	}
}

func TestBackupSyncDatabaseCloneUsesTheBackupUser(t *testing.T) {
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force"}, liveShallow: true, destEmpty: true,
		envFile: "DOLT_REMOTE_USER=bob\nDOLT_REMOTE_PASSWORD=hunter2\n"}, nil)
	if rc != 0 {
		t.Fatalf("rc %d: %s", rc, out)
	}
	found := false
	for _, d := range w.dolt {
		if strings.HasPrefix(d.args, "clone --user bob ") && !strings.Contains(d.args, "--depth") {
			found = true
			if !strings.Contains(strings.Join(d.env, "\n"), "hunter2") || strings.Contains(d.args, "hunter2") {
				t.Errorf("password not confined to the child's environment: %q %v", d.args, d.env)
			}
		}
	}
	if !found {
		t.Errorf("no whole sync clone as bob: %v", lines(w))
	}
}

func seedFromClones(w *backupWorld, src string) (n int) {
	for _, l := range lines(w) {
		if strings.HasPrefix(l, "clone ") && !strings.Contains(l, "--depth") && strings.Contains(l, src) {
			n++
		}
	}
	return
}

func TestBackupSeedFromNeedsForceAndRunsNothing(t *testing.T) {
	for _, argv := range [][]string{
		{"push", "--seed-from", "file:///src"},
		{"push", "--seed-from"},
		{"push", "--force", "--seed-from"},
		{"push", "--force", "--seed-from", ""},
		{"push", "--force", "--seed-from", "a", "--seed-from", "b"},
		{"push", "--force", "--force"},
		{"push", "--force", "--seed-from", "a", "x"},
	} {
		w := backupWorld{args: argv[1:], remote: "https://bob@host/db"}
		rc, out, _ := w.run(t, false, nil)
		if rc != 1 || !strings.Contains(out, "usage: mugicrew backup push [--force [--seed-from <url>]]") || len(w.calls) != 0 || len(w.dolt) != 0 {
			t.Errorf("%v: rc %d out %q calls %v %v", argv, rc, out, w.calls, lines(&w))
		}
		if argv[1] == "--seed-from" && len(argv) == 3 && !strings.Contains(out, "--seed-from needs --force") {
			t.Errorf("%v: usage does not say --force is needed: %q", argv, out)
		}
	}
}

func TestBackupSeedFromParsesInEitherOrder(t *testing.T) {
	for _, args := range [][]string{
		{"--force", "--seed-from", "https://alice:pw@host/old"},
		{"--seed-from", "https://alice:pw@host/old", "--force"},
	} {
		w, rc, out := relayRun(t, backupWorld{args: args, liveShallow: true, noSync: true, destEmpty: true}, nil)
		if rc != 0 {
			t.Fatalf("%v: rc %d: %s", args, rc, out)
		}
		want := "backup: seeded from https://***@host/old\n"
		if out != want {
			t.Errorf("%v: printed %q, want %q", args, out, want)
		}
		if strings.Contains(out, "pw") || strings.Contains(out, "alice") {
			t.Errorf("credential printed: %q", out)
		}
		if forced, plain := relayForced(w); forced != 1 || plain != 0 {
			t.Errorf("relay pushes: %d forced, %d plain", forced, plain)
		}
	}
}

func TestBackupSeedFromWithNoDestinationDataPrintsTheSourceOnly(t *testing.T) {
	_, rc, out := relayRun(t, backupWorld{args: []string{"--force", "--seed-from", "file:///old"}, liveShallow: true, noSync: true,
		doltFail: map[string]error{"clone --depth": errors.New("contains no Dolt data")}}, nil)
	if rc != 0 || out != "backup: seeded from file:///old\n" {
		t.Errorf("rc %d out %q", rc, out)
	}
}

// The source clone and the destination's Dolt children carry the password; the server's relay
// push never does, and the password is scrubbed from a clone error.
func TestBackupSeedFromPasswordReachesOnlyDoltChildren(t *testing.T) {
	env := "DOLT_REMOTE_USER=bob\nDOLT_REMOTE_PASSWORD=hunter2\n"
	w, rc, out := relayRun(t, backupWorld{args: []string{"--force", "--seed-from", "https://bob:hunter2@host/old"},
		liveShallow: true, noSync: true, destEmpty: true, envFile: env}, nil)
	if rc != 0 || strings.Contains(out, "hunter2") {
		t.Fatalf("rc %d: %s", rc, out)
	}
	if seedFromClones(w, "https://bob:hunter2@host/old") != 1 {
		t.Errorf("want one whole clone of the source: %v", lines(w))
	}
	for _, d := range w.dolt {
		if strings.Contains(d.args, "hunter2") && !strings.HasPrefix(d.args, "clone ") {
			t.Errorf("password in args %q", d.args)
		}
	}
	for _, q := range w.calls {
		if strings.Contains(q, "hunter2") {
			t.Errorf("password reached the server: %q", q)
		}
	}
	_, rc, out = relayRun(t, backupWorld{args: []string{"--force", "--seed-from", "https://host/old"}, liveShallow: true, noSync: true, destEmpty: true,
		envFile: env, doltFail: map[string]error{"clone --user bob https://host/old": errors.New("denied with hunter2 at https://bob:hunter2@host/old")}}, nil)
	if rc != 1 || strings.Contains(out, "hunter2") || !strings.Contains(out, "seed the relay store from https://host/old") || strings.Contains(out, "bob:") {
		t.Errorf("rc %d: %s", rc, out)
	}
}

// Sync, SyncHolding and the loop have no way to name a source.
func TestBackupSyncPathsCannotSeedFromASource(t *testing.T) {
	var _ func(string, string) (backup.Outcome, error) = backup.Sync
	var _ func(*os.File, string, string) (backup.Outcome, error) = backup.SyncHolding
}
