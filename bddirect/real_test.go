package bddirect

import (
	"context"
	"database/sql"
	"jayulabs.org/mugicrew/internal/reap"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// realGraph is a scratch server-mode bd graph; run drives real bd against it.
type realGraph struct {
	t        *testing.T
	dir, bdd string
}

func (g *realGraph) env() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "BEADS_DIR" || k == "BEADS_DB" || k == "BEADS_ACTOR" || strings.HasPrefix(k, "BEADS_DOLT_") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "BEADS_DIR="+g.bdd, "BEADS_ACTOR=bddirect-test")
}

func (g *realGraph) run(args ...string) string {
	g.t.Helper()
	cmd := exec.Command("bd", args...)
	cmd.Dir = g.dir
	cmd.Env = g.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		g.t.Fatalf("bd %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

var idRe = regexp.MustCompile(`bdct-[a-z0-9]+(\.[0-9]+)*`)

func (g *realGraph) create(title string) string {
	g.t.Helper()
	id := idRe.FindString(g.run("create", title, "--type", "task", "--silent"))
	if id == "" {
		g.t.Fatal("no id from bd create")
	}
	return id
}

// The direct connection against real bd on a scratch server-mode graph: it opens;
// every write a polled read can see moves the probe; a liveness commit does not; the
// probe is equal across a server restart and the connection redials. The test fails
// if bd or the schema differ from the pinned pair.
func TestRealBdProbe(t *testing.T) {
	if os.Getenv("MUGICREW_BD_TEST") == "" {
		t.Skip("set MUGICREW_BD_TEST=1 to run against real bd on a scratch server-mode graph")
	}
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	g := &realGraph{t: t, dir: t.TempDir()}
	reap.Reap(t, g.dir)
	g.bdd = filepath.Join(g.dir, ".beads")
	g.run("init", "--server", "--prefix", "bdct", "--non-interactive", "-q", "--skip-agents", "--skip-hooks")
	t.Cleanup(func() { g.run("dolt", "stop") })
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	t.Setenv("BEADS_DOLT_PASSWORD", "")

	db, err := Open(g.bdd)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	bdv := g.run("version")
	schema, err := Schema(ctx, db)
	if err != nil {
		t.Fatalf("the connection does not open: %v", err)
	}
	t.Logf("ran on bd %s, schema_migrations %d", BDVersion(bdv), schema)
	if err := CheckVersion(bdv, schema); err != nil {
		t.Fatalf("not the pinned pair: %v", err)
	}

	probe := func() string {
		t.Helper()
		h, err := Probe(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	last := probe()
	moves := func(what string, do func()) {
		t.Helper()
		do()
		if now := probe(); now == last {
			t.Errorf("%s did not move the probe", what)
		} else {
			last = now
		}
	}
	var a, b string
	moves("create", func() { a = g.create("first"); b = g.create("second") })
	moves("label add", func() { g.run("label", "add", a, "kind:x") })
	moves("label remove", func() { g.run("label", "remove", a, "kind:x") })
	moves("comment", func() { g.run("comments", "add", a, "hello") })
	moves("dep add", func() { g.run("dep", "add", a, b) })
	moves("dep remove", func() { g.run("dep", "remove", a, b) })
	moves("status change", func() { g.run("update", a, "--status", "in_progress") })
	moves("assignee change", func() { g.run("update", a, "--assignee", "someone") })
	moves("close", func() { g.run("close", a, "--force") })

	// A graph-sync liveness commit: a dolt commit that changes no polled row.
	w, err := sql.Open("mysql", dsn(mustPort(t, g.bdd), "bdct"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.ExecContext(ctx, "CALL DOLT_COMMIT('--allow-empty','-m','liveness')"); err != nil {
		t.Fatal(err)
	}
	if now := probe(); now != last {
		t.Errorf("a liveness commit moved the probe: %s -> %s", last, now)
	}

	// A server restart: the probe is equal, and the connection redials.
	oldPort := mustPort(t, g.bdd)
	g.run("dolt", "stop")
	g.run("list", "--all") // a bd read autostarts the server, possibly on a new port
	var after string
	for i := 0; ; i++ {
		if after, err = Probe(ctx, db); err == nil {
			break
		}
		if i > 20 {
			t.Fatalf("the connection never came back: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("port %d -> %d", oldPort, mustPort(t, g.bdd))
	if after != last {
		t.Errorf("probe across a restart: %s -> %s", last, after)
	}
}

func mustPort(t *testing.T, beadsDir string) int {
	t.Helper()
	p, err := ResolvePort(beadsDir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
