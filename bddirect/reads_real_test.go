package bddirect

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"jayulabs.org/mugicrew/internal/reap"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
)

// out is a bd command's stdout alone: --json output must not carry stderr warnings.
func (g *realGraph) out(args ...string) []byte {
	g.t.Helper()
	cmd := exec.Command("bd", args...)
	cmd.Dir = g.dir
	cmd.Env = g.env()
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		g.t.Fatalf("bd %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.Bytes()
}

// bdRows is what bd returns for args, parsed as the bd-backed reads parse it.
func (g *realGraph) bdRows(args ...string) []bd.Bead {
	g.t.Helper()
	beads, err := bd.ParseListJSON(g.out(append(args, "--json")...))
	if err != nil {
		g.t.Fatal(err)
	}
	return beads
}

func (g *realGraph) createWith(title string, args ...string) string {
	g.t.Helper()
	id := idRe.FindString(g.run(append([]string{"create", title, "--silent"}, args...)...))
	if id == "" {
		g.t.Fatalf("no id from bd create %s", title)
	}
	return id
}

// normalize makes two Beads comparable field for field: instants in UTC, metadata compact.
func normalize(b bd.Bead) string {
	for k, v := range b.Metadata {
		var buf bytes.Buffer
		if json.Compact(&buf, v) == nil {
			b.Metadata[k] = buf.Bytes()
		}
	}
	for _, p := range []*bd.Bead{&b} {
		p.Created, p.Updated, p.Started, p.Closed = p.Created.UTC(), p.Updated.UTC(), p.Started.UTC(), p.Closed.UTC()
	}
	raw, _ := json.Marshal(b)
	return string(raw)
}

func sameRows(t *testing.T, what string, got, want []bd.Bead) {
	t.Helper()
	gi, wi := idsOf(got), idsOf(want)
	if !slices.Equal(gi, wi) {
		t.Errorf("%s: ids/order differ\n direct %v\n bd     %v", what, gi, wi)
		return
	}
	for i := range got {
		if g, w := normalize(got[i]), normalize(want[i]); g != w {
			t.Errorf("%s: %s differs\n direct %s\n bd     %s", what, got[i].ID, g, w)
		}
	}
}

// canon sorts a skeleton: its select has no order, and DefaultIDs reads it as a set.
func canon(sk bd.Skeleton) {
	slices.SortFunc(sk.Beads, func(a, b bd.SkeletonBead) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(sk.Edges, func(a, b bd.SkeletonEdge) int {
		return strings.Compare(a.From+"|"+a.To+"|"+a.Type, b.From+"|"+b.To+"|"+b.Type)
	})
}

func idsOf(bs []bd.Bead) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.ID
	}
	return out
}

// scratchGraph is a fresh server-mode graph on bd's real binary, a read connection (Open) and a
// write connection the seed uses for what bd's CLI cannot set (a template, an infra type).
func scratchGraph(t *testing.T) (g *realGraph, rd *Reads, db, w *sql.DB) {
	t.Helper()
	if os.Getenv("MUGICREW_BD_TEST") == "" {
		t.Skip("set MUGICREW_BD_TEST=1 to run against real bd on a scratch server-mode graph")
	}
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("no bd on PATH")
	}
	g = &realGraph{t: t, dir: t.TempDir()}
	reap.Reap(t, g.dir)
	g.bdd = filepath.Join(g.dir, ".beads")
	g.run("init", "--server", "--prefix", "bdct", "--non-interactive", "-q", "--skip-agents", "--skip-hooks")
	t.Cleanup(func() { g.run("dolt", "stop") })
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	t.Setenv("BEADS_DOLT_PASSWORD", "")
	var err error
	if db, err = Open(g.bdd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if w, err = sql.Open("mysql", dsn(mustPort(t, g.bdd), "bdct")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return g, NewReads(db), db, w
}

func mustExec(t *testing.T, w *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := w.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// Each direct read returns the ids, order and fields of the bd command it replaces, on a graph
// seeded to separate every filter, ordering key and aggregate the queries bind to.
func TestRealBdDirectReadsMatchBd(t *testing.T) {
	g, rd, db, w := scratchGraph(t)
	ctx := context.Background()

	// Preconditions the direct queries assume (Spec D4): bd's default config, no wisps.
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM wisps").Scan(&n); err != nil || n != 0 {
		t.Fatalf("wisps rows = %d, %v: the direct reads have no wisp leg", n, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM config WHERE `key` = 'types.infra'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("types.infra override rows = %d, %v: the infra set is the constant", n, err)
	}

	// The pinned pair this was proven on.
	schema, err := Schema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckVersion(g.run("version"), schema); err != nil {
		t.Fatalf("not the pinned pair: %v", err)
	}

	plain := g.createWith("plain", "-p", "1")
	tieA := g.createWith("tie a", "-p", "2")
	tieB := g.createWith("tie b", "-p", "2")
	mustExec(t, w, "UPDATE issues SET created_at = '2026-01-02 03:04:05' WHERE id IN (?, ?)", tieA, tieB)
	rich := g.createWith("rich", "-p", "0", "-d", "a body", "--design", "a design", "--acceptance", "an ac",
		"--notes", "a note", "--labels", "zeta,alpha,kind:build", "--assignee", "someone",
		"--external-ref", "jira-X-1", "--metadata", `{"raise_checkpoint":"mc-x","n":1}`)
	g.run("comments", "add", rich, "one")
	g.run("comments", "add", rich, "two")
	child := g.createWith("child", "--parent", rich)
	dep := g.createWith("dep target")
	g.run("dep", "add", rich, dep, "--type", "blocks")
	g.run("dep", "add", rich, tieA, "--type", "conditional-blocks")
	g.run("dep", "add", rich, tieB, "--type", "related")
	g.run("dep", "add", rich, plain, "--type", "discovered-from")
	g.run("dep", "add", rich, child, "--type", "caused-by")

	blockedStatus := g.createWith("status blocked")
	g.run("update", blockedStatus, "--status", "blocked")
	blockedByDep := g.createWith("blocked by a dep")
	g.run("dep", "add", blockedByDep, dep)
	deferredDateless := g.createWith("deferred dateless", "-s", "deferred")
	deferredFuture := g.createWith("deferred future", "--defer", "+48h")
	underFuture := g.createWith("child of a deferred parent", "--parent", deferredFuture)

	paused := g.createWith("paused open", "--labels", "paused:later")
	pausedClosed := g.createWith("paused closed", "--labels", "paused:old")
	g.run("close", pausedClosed, "--force")
	closed := g.createWith("closed")
	g.run("close", closed, "--force")

	gate := g.createWith("a gate", "--type", "gate")
	agent := g.createWith("an agent")
	mustExec(t, w, "UPDATE issues SET issue_type = 'agent' WHERE id = ?", agent)
	tmpl := g.createWith("a template")
	mustExec(t, w, "UPDATE issues SET is_template = 1 WHERE id = ?", tmpl)
	mustExec(t, w, "CALL DOLT_COMMIT('-Am','seed')")

	// More than 50 in progress pins the cap.
	for i := 0; i < 55; i++ {
		g.createWith(fmt.Sprintf("claimed %02d", i), "-s", "in_progress", "-p", fmt.Sprint(i%3))
	}

	cyc, err := rd.Cycle(ctx, OpenSet, OpenList, InProgress, PausedList, Ready)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		read Read
		args []string
	}{
		{OpenSet, []string{"list", "-n", "0", "--status", "open,in_progress,blocked,deferred"}},
		{OpenList, []string{"list", "-n", "0", "--status", "open,in_progress,deferred"}},
		{InProgress, []string{"list", "-n", "50", "--status", "in_progress"}},
		{PausedList, []string{"list", "--all", "-n", "0", "--label-pattern", "paused:*"}},
		{Ready, []string{"ready", "-n", "0"}},
	}
	for _, c := range cases {
		want := g.bdRows(c.args...)
		sameRows(t, string(c.read), cyc.Rows[c.read], want)
		if len(want) == 0 {
			t.Errorf("%s: the seed leaves it empty", c.read)
		}
	}
	// OpenReady: one step 1, OpenSet as bd list, Ready worked out in memory as bd ready, templates kept.
	oc, err := rd.Cycle(ctx, OpenReady)
	if err != nil {
		t.Fatal(err)
	}
	sameRows(t, "OpenReady's OpenSet", oc.Rows[OpenSet], g.bdRows(cases[0].args...))
	sameRows(t, "OpenReady's Ready", oc.Rows[Ready], g.bdRows(cases[4].args...))
	if !slices.Contains(idsOf(oc.Rows[Ready]), tmpl) || slices.Contains(idsOf(oc.Rows[OpenSet]), tmpl) {
		t.Error("OpenReady: the template belongs to Ready and not to OpenSet")
	}
	if got := len(cyc.Rows[InProgress]); got != 50 {
		t.Errorf("InProgress = %d rows, want the cap of 50", got)
	}

	has := func(r Read, id string) bool { return slices.Contains(idsOf(cyc.Rows[r]), id) }
	for _, s := range []struct {
		what string
		ok   bool
	}{
		{"blocked status in OpenSet", has(OpenSet, blockedStatus)},
		{"blocked status not in OpenList", !has(OpenList, blockedStatus)},
		{"dep-blocked out of Ready", !has(Ready, blockedByDep) && has(OpenSet, blockedByDep)},
		{"closed paused bead in PausedList", has(PausedList, pausedClosed) && has(PausedList, paused)},
		{"closed bead nowhere", !has(OpenSet, closed) && !has(PausedList, closed)},
		{"gate and agent excluded", !has(OpenSet, gate) && !has(OpenSet, agent) && !has(Ready, gate) && !has(Ready, agent)},
		{"template: list drops it, ready keeps it", !has(OpenSet, tmpl) && has(Ready, tmpl)},
		{"dateless defer not ready, future defer not ready", !has(Ready, deferredDateless) && !has(Ready, deferredFuture)},
		{"child of a future-deferred parent not ready", !has(Ready, underFuture) && has(Ready, plain)},
		{"dated defer is in OpenSet", has(OpenSet, deferredFuture)},
	} {
		if !s.ok {
			t.Errorf("seed does not separate: %s", s.what)
		}
	}

	// Hydrate by ids on its own: every id in bd list --all --id's shape and order, a missing id absent.
	all := []string{rich, plain, closed, gate, tmpl, pausedClosed, "bdct-nope"}
	got, err := rd.ByIDs(ctx, all)
	if err != nil {
		t.Fatal(err)
	}
	sameRows(t, "ByIDs", got, g.bdRows("list", "--all", "-n", "0", "--id", strings.Join(all, ",")))

	// The slow read: the direct skeleton is bd sql's, and the beads its pick chose are bd's.
	var chosen []string
	sc, err := rd.SlowCycle(ctx, func(sk bd.Skeleton) []string {
		for _, b := range sk.Beads {
			chosen = append(chosen, b.ID)
		}
		return chosen
	})
	if err != nil {
		t.Fatal(err)
	}
	csvRows, err := csv.NewReader(strings.NewReader(g.run("sql", "--csv", bd.SkeletonSQL))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := bd.ParseSkeleton(csvRows[1:])
	canon(sc.Skeleton)
	canon(want)
	if !reflect.DeepEqual(sc.Skeleton, want) {
		t.Errorf("direct skeleton differs from bd sql's\n direct %+v\n bd     %+v", sc.Skeleton, want)
	}
	sameRows(t, "SlowCycle beads", sc.Beads, g.bdRows("list", "--all", "-n", "0", "--id", strings.Join(chosen, ",")))
	if sc.Probe == "" {
		t.Error("slow cycle returned no probe")
	}
}

// A write committed between step 1 and step 2 does not change that read's result, and the next
// probe differs from the one the cycle returned.
func TestRealBdCycleIsOneSnapshot(t *testing.T) {
	g, rd, db, _ := scratchGraph(t)
	ctx := context.Background()
	a := g.createWith("a")
	b := g.createWith("b")

	wrote := false
	rd.betweenSteps = func() {
		if wrote {
			return
		}
		wrote = true
		g.createWith("late arrival")
		g.run("update", a, "--title", "a, renamed")
		g.run("label", "add", b, "late:label")
		g.run("close", b, "--force")
	}
	cyc, err := rd.Cycle(ctx, OpenSet)
	if err != nil {
		t.Fatal(err)
	}
	if !wrote {
		t.Fatal("the between-steps write never ran")
	}
	rows := cyc.Rows[OpenSet]
	if got := idsOf(rows); len(got) != 2 || !slices.Contains(got, a) || !slices.Contains(got, b) {
		t.Fatalf("ids = %v, want the snapshot's [%s %s]", got, a, b)
	}
	for _, r := range rows {
		if r.Title == "a, renamed" || r.Status == "closed" || r.HasLabel("late:label") {
			t.Errorf("%s shows a write made after the snapshot: %+v", r.ID, r)
		}
	}
	next, err := Probe(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if next == cyc.Probe {
		t.Errorf("the next probe equals the cycle's stored %s: the late write is missed", cyc.Probe)
	}
	again, err := rd.Cycle(ctx, OpenSet)
	if err != nil {
		t.Fatal(err)
	}
	if again.Probe != next || len(again.Rows[OpenSet]) != 2 {
		t.Errorf("a fresh cycle = probe %s, %d rows; want probe %s and the 2 open", again.Probe, len(again.Rows[OpenSet]), next)
	}
}

// An expired dated defer is left out of the direct Ready and the in-memory Ready; the check
// finds its id; after the loop's bd undefer the bead is open, no longer undue, and in both
// Readys; the next check finds nothing. A dateless defer (a Draft) is never found.
func TestRealBdDeferWake(t *testing.T) {
	g, rd, _, w := scratchGraph(t)
	ctx := context.Background()
	g.createWith("plain")
	draft := g.createWith("draft", "-s", "deferred")
	dated := g.createWith("dated", "--defer", "+48h")

	if ids, err := rd.ExpiredDefer(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("check before any expiry = %v, %v; a future and a dateless defer are not expired", ids, err)
	}
	mustExec(t, w, "UPDATE issues SET defer_until = UTC_TIMESTAMP() - INTERVAL 1 HOUR WHERE id = ?", dated)
	mustExec(t, w, "CALL DOLT_COMMIT('-Am','expire')")

	before, err := rd.Cycle(ctx, Ready, OpenSet)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(idsOf(before.Rows[Ready]), dated) {
		t.Fatal("the direct Ready lists an expired dated defer before the undefer")
	}
	if slices.Contains(idsOf(g.bdRows("ready", "-n", "0")), dated) {
		t.Fatal("bd ready wakes an expired dated defer; the loop's undefer would be unneeded")
	}
	oc, err := rd.Cycle(ctx, OpenReady)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(idsOf(oc.Rows[Ready]), dated) || !slices.Contains(idsOf(oc.Rows[OpenSet]), dated) {
		t.Error("OpenReady: an expired dated defer is in OpenSet and out of Ready until the undefer commits it open")
	}
	ids, err := rd.ExpiredDefer(ctx)
	if err != nil || !slices.Equal(ids, []string{dated}) {
		t.Fatalf("check = %v, %v; want exactly the expired dated defer %s (never the draft %s)", ids, err, dated, draft)
	}

	g.out(append([]string{"undefer"}, ids...)...)

	after, err := rd.Cycle(ctx, Ready)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(idsOf(after.Rows[Ready]), dated) {
		t.Fatal("the direct Ready lacks the bead after bd undefer")
	}
	if oc, err = rd.Cycle(ctx, OpenReady); err != nil || !slices.Contains(idsOf(oc.Rows[Ready]), dated) {
		t.Errorf("OpenReady after the undefer: Ready lacks %s (%v)", dated, err)
	}
	if !slices.Contains(idsOf(g.bdRows("ready", "-n", "0")), dated) {
		t.Fatal("bd ready lacks the bead after bd undefer")
	}
	if ids, err := rd.ExpiredDefer(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("next check = %v, %v; want nothing", ids, err)
	}
}
