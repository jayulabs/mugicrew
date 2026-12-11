package peerliveness

import (
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
)

func TestReading(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	rec := func(age time.Duration, ids ...string) map[string]Record {
		return map[string]Record{"desk": {Device: "desk", WrittenAt: now.Add(-age), Claims: ids}}
	}
	started := now.Add(-time.Hour)
	bead := func(assignee string) bd.Bead {
		return bd.Bead{ID: "x", Status: "in_progress", Assignee: assignee, Started: started}
	}
	cases := []struct {
		name     string
		b        bd.Bead
		records  map[string]Record
		want     State
		wantText string
	}{
		{"fresh lists", bead("alice@desk"), rec(3*time.Minute, "x"), Live, "live on desk, record 3m old"},
		{"fresh omits", bead("alice@desk"), rec(3*time.Minute, "y"), NoSession, "no session on desk, record 3m old"},
		{"fresh omits, empty list", bead("alice@desk"), rec(3 * time.Minute), NoSession, "no session on desk, record 3m old"},
		{"exactly 15m lists", bead("alice@desk"), rec(15*time.Minute, "x"), Live, "live on desk, record 15m old"},
		{"exactly 15m omits", bead("alice@desk"), rec(15 * time.Minute), NoSession, "no session on desk, record 15m old"},
		{"stale lists", bead("alice@desk"), rec(16*time.Minute, "x"), Unknown, "liveness unknown, record 16m old"},
		{"stale omits", bead("alice@desk"), rec(16 * time.Minute), Unknown, "liveness unknown, record 16m old"},
		{"omits, record older than started_at", bead("alice@desk"), rec(2 * time.Hour), Unknown, "liveness unknown, record 2h old"},
		{"fresh omits, written before started_at", func() bd.Bead { b := bead("alice@desk"); b.Started = now.Add(-time.Minute); return b }(), rec(3 * time.Minute), Unknown, "liveness unknown, record 3m old"},
		{"fresh lists, written before started_at is still live", func() bd.Bead { b := bead("alice@desk"); b.Started = now.Add(-time.Minute); return b }(), rec(3*time.Minute, "x"), Live, "live on desk, record 3m old"},
		{"no record", bead("alice@desk"), nil, Unknown, "liveness unknown, no record"},
		{"other device's record", bead("alice@laptop"), rec(time.Minute, "x"), Unknown, "liveness unknown, no record"},
		{"assignee without device", bead("alice"), rec(time.Minute, "x"), Unknown, "liveness unknown"},
		{"zero started_at omits", func() bd.Bead { b := bead("alice@desk"); b.Started = time.Time{}; return b }(), rec(time.Minute), Unknown, "liveness unknown, record 1m old"},
	}
	for _, c := range cases {
		r := Reading(c.b, c.records, now)
		if r.State != c.want || r.Text() != c.wantText {
			t.Errorf("%s: got %v %q, want %v %q", c.name, r.State, r.Text(), c.want, c.wantText)
		}
	}
}

func TestReadParsesRows(t *testing.T) {
	orig := query
	t.Cleanup(func() { query = orig })
	query = func(string) ([][]string, error) {
		return [][]string{{"desk", "2026-12-10 11:57:00.250000", `["a","b"]`}, {"bad", "x", "y"}}, nil
	}
	got, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	r := got["desk"]
	if len(got) != 1 || len(r.Claims) != 2 || !r.WrittenAt.Equal(time.Date(2026, 12, 10, 11, 57, 0, 250000000, time.UTC)) {
		t.Errorf("got %+v", got)
	}
}

func TestReadMissingTableIsEmpty(t *testing.T) {
	orig := query
	t.Cleanup(func() { query = orig })
	query = func(string) ([][]string, error) { return nil, errTable("table not found: mugicrew_liveness") }
	got, err := Read()
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

type errTable string

func (e errTable) Error() string { return string(e) }

func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Hour)
	b := func(assignee string) bd.Bead {
		return bd.Bead{ID: "x", Status: "in_progress", Assignee: assignee, Started: started}
	}
	written := now.Add(-3 * time.Minute)
	rec := func(w time.Time, claims []string, dead map[string]time.Time) Record {
		return Record{Device: "desk", WrittenAt: w, Claims: claims, DeadSince: dead}
	}
	since := func(d time.Duration) map[string]time.Time { return map[string]time.Time{"x": written.Add(-d)} }
	cases := []struct {
		name    string
		b       bd.Bead
		rec     Record
		due     bool
		deadFor time.Duration
	}{
		{"at T", b("a@desk"), rec(written, nil, since(ReleaseAfter)), true, ReleaseAfter},
		{"above T", b("a@desk"), rec(written, nil, since(time.Hour)), true, time.Hour},
		{"below T", b("a@desk"), rec(written, nil, since(ReleaseAfter-time.Second)), false, ReleaseAfter - time.Second},
		{"stale record", b("a@desk"), rec(now.Add(-FreshFor-time.Minute), nil, since(time.Hour)), false, 0},
		{"id listed live", b("a@desk"), rec(written, []string{"x"}, since(time.Hour)), false, 0},
		{"id omitted", b("a@desk"), rec(written, []string{"y"}, since(time.Hour)), true, time.Hour},
		{"written before started_at", func() bd.Bead { x := b("a@desk"); x.Started = now; return x }(), rec(written, nil, since(time.Hour)), false, 0},
		{"written after started_at", b("a@desk"), rec(written, nil, since(time.Hour)), true, time.Hour},
		{"dead_since absent", b("a@desk"), rec(written, nil, nil), false, 0},
		{"entry for another claim", b("a@desk"), rec(written, nil, map[string]time.Time{"y": written.Add(-time.Hour)}), false, 0},
		{"no @device", b("alice"), rec(written, nil, since(time.Hour)), false, 0},
		{"other device", b("a@laptop"), rec(written, nil, since(time.Hour)), false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			due, dur := Due(c.b, c.rec, now)
			if due != c.due || dur != c.deadFor {
				t.Fatalf("got %v %v, want %v %v", due, dur, c.due, c.deadFor)
			}
		})
	}
}

func TestReadParsesDeadSince(t *testing.T) {
	orig := query
	t.Cleanup(func() { query = orig })
	row := func(dev, dead string) []string {
		return []string{dev, "2026-12-10 11:57:00.250000", `[]`, dead}
	}
	query = func(string) ([][]string, error) {
		return [][]string{
			row("with", `{"x":"2026-12-10T11:00:00Z","bad":"nope"}`),
			row("null", ""),
			row("nilcell", "<nil>"),
			row("malformed", `{"x":`),
		}, nil
	}
	got, err := Read()
	if err != nil || len(got) != 4 {
		t.Fatalf("got %v %v", got, err)
	}
	if d := got["with"].DeadSince; len(d) != 1 || !d["x"].Equal(time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("with: %v", d)
	}
	for _, dev := range []string{"null", "nilcell", "malformed"} {
		if len(got[dev].DeadSince) != 0 {
			t.Errorf("%s: %v", dev, got[dev].DeadSince)
		}
	}
}

func TestReadFallsBackWhenTheColumnIsAbsent(t *testing.T) {
	orig := query
	t.Cleanup(func() { query = orig })
	query = func(q string) ([][]string, error) {
		if strings.Contains(q, "dead_since") {
			return nil, errTable("column \"dead_since\" could not be found in any table in scope")
		}
		return [][]string{{"desk", "2026-12-10 11:57:00.250000", `["a"]`}}, nil
	}
	got, err := Read()
	if err != nil || len(got["desk"].Claims) != 1 || got["desk"].DeadSince != nil {
		t.Fatalf("got %v %v", got, err)
	}
}
