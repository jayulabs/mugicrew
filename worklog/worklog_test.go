package worklog

import (
	"bytes"
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/internal/reap"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func fakeSQL(t *testing.T, reply func(q string) (string, error)) *[]string {
	t.Helper()
	orig := sql
	t.Cleanup(func() { sql = orig })
	var seen []string
	sql = func(q string) (string, error) { seen = append(seen, q); return reply(q) }
	return &seen
}

var at = time.Date(2026, 12, 9, 10, 30, 0, 123456000, time.UTC)

func row(session, kind string) Row {
	return Row{SessionID: session, Kind: kind, At: at, Device: "laptop", Workspace: "root1", Bead: "mc-1", Title: "it's a \\ title", Crewmate: "nami", Mode: ModeHitl}
}

// An insert is one text: ensure-table, the insert naming its columns, add, and a worklog: commit.
func TestInsertIsOneTextCommittedAlone(t *testing.T) {
	seen := fakeSQL(t, func(string) (string, error) { return "", nil })
	if err := Insert(row("s-1", KindOpened)); err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 1 {
		t.Fatalf("%d sql calls, want one connection's text", len(*seen))
	}
	q := (*seen)[0]
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS mugicrew_worklog",
		"INSERT INTO mugicrew_worklog (session_id, kind, at, device,",
		"'2026-12-09 10:30:00.123456'",
		`'it''s a \\ title'`,
		"CALL DOLT_ADD('mugicrew_worklog')",
		"CALL DOLT_COMMIT('-m', 'worklog: opened s-1')",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("sql lacks %q:\n%s", want, q)
		}
	}
	if strings.Index(q, "CREATE TABLE") > strings.Index(q, "INSERT") || strings.Index(q, "INSERT") > strings.Index(q, "DOLT_ADD") || strings.Index(q, "DOLT_ADD") > strings.Index(q, "DOLT_COMMIT") {
		t.Errorf("statements out of order:\n%s", q)
	}
}

func TestInsertRefusesBadRows(t *testing.T) {
	seen := fakeSQL(t, func(string) (string, error) { return "", nil })
	if Insert(Row{Kind: KindOpened, Device: "d"}) == nil || Insert(Row{SessionID: "s", Kind: "bogus", Device: "d"}) == nil {
		t.Error("a row with no key or an unknown kind was written")
	}
	if len(*seen) != 0 {
		t.Errorf("sql ran: %v", *seen)
	}
}

// The module has no update or delete path.
func TestModuleIsInsertOnly(t *testing.T) {
	re := regexp.MustCompile(`(?i)\b(UPDATE|DELETE|DROP|TRUNCATE|REPLACE\s+INTO)\b`)
	goDelete := regexp.MustCompile(`\bdelete\(`)
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, line := range strings.Split(string(b), "\n") {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "//") {
				continue
			}
			// Go's delete(map, key) builtin is not SQL.
			line = goDelete.ReplaceAllString(line, "")
			if m := re.FindString(line); m != "" {
				t.Errorf("%s: %q in %q", f, m, line)
			}
		}
	}
}

func TestMissingTableReadsEmpty(t *testing.T) {
	fakeSQL(t, func(string) (string, error) { return "", errors.New("table not found: mugicrew_worklog") })
	es, err := Entries(at, at.Add(time.Hour))
	if err != nil || len(es) != 0 {
		t.Errorf("Entries = %v, %v", es, err)
	}
	if o, err := OpenOrphans("laptop"); err != nil || len(o) != 0 {
		t.Errorf("OpenOrphans = %v, %v", o, err)
	}
}

func TestEntriesAssemble(t *testing.T) {
	fakeSQL(t, func(string) (string, error) {
		return "session_id,kind,at,device,workspace,bead,title,crewmate,claude_session,mode,spans,afk_spans,human_at\n" +
			"a,opened,2026-12-09 10:00:00,laptop,r,mc-1,\"multi\nline, title\",nami,c1,hitl,,,\n" +
			"a,closed,2026-12-09 11:00:00.5,laptop,r,mc-1,t,nami,c1,hitl,,,\n" +
			"b,opened,2026-12-09 12:00:00,desk,r,mc-2,t,,c2,afk,,,\n", nil
	})
	es, err := Entries(at, at.Add(time.Hour))
	if err != nil || len(es) != 2 {
		t.Fatalf("Entries = %v, %v", es, err)
	}
	if es[0].Opened.Title != "multi\nline, title" || es[0].Close == nil || !es[0].Close.At.Equal(time.Date(2026, 12, 9, 11, 0, 0, 500000000, time.UTC)) {
		t.Errorf("entry a = %+v / %+v", es[0].Opened, es[0].Close)
	}
	if es[1].Close != nil || es[1].Opened.Mode != "afk" {
		t.Errorf("entry b = %+v", es[1])
	}
}

// Against a real Dolt server: ensure-table idempotent, an insert commits alone with a
// worklog: message, a duplicate (session_id, kind) is refused and the first row stands.
func TestRealDolt(t *testing.T) {
	if os.Getenv("MUGICREW_BD_TEST") == "" {
		t.Skip("set MUGICREW_BD_TEST=1 to run against a real Dolt sql-server")
	}
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("no dolt on PATH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, kv := range [][]string{{"user.name", "t"}, {"user.email", "t@t"}} {
		if out, err := exec.Command("dolt", "config", "--global", "--add", kv[0], kv[1]).CombinedOutput(); err != nil {
			t.Fatalf("dolt config: %v\n%s", err, out)
		}
	}
	data := t.TempDir()
	db := filepath.Join(data, "wl")
	os.MkdirAll(db, 0o755)
	cmd := exec.Command("dolt", "init")
	cmd.Dir = db
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dolt init: %v\n%s", err, out)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	srv := exec.Command("dolt", "sql-server", "-H", "127.0.0.1", "-P", fmt.Sprint(port))
	srv.Dir = data
	reap.Reap(t, data)
	reap.DieWithParent(srv)
	var srvOut bytes.Buffer
	srv.Stdout, srv.Stderr = &srvOut, &srvOut
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Process.Kill(); srv.Wait() })
	beads := filepath.Join(t.TempDir(), ".beads")
	os.MkdirAll(beads, 0o755)
	os.WriteFile(filepath.Join(beads, "dolt-server.port"), []byte(fmt.Sprint(port)), 0o644)
	os.WriteFile(filepath.Join(beads, "metadata.json"), []byte(`{"dolt_database":"wl"}`), 0o644)
	t.Setenv("BEADS_DIR", beads)
	for i := 0; ; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			break
		}
		if i > 100 {
			t.Fatalf("dolt sql-server did not come up:\n%s", srvOut.String())
		}
		time.Sleep(100 * time.Millisecond)
	}

	if es, err := Entries(at.Add(-time.Hour), at.Add(time.Hour)); err != nil || len(es) != 0 {
		t.Fatalf("before the table exists: %v, %v", es, err)
	}
	if err := Ensure(); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if err := Insert(row("s-1", KindOpened)); err != nil {
		t.Fatal(err)
	}
	out, err := sql("select message from dolt_log limit 1")
	if err != nil || !strings.Contains(out, "worklog: opened s-1") {
		t.Fatalf("head commit = %q, %v", out, err)
	}
	if out, _ := sql("select count(*) from dolt_status"); !strings.Contains(out, "\n0") {
		t.Errorf("dolt_status not clean after the commit: %q", out)
	}
	dup := row("s-1", KindOpened)
	dup.Title = "overwritten"
	if err := Insert(dup); err == nil {
		t.Fatal("a duplicate (session_id, kind) was accepted")
	}
	if out, _ := sql("select title from mugicrew_worklog where session_id = 's-1'"); strings.Contains(out, "overwritten") {
		t.Errorf("duplicate overwrote the row: %q", out)
	}
	if err := Insert(row("s-1", KindClosed)); err != nil {
		t.Fatal(err)
	}
	if err := Insert(row("s-2", KindOpened)); err != nil {
		t.Fatal(err)
	}
	es, err := Entries(at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(es) != 2 || es[0].Close == nil || es[1].Close != nil || es[0].Opened.Title != row("", "").Title {
		t.Fatalf("Entries = %+v, %v", es, err)
	}
	if !es[0].Opened.At.Equal(at) {
		t.Errorf("at round trip = %v, want %v", es[0].Opened.At, at)
	}
	// An entry closed before the range whose /bg AFK tail ends inside it still comes back.
	tailAt := at.Add(48 * time.Hour)
	for _, k := range []string{KindOpened, KindClosed, KindAfkTail} {
		r := row("s-3", k)
		r.At = at.Add(-48 * time.Hour)
		if k == KindAfkTail {
			r.At = tailAt
		}
		if err := Insert(r); err != nil {
			t.Fatal(err)
		}
	}
	es, err = Entries(tailAt.Add(-time.Hour), tailAt.Add(time.Hour)) // s-2, never closed, overlaps too
	found := false
	for _, e := range es {
		found = found || e.Opened.SessionID == "s-3" && e.Tail != nil
	}
	if err != nil || len(es) != 2 || !found {
		t.Errorf("tail past the close: Entries = %+v, %v", es, err)
	}
	orph, err := OpenOrphans("laptop")
	if err != nil || len(orph) != 1 || orph[0].SessionID != "s-2" {
		t.Errorf("OpenOrphans = %+v, %v", orph, err)
	}
	if o, _ := OpenOrphans("desk"); len(o) != 0 {
		t.Errorf("another Device's orphans = %v", o)
	}
}

// A closed row's spans column reads back, ready for ParseSpans.
func TestEntriesReadSpans(t *testing.T) {
	fakeSQL(t, func(string) (string, error) {
		return "session_id,kind,at,device,workspace,bead,title,crewmate,claude_session,mode,spans,afk_spans,human_at\n" +
			"a,opened,2026-12-09 10:00:00,laptop,r,mc-1,t,nami,c1,hitl,,,\n" +
			"a,closed,2026-12-09 11:00:00,laptop,r,mc-1,t,nami,c1,hitl,\"[[\"\"2026-12-09T10:05:00Z\"\",\"\"2026-12-09T10:35:00Z\"\"]]\",,\n", nil
	})
	es, err := Entries(at, at.Add(time.Hour))
	if err != nil || len(es) != 1 {
		t.Fatalf("Entries = %v, %v", es, err)
	}
	sp, _ := ParseSpans(es[0].Close.Spans)
	if len(sp) != 1 || sp[0].End.Sub(sp[0].Start) != 30*time.Minute {
		t.Errorf("spans = %v from %q", sp, es[0].Close.Spans)
	}
}

func TestOffPeriods(t *testing.T) {
	tr, fl := true, false
	d := func(h int) time.Time { return time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC) }
	rows := []Row{
		{Device: "a", At: d(8), Enabled: &fl},
		{Device: "b", At: d(9), Enabled: &fl},
		{Device: "a", At: d(10), Enabled: &tr},
		{Device: "a", At: d(11), Enabled: &tr}, // already on: no period
	}
	got := OffPeriods(rows, d(9), d(14))
	want := []Off{{"a", d(9), d(10)}, {"b", d(9), d(14)}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("OffPeriods = %v, want %v", got, want)
	}
}

func TestSettingsReadAndMissingTable(t *testing.T) {
	fakeSQL(t, func(string) (string, error) {
		return "session_id,kind,at,device,enabled\nu1,setting,2026-12-09 08:00:00,a,0\nu2,setting,2026-12-09 09:00:00,a,1\n", nil
	})
	rs, err := Settings()
	if err != nil || len(rs) != 2 || *rs[0].Enabled || !*rs[1].Enabled {
		t.Fatalf("Settings = %v, %v", rs, err)
	}
	fakeSQL(t, func(string) (string, error) { return "", errors.New("table not found: mugicrew_worklog") })
	if rs, err := Settings(); err != nil || len(rs) != 0 {
		t.Errorf("missing table: %v, %v", rs, err)
	}
}

// An entry spanning the whole range has no row in it, but overlaps it: the query selects by
// overlap (opened before to; closed at or after from, or not closed).
func TestEntriesSelectByOverlap(t *testing.T) {
	seen := fakeSQL(t, func(string) (string, error) { return "", nil })
	from, to := at, at.Add(24*time.Hour)
	if _, err := Entries(from, to); err != nil {
		t.Fatal(err)
	}
	q := (*seen)[0]
	for _, want := range []string{
		"kind <> 'setting' AND at < '2026-12-10 10:30:00.123456')",
		"kind IN ('closed', 'recovered-close', 'afk-tail') AND at >= '2026-12-09 10:30:00.123456')",
		"session_id NOT IN (SELECT session_id FROM mugicrew_worklog WHERE kind IN ('closed', 'recovered-close'))",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("query lacks %q:\n%s", want, q)
		}
	}
	if strings.Contains(q, "kind <> 'setting' AND at >=") {
		t.Errorf("query still selects by a row inside the range:\n%s", q)
	}
}

// An afk-tail row assembles onto its entry as Tail, never as its Close.
func TestEntriesAssembleAfkTail(t *testing.T) {
	fakeSQL(t, func(string) (string, error) {
		return "session_id,kind,at,device,workspace,bead,title,crewmate,claude_session,mode,spans,afk_spans,human_at\n" +
			"a,opened,2026-12-09 10:00:00,laptop,r,mc-1,t,nami,c1,hitl,,,\n" +
			"a,closed,2026-12-09 11:00:00,laptop,r,mc-1,t,nami,c1,hitl,,,\n" +
			"a,afk-tail,2026-12-09 13:00:00,laptop,r,mc-1,t,nami,c1,hitl,,\"[[\"\"x\"\",\"\"y\"\"]]\",\n", nil
	})
	es, err := Entries(at, at.Add(time.Hour))
	if err != nil || len(es) != 1 || es[0].Tail == nil || es[0].Tail.AfkSpans != `[["x","y"]]` || es[0].Close.Kind != KindClosed {
		t.Fatalf("Entries = %+v, %v", es, err)
	}
}

func TestNextOpened(t *testing.T) {
	var q string
	fakeSQL(t, func(s string) (string, error) { q = s; return "c\n2026-12-09 12:00:00\n", nil })
	got, ok, err := NextOpened("c1", at)
	if err != nil || !ok || !got.Equal(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)) || !strings.Contains(q, "'c1'") {
		t.Errorf("NextOpened = %v %v %v (%s)", got, ok, err, q)
	}
	fakeSQL(t, func(string) (string, error) { return "c\nNULL\n", nil })
	if _, ok, err := NextOpened("c1", at); ok || err != nil {
		t.Errorf("none = %v %v", ok, err)
	}
}

// A damaged spans column is an error, not no spans; a setting row's insert names no mode.
func TestParseSpansDamagedAndSettingMode(t *testing.T) {
	if sp, err := ParseSpans(""); sp != nil || err != nil {
		t.Errorf("empty = %v, %v", sp, err)
	}
	if _, err := ParseSpans("[[\"nope\"]]"); err == nil {
		t.Error("damaged spans read as no spans")
	}
	on := true
	q := insertSQL(Row{SessionID: "s", Kind: KindSetting, At: at, Device: "d", Enabled: &on})
	if !strings.Contains(q, ", DEFAULT, NULL, NULL, NULL,") {
		t.Errorf("setting insert names a mode: %s", q)
	}
}
