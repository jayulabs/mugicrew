package graphsync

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
	bdpkg "jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/location"
)

// device is one scratch Device: a dolt sql-server, a bd graph on it and its own
// relay directory.
type device struct {
	t         *testing.T
	name      string
	dir       string // the repo dir bd runs in
	beadsDir  string
	port      int
	mugicrew  string
	remoteURL string
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	out, err := runErr(dir, env, name, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// runErr is run without the test: safe off the test goroutine.
func runErr(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s %v: %v\n%s", name, args, err, out.String())
	}
	return out.String(), nil
}

func startServer(t *testing.T, dataDir string, port int) {
	t.Helper()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dataDir, nil, "dolt", "init", "--name", "t", "--email", "t@t")
	cmd := exec.Command("dolt", "sql-server", "-H", "127.0.0.1", "-P", fmt.Sprint(port))
	cmd.Dir = dataDir
	reap.Reap(t, dataDir)
	reap.DieWithParent(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("dolt sql-server did not come up")
}

// env is the environment that points bd at this Device's graph as its actor.
func (d *device) env() []string {
	return []string{"BEADS_DIR=" + d.beadsDir, "BEADS_ACTOR=me@" + d.name}
}

func (d *device) bd(args ...string) string {
	return run(d.t, d.dir, d.env(), "bd", args...)
}

func (d *device) sql(q string) string {
	out, err := backup.SQL(d.beadsDir, q)
	if err != nil {
		d.t.Fatalf("%s sql %q: %v", d.name, q, err)
	}
	return out
}

// sync runs one cycle as this Device, its relay under its own directory.
func (d *device) sync(trigger string) (Outcome, Result, error) {
	commonDir = func() (string, error) { return filepath.Dir(d.mugicrew), nil }
	actor = func() (string, bool) { return "me@" + d.name, false }
	// Sync's own bd execs (recompute-blocked) run against this Device's graph.
	t := d.t
	t.Setenv("BEADS_DIR", d.beadsDir)
	defer bdpkg.PinGraph(d.beadsDir)()
	return Sync(d.beadsDir, trigger)
}

func (d *device) titles() string {
	rows, err := backup.Query(d.beadsDir, "select title from issues order by title")
	if err != nil {
		d.t.Fatal(err)
	}
	var ts []string
	for _, r := range rows {
		ts = append(ts, r[0])
	}
	return strings.Join(ts, ",")
}

func newDevice(t *testing.T, root, name string) *device {
	d := &device{t: t, name: name, dir: filepath.Join(root, name), port: freePort(t)}
	d.beadsDir = filepath.Join(d.dir, ".beads")
	d.mugicrew = filepath.Join(d.dir, "git", "mugicrew")
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, d.dir, nil, "git", "init", "-q", ".")
	run(t, d.dir, nil, "git", "config", "beads.role", "maintainer")
	return d
}

func (d *device) pointAtServer() {
	if err := os.WriteFile(filepath.Join(d.beadsDir, "dolt-server.port"), []byte(fmt.Sprint(d.port)+"\n"), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

// twoDevices is two scratch Devices cloned from one seeded file:// remote, each on its
// own server with its own relay, both at the seed (one bead, root).
func twoDevices(t *testing.T) (a, b *device) {
	bdtest.RealBd(t)
	origCommon, origActor, origOwn := commonDir, actor, checkLocation
	t.Cleanup(func() { commonDir, actor, checkLocation = origCommon, origActor, origOwn })
	// The scratch servers live outside each graph's .beads, so there is no database dir
	// to hold a location record; the refusal's own real test brings the real Check back.
	checkLocation = func(string) (location.Verdict, error) { return location.Verdict{Kind: location.Owned}, nil }
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("no dolt on PATH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, k := range []string{"DOLT_REMOTE_PASSWORD", "DOLT_REMOTE_USER", "BEADS_DB", "BEADS_DOLT_SERVER_PORT", "BEADS_DOLT_SERVER_HOST"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	run(t, home, nil, "git", "config", "--global", "user.name", "t")
	run(t, home, nil, "git", "config", "--global", "user.email", "t@t")
	run(t, home, nil, "dolt", "config", "--global", "--add", "user.name", "t")
	run(t, home, nil, "dolt", "config", "--global", "--add", "user.email", "t@t")
	root := t.TempDir()
	reap.Reap(t, root)
	remote := filepath.Join(root, "remote")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	remoteURL := "file://" + remote

	a = newDevice(t, root, "devA")
	startServer(t, filepath.Join(root, "srvA"), a.port)
	run(t, a.dir, []string{"BEADS_DIR=" + a.beadsDir, "BEADS_ACTOR=me@devA"}, "bd", "init", "--server", "--server-port", fmt.Sprint(a.port),
		"--prefix", "rt", "--non-interactive", "-q", "--skip-agents", "--skip-hooks")
	// bd resolved a graph at a.beadsDir with the scratch prefix before anything is written.
	if got := lastLine(a.bd("config", "get", "issue_prefix")); got != "rt" {
		t.Fatalf("issue_prefix %q: refusing to write", got)
	}
	a.pointAtServer()
	a.bd("create", "root", "--type", "epic", "-q")
	a.sql("CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'seed')")
	a.sql("CALL DOLT_REMOTE('add', 'sync', '" + remoteURL + "'); CALL DOLT_PUSH('sync', 'main')") // the seed

	b = newDevice(t, root, "devB")
	startServer(t, filepath.Join(root, "srvB"), b.port)
	db := filepath.Join(root, "srvB")
	run(t, db, nil, "dolt", "sql", "-q", "CALL DOLT_CLONE('"+remoteURL+"', 'rt')")
	// B's graph: A's .beads (config, metadata) minus A's server data, on B's server.
	run(t, root, nil, "cp", "-r", a.beadsDir, b.beadsDir)
	os.RemoveAll(filepath.Join(b.beadsDir, "dolt"))
	b.pointAtServer()
	meta, _ := os.ReadFile(filepath.Join(b.beadsDir, "metadata.json"))
	os.WriteFile(filepath.Join(b.beadsDir, "metadata.json"),
		[]byte(strings.ReplaceAll(string(meta), fmt.Sprint(a.port), fmt.Sprint(b.port))), 0o644)
	b.sql("CALL DOLT_REMOTE('add', 'sync', '" + remoteURL + "')")
	if got := lastLine(b.bd("config", "get", "issue_prefix")); got != "rt" {
		t.Fatalf("B issue_prefix %q: refusing to write", got)
	}

	return a, b
}

// Spec D1/D2/D4 against real Dolt: an inbound merge through remotes/sync_relay/remote,
// an outbound push, a clean two-way sync between two scratch clones, and the foreign
// keys present after a merging pull.
func TestRealTwoCloneSync(t *testing.T) {
	a, b := twoDevices(t)
	var relinks int
	realSQL := backup.SQL
	backup.SQL = func(b, q string) (string, error) {
		if strings.Contains(q, "ALTER TABLE") {
			relinks++
		}
		return realSQL(b, q)
	}
	t.Cleanup(func() { backup.SQL = realSQL })
	keysBefore, err := readKeys(a.beadsDir)
	if err != nil || len(keysBefore) == 0 {
		t.Fatalf("A's ignored-table keys: %v %v", keysBefore, err)
	}

	a.bd("create", "from-a", "--type", "task", "-q")
	b.bd("create", "from-b", "--type", "task", "-q")

	if out, res, err := a.sync(trigA); out != Synced || err != nil || res.Pushed == 0 {
		t.Fatalf("A first sync: %v %+v %v", out, res, err)
	}
	if out, res, err := b.sync(trigB); out != Synced || err != nil || res.Pulled == 0 || res.Pushed == 0 {
		t.Fatalf("B merging sync: %v %+v %v", out, res, err)
	}
	if out, res, err := a.sync(trigA); out != Synced || err != nil || res.Pulled == 0 {
		t.Fatalf("A pulls B's: %v %+v %v", out, res, err)
	}
	want := "from-a,from-b,root"
	if a.titles() != want || b.titles() != want {
		t.Errorf("both Devices hold both edits: A %q B %q", a.titles(), b.titles())
	}
	for _, d := range []*device{a, b} {
		keys, err := readKeys(d.beadsDir)
		if err != nil || len(keys) != len(keysBefore) {
			t.Errorf("%s keys after a merging pull: %d want %d (%v)", d.name, len(keys), len(keysBefore), err)
		}
	}
	if relinks < len(keysBefore) {
		t.Errorf("a merging pull drops bd's foreign keys and the relink re-adds them: %d re-added, %d expected at least", relinks, len(keysBefore))
	}
	// Converged: a further sync moves nothing either way.
	if out, res, err := b.sync(trigB); out != Synced || err != nil || res != (Result{}) {
		t.Errorf("quiet sync: %v %+v %v", out, res, err)
	}
}

const (
	trigA = "cli"
	trigB = "timer"
)

// lastLine is the last non-blank line of out: bd prints deprecation warnings first.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (d *device) id(title string) string {
	rows, err := backup.Query(d.beadsDir, "select id from issues where title = "+backup.Quote(title))
	if err != nil || len(rows) != 1 {
		d.t.Fatalf("%s: id of %q: %v %v", d.name, title, rows, err)
	}
	return rows[0][0]
}

func (d *device) scalar(q string) string {
	v, err := scalar(d.beadsDir, q)
	if err != nil {
		d.t.Fatalf("%s: %q: %v", d.name, q, err)
	}
	return v
}

// ADR 0454 §4, Spec D3 against real Dolt: a bead edited on both Devices rolls the merge
// back, is listed from the rolled-back merge, and leaves the Device clean and writable.
func TestRealEditConflictRollsBackAndLeavesTheDeviceWritable(t *testing.T) {
	a, b := twoDevices(t)
	root := a.id("root")
	a.bd("create", "other", "--type", "task", "-q")
	a.bd("update", root, "--title", "root-from-a")
	b.bd("update", root, "--title", "root-from-b")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	out, _, err := b.sync(trigB)
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("B: %v %v", out, err)
	}
	if got := b.scalar("select count(*) from dolt_conflicts"); got != "0" {
		t.Errorf("no conflict is left live: %s", got)
	}
	if got := b.scalar("select is_merging from dolt_merge_status"); got != "0" && got != "false" {
		t.Errorf("not merging: %s", got)
	}
	if got := b.scalar("select count(*) from dolt_status"); got != "0" {
		t.Errorf("clean working set: %s", got)
	}
	if got := b.scalar("select count(*) from dolt_log('main') where message like 'Merge%'"); got != "0" {
		t.Errorf("no merge commit: %s", got)
	}
	b.bd("create", "after-conflict", "--type", "task", "-q") // writable
	if !strings.Contains(b.titles(), "after-conflict") || !strings.Contains(b.titles(), "root-from-b") {
		t.Errorf("B keeps its own edits: %s", b.titles())
	}
}

// ADR 0454 §6 against real Dolt: the same dependency added on both Devices is settled by
// keeping ours, with no hold.
func TestRealIdenticalDependencySettlesWithoutAHold(t *testing.T) {
	a, b := twoDevices(t)
	a.bd("create", "x", "--type", "task", "-q")
	a.bd("create", "y", "--type", "task", "-q")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A seed: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B seed: %v %v", out, err)
	}
	x, y := a.id("x"), a.id("y")
	a.bd("dep", "add", x, y)
	b.bd("dep", "add", x, y)
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B settles without a hold: %v %v", out, err)
	}
	if got := b.scalar("select count(*) from dependencies where issue_id = " + backup.Quote(x)); got != "1" {
		t.Errorf("one dependency row: %s", got)
	}
	if got := b.scalar("select count(*) from dolt_conflicts"); got != "0" {
		t.Errorf("no conflict left: %s", got)
	}
}

// ADR 0454 against real Dolt: a --theirs resolve beside a concurrent writer merges,
// picks and commits in one transaction, leaves the Device synced with the hold lifted,
// and the other Device pulls the result.
func TestRealResolveTheirsBesideAConcurrentWriter(t *testing.T) {
	a, b := twoDevices(t)
	root := a.id("root")
	a.bd("update", root, "--title", "root-from-a")
	b.bd("update", root, "--title", "root-from-b")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Failed {
		t.Fatalf("B holds: %v %v", out, err)
	}
	l, err := List(b.beadsDir)
	if err != nil || len(l.Edits) != 1 || l.Edits[0].Bead != root {
		t.Fatalf("B lists the one edit: %+v %v", l, err)
	}
	var title Field
	for _, f := range l.Edits[0].Rows[0].Fields {
		if f.Name == "title" {
			title = f
		}
	}
	if title.Ours != "root-from-b" || title.Theirs != "root-from-a" || title.Base != "root" {
		t.Errorf("base, ours and theirs: %+v", title)
	}
	if got := b.scalar("select count(*) from dolt_status"); got != "0" {
		t.Errorf("listing leaves the working set clean: %s", got)
	}
	done := make(chan error, 1)
	go func() { // a live writer on B while the resolve runs
		var werr error
		for i := 0; i < 3 && werr == nil; i++ {
			_, werr = runErr(b.dir, b.env(), "bd", "create", fmt.Sprintf("live-%d", i), "--type", "task", "-q")
		}
		done <- werr
	}()
	out, _, err := Resolve(b.beadsDir, trigB, Picks{Theirs: []string{root}})
	if werr := <-done; werr != nil {
		t.Errorf("live writer: %v", werr)
	}
	if out != Synced || err != nil {
		t.Fatalf("resolve: %v %v", out, err)
	}
	if got := b.scalar("select title from issues where id = " + backup.Quote(root)); got != "root-from-a" {
		t.Errorf("theirs row kept: %s", got)
	}
	if got := b.scalar("select count(*) from dolt_conflicts"); got != "0" {
		t.Errorf("no conflict left: %s", got)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Errorf("the hold is lifted: %v %v", out, err)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A pulls: %v %v", out, err)
	}
	if got := a.scalar("select title from issues where id = " + backup.Quote(root)); got != "root-from-a" {
		t.Errorf("A converged: %s", got)
	}
	if !strings.Contains(a.titles(), "live-") {
		t.Errorf("the concurrent writer's beads reached A: %s", a.titles())
	}
}

// ADR 0453 against real Dolt: both Devices mint root.1, this Device renames its child
// and the child's own child with --rename, repairs what bd rename misses, and both
// Devices end synced with both children under their own ids.
func TestRealRenameRecoversACollisionOnTwoClones(t *testing.T) {
	a, b := twoDevices(t)
	t.Setenv("BEADS_ACTOR", "me@devB")
	origB := renameBranch
	renameBranch = func(string, string) error { return nil }
	t.Cleanup(func() { renameBranch = origB })
	root := a.id("root")
	a.bd("create", "a-child", "--type", "task", "--parent", root, "-q")
	b.bd("create", "b-child", "--type", "task", "--parent", root, "-q")
	b.bd("create", "b-grandchild", "--type", "task", "--parent", root+".1", "-q")
	if got := b.id("b-child"); got != root+".1" {
		t.Fatalf("b-child minted %s", got)
	}
	b.bd("create", "label-holder", "--type", "task", "-q")
	holder := b.id("label-holder")
	b.bd("label", "add", holder, "drafted-by:"+root+".1")
	b.bd("comments", "add", holder, "see "+root+".1, and "+root+".1.1 under it, not "+root+".10")
	b.bd("update", root+".1", "--notes", "mine is "+root+".1.")
	if got := b.scalar("select count(*) from events where issue_id = " + backup.Quote(root+".1")); got == "0" {
		t.Fatal("B's own child has events before the rename")
	}

	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	var se *Error
	if out, _, err := b.sync(trigB); out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("B holds on the collision: %v %v", out, err)
	}
	commonDir = func() (string, error) { return filepath.Dir(b.mugicrew), nil }
	actor = func() (string, bool) { return "me@devB", false }

	// A not-minted-twice id is refused before any write.
	if _, _, _, err := Rename(b.beadsDir, trigB, holder+".1"); err == nil {
		t.Error("an id not minted twice must be refused")
	}
	out, _, ren, err := Rename(b.beadsDir, trigB, root+".1")
	if out != Synced || err != nil || ren.New != root+".2" || len(ren.Beads) != 2 {
		t.Fatalf("rename: %v %v %+v", out, err, ren)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A pulls the renamed child: %v %v", out, err)
	}
	for _, d := range []*device{a, b} {
		if got := d.scalar("select title from issues where id = " + backup.Quote(root+".1")); got != "a-child" {
			t.Errorf("%s: the other Device's child keeps its id: %q", d.name, got)
		}
		if got := d.scalar("select title from issues where id = " + backup.Quote(root+".2")); got != "b-child" {
			t.Errorf("%s: the renamed child: %q", d.name, got)
		}
		if got := d.scalar("select title from issues where id = " + backup.Quote(root+".2.1")); got != "b-grandchild" {
			t.Errorf("%s: the renamed grandchild: %q", d.name, got)
		}
	}
	if got := b.scalar("select count(*) from labels where issue_id = " + backup.Quote(holder) + " and label = " + backup.Quote("drafted-by:"+root+".2")); got != "1" {
		t.Errorf("the drafted-by label follows: %s", got)
	}
	if got := b.scalar("select text from comments where issue_id = " + backup.Quote(holder)); !strings.Contains(got, "see "+root+".2, and "+root+".2.1 under it, not "+root+".10") {
		t.Errorf("the comment's whole-token ids follow, a longer id stays: %q", got)
	}
	if got := b.scalar("select notes from issues where id = " + backup.Quote(root+".2")); got != "mine is "+root+".2." {
		t.Errorf("the bead's own notes follow: %q", got)
	}
	if got := b.scalar("select count(*) from events where issue_id = " + backup.Quote(root+".2")); got == "0" {
		t.Errorf("the local events follow the bead: %s", got)
	}
	if got := b.scalar("select count(*) from events where issue_id = " + backup.Quote(root+".1")); got != "0" {
		t.Errorf("none stay on the other Device's id: %s", got)
	}
	if got := b.scalar("select count(*) from dolt_conflicts"); got != "0" {
		t.Errorf("no conflict left: %s", got)
	}
}

const worklogDDL = "CREATE TABLE mugicrew_worklog (id VARCHAR(64) PRIMARY KEY, device VARCHAR(64) NOT NULL)"

func (d *device) commitSQL(q string) {
	d.sql(q + "; CALL DOLT_COMMIT('-Am', 'test: " + d.name + "')")
}

// Spec FR 29-30, ADR 0468 §3 as amended by ADR 0478 §3 against real Dolt: a table
// created on one Device merges onto the other, distinct-key inserts from both merge
// clean, and creates with differing DDL hold as a schema conflict.
func TestRealWorklogTableMergesAndDifferingDDLHoldsAsSchema(t *testing.T) {
	a, b := twoDevices(t)
	a.commitSQL(worklogDDL)
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B takes the created table: %v %v", out, err)
	}
	a.commitSQL("INSERT INTO mugicrew_worklog VALUES ('a1','a')")
	b.commitSQL("INSERT INTO mugicrew_worklog VALUES ('b1','b')")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B merges distinct keys clean: %v %v", out, err)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	for _, d := range []*device{a, b} {
		if got := d.scalar("select count(*) from mugicrew_worklog"); got != "2" {
			t.Errorf("%s rows: %s", d.name, got)
		}
	}

	// Differing DDL on two Devices that each created the table.
	a.commitSQL("CREATE TABLE mugicrew_other (id VARCHAR(64) PRIMARY KEY, x INT)")
	b.commitSQL("CREATE TABLE mugicrew_other (id VARCHAR(64) PRIMARY KEY, y VARCHAR(8))")
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	out, _, err := b.sync(trigB)
	var se *Error
	if out != Failed || !errors.As(err, &se) || se.Class != "conflict" {
		t.Fatalf("B holds: %v %v", out, err)
	}
	if got := se.Error(); !strings.Contains(got, "schema") {
		t.Errorf("held as kind schema: %q", got)
	}
}

// ADR 0485 §1 against real Dolt: each Device's Liveness record rides its own pre-pull
// commit, both merge clean over repeated cycles, a failed read leaves the old row, and
// the record survives a restore from the remote.
func TestRealLivenessRecordsMergeCleanAndSurviveARestore(t *testing.T) {
	a, b := twoDevices(t)
	orig := LiveClaims
	t.Cleanup(func() { LiveClaims = orig })
	claims := map[string][]string{"devA": {"rt-1"}, "devB": {"rt-2", "rt-3"}}
	cycle := func(d *device, trig string) {
		t.Helper()
		LiveClaims = func() ([]string, map[string]time.Time, error) { return claims[d.name], nil, nil }
		if out, _, err := d.sync(trig); out != Synced || err != nil {
			t.Fatalf("%s: %v %v", d.name, out, err)
		}
	}
	for i := 0; i < 3; i++ {
		cycle(a, trigA)
		cycle(b, trigB)
	}
	cycle(a, trigA)
	for _, d := range []*device{a, b} {
		if got := d.scalar("select count(*) from mugicrew_liveness"); got != "2" {
			t.Errorf("%s holds both Devices' rows: %s", d.name, got)
		}
		if got := d.scalar("select json_extract(claims, '$[1]') from mugicrew_liveness where device = 'devB'"); got != `"rt-3"` {
			t.Errorf("%s reads B's claims: %s", d.name, got)
		}
	}
	// Spec D1: a not-live claim's dead since is stamped once and carried forward.
	started := time.Now().Add(-time.Hour)
	LiveClaims = func() ([]string, map[string]time.Time, error) {
		return nil, map[string]time.Time{"rt-9": started}, nil
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("dead since: %v %v", out, err)
	}
	stamp := a.scalar("select json_unquote(json_extract(dead_since, '$.\"rt-9\"')) from mugicrew_liveness where device = 'devA'")
	if stamp == "" || stamp == "NULL" {
		t.Fatalf("dead since stamped: %q", stamp)
	}
	time.Sleep(10 * time.Millisecond)
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("dead since again: %v %v", out, err)
	}
	if got := a.scalar("select json_unquote(json_extract(dead_since, '$.\"rt-9\"')) from mugicrew_liveness where device = 'devA'"); got != stamp {
		t.Errorf("carried forward: %q != %q", got, stamp)
	}
	// A failed read leaves A's previous row untouched, and the cycle completes.
	before := a.scalar("select written_at from mugicrew_liveness where device = 'devA'")
	LiveClaims = func() ([]string, map[string]time.Time, error) { return nil, nil, errors.New("tmux down") }
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("failed read: %v %v", out, err)
	}
	if got := a.scalar("select written_at from mugicrew_liveness where device = 'devA'"); got != before {
		t.Errorf("the previous row stands: %s != %s", got, before)
	}
	// The record survives a restore: a clone of the remote holds both rows.
	restored := filepath.Join(t.TempDir(), "restore")
	run(t, filepath.Dir(restored), nil, "mkdir", "-p", restored)
	run(t, restored, nil, "dolt", "init", "--name", "t", "--email", "t@t")
	remote := strings.TrimSpace(a.scalar("select url from dolt_remotes where name = 'sync'"))
	run(t, restored, nil, "dolt", "sql", "-q", "CALL DOLT_CLONE('"+remote+"', 'rt')")
	out := run(t, filepath.Join(restored, "rt"), nil, "dolt", "sql", "-r", "csv", "-q", "select device from mugicrew_liveness order by device")
	if !strings.Contains(out, "devA") || !strings.Contains(out, "devB") {
		t.Errorf("restored rows: %q", out)
	}
}

// graphID reads the Graph id through git.GraphID against d's graph, bypassing the process cache.
func (d *device) graphID() (string, error) {
	d.t.Setenv("BEADS_DIR", d.beadsDir)
	defer bdpkg.PinGraph(d.beadsDir)()
	defer git.SetGraphID("")()
	return git.GraphID()
}

// rootOf is the store's real root commit hash.
func (d *device) rootOf() string {
	return d.scalar("SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL")
}

// shallowDevice is a third Device cut with --depth 1 from the remote A pushed to, so it does
// not hold the root commit.
func shallowDevice(t *testing.T, a *device) *device {
	t.Helper()
	remoteURL := strings.TrimSpace(a.scalar("SELECT url FROM dolt_remotes WHERE name = 'sync'"))
	root := filepath.Dir(a.dir)
	c := newDevice(t, root, "devC")
	startServer(t, filepath.Join(root, "srvC"), c.port)
	run(t, filepath.Join(root, "srvC"), nil, "dolt", "sql", "-q", "CALL DOLT_CLONE('--depth', '1', '"+remoteURL+"', 'rt')")
	run(t, root, nil, "cp", "-r", a.beadsDir, c.beadsDir)
	os.RemoveAll(filepath.Join(c.beadsDir, "dolt"))
	c.pointAtServer()
	meta, _ := os.ReadFile(filepath.Join(c.beadsDir, "metadata.json"))
	os.WriteFile(filepath.Join(c.beadsDir, "metadata.json"),
		[]byte(strings.ReplaceAll(string(meta), fmt.Sprint(a.port), fmt.Sprint(c.port))), 0o644)
	// the store lives in the server's data dir; bd's beadsDir/dolt is where the CLI looks for the marker
	if err := os.MkdirAll(filepath.Join(c.beadsDir, "dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "srvC", "rt"), filepath.Join(c.beadsDir, "dolt", "rt")); err != nil {
		t.Fatal(err)
	}
	return c
}

// ADR 0480, Spec D2 against real Dolt: the row is seeded on a full store, read on a --depth
// clone that no longer holds the root, and a copy with no row on a shallow store is the
// retryable ErrGraphRootUnread.
func TestRealGraphIDRowSeedsOnFullStoreAndReadsOnShallowClone(t *testing.T) {
	a, _ := twoDevices(t)
	root := a.rootOf()
	if got, err := a.graphID(); err != nil || got != root {
		t.Fatalf("seeding read: %q %v, want %q", got, err, root)
	}
	if got := a.scalar("SELECT v FROM mugicrew_graph WHERE k = 'graph_id'"); got != root {
		t.Fatalf("committed row %q, want %q", got, root)
	}
	if got := a.scalar("SELECT count(*) FROM dolt_status"); got != "0" {
		t.Errorf("the seed is committed, dolt_status has %s rows", got)
	}
	a.sql("CALL DOLT_PUSH('sync', 'main')")

	c := shallowDevice(t, a)
	if _, err := backup.SQL(c.beadsDir, "SELECT count(*) FROM dolt_commit_ancestors WHERE parent_hash IS NULL"); err == nil || !strings.Contains(err.Error(), "shallow clone") {
		t.Fatalf("the --depth clone should not hold the root: %v", err)
	}
	if got, err := c.graphID(); err != nil || got != root {
		t.Errorf("shallow read: %q %v, want %q", got, err, root)
	}

	// No row on a shallow store: retryable, and nothing is written.
	c.sql("DROP TABLE mugicrew_graph; CALL DOLT_COMMIT('-Am', 'drop')")
	if _, err := c.graphID(); !errors.Is(err, git.ErrGraphRootUnread) {
		t.Errorf("no row on a shallow store: %v, want ErrGraphRootUnread", err)
	}
}

// A committed row that is not the root is a hard error that names both hashes, and is not
// the retryable sentinel.
func TestRealGraphIDMismatchIsHardAndNamesBothHashes(t *testing.T) {
	a, _ := twoDevices(t)
	bad := "vutsrqponmlkjihgfedcba9876543210"
	if _, err := a.graphID(); err != nil {
		t.Fatal(err)
	}
	a.sql("UPDATE mugicrew_graph SET v = '" + bad + "'; CALL DOLT_COMMIT('-Am', 'test: wrong id')")
	_, err := a.graphID()
	if err == nil || errors.Is(err, git.ErrGraphRootUnread) || !errors.Is(err, bdpkg.ErrGraphIDMismatch) {
		t.Fatalf("err = %v, want a hard mismatch", err)
	}
	if root := a.rootOf(); !strings.Contains(err.Error(), bad) || !strings.Contains(err.Error(), root) {
		t.Errorf("error should name %s and %s: %v", bad, root, err)
	}
}

// Two Devices seed at once: identical rows under one key merge clean through sync, no hold.
func TestRealGraphIDRowTwoDevicesSeedingMergeClean(t *testing.T) {
	a, b := twoDevices(t)
	for _, d := range []*device{a, b} {
		if _, err := d.graphID(); err != nil {
			t.Fatalf("%s seed: %v", d.name, err)
		}
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, _, err := b.sync(trigB); out != Synced || err != nil {
		t.Fatalf("B merges identical rows clean: %v %v", out, err)
	}
	if out, _, err := a.sync(trigA); out != Synced || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	for _, d := range []*device{a, b} {
		if got := d.scalar("SELECT count(*) FROM mugicrew_graph"); got != "1" {
			t.Errorf("%s rows: %s", d.name, got)
		}
		if got := d.scalar("SELECT count(*) FROM dolt_conflicts"); got != "0" {
			t.Errorf("%s conflicts: %s", d.name, got)
		}
	}
}

// A cp -r of a real graph carries the owner's remotes and, with them, its location
// record: the copy refuses a sync to the file:// sync remote while the owned original
// syncs (ADR 0500).
func TestRealACopiedGraphRefusesASyncWhileTheOwnedOriginalSyncs(t *testing.T) {
	a, _ := twoDevices(t)
	checkLocation = location.Check
	db, err := bdpkg.DoltDatabase(a.beadsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(a.beadsDir, "dolt", db, ".dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bdpkg.PinActor("me@devA"))
	if err := location.Own(a.beadsDir); err != nil {
		t.Fatal(err)
	}
	copyDir := filepath.Join(t.TempDir(), ".beads")
	run(t, filepath.Dir(copyDir), nil, "cp", "-r", a.beadsDir, copyDir)

	c := *a
	c.beadsDir = copyDir
	out, _, err := c.sync("cli")
	if out != Refused || !errors.Is(err, ErrRefused) {
		t.Fatalf("the copy: %v %v", out, err)
	}
	if _, serr := os.Stat(filepath.Join(a.mugicrew, "sync.lock")); serr == nil {
		t.Error("a refused sync took sync.lock")
	}
	if out, res, err := a.sync("cli"); out != Synced || err != nil || res.Pushed == 0 {
		t.Fatalf("the owned original: %v %+v %v", out, res, err)
	}
}
