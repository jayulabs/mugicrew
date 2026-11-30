package bd

import (
	"slices"
	"testing"
	"time"

	"jayulabs.org/mugicrew/contract"
)

// The cli answers the skeleton with one flat bd sql, parsed into edges and beads.
func TestCLISkeletonIsOneFlatSQL(t *testing.T) {
	orun := run
	t.Cleanup(func() { run = orun })
	var calls [][]string
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		return "t,a,b,c,d,e,f,g\n" +
			"e,mc-1.1,mc-1,parent-child,,,,\n" +
			"b,mc-1,kind:chart,closed,epic,2026-11-01 10:00:00,2026-11-02 11:30:00,\"landed: x, y\"\n" +
			"b,mc-2,,open,task,2026-11-01 10:00:00,,\n", nil
	}
	sk, err := (cli{}).Skeleton()
	if err != nil || len(calls) != 1 || calls[0][0] != "sql" {
		t.Fatalf("Skeleton = %+v, %v, calls %v", sk, err, calls)
	}
	if !slices.Equal(sk.Edges, []SkeletonEdge{{"mc-1.1", "mc-1", "parent-child"}}) || len(sk.Beads) != 2 {
		t.Fatalf("skeleton = %+v", sk)
	}
	b := sk.Beads[0]
	if b.Kind != contract.KindChart || b.Status != "closed" || b.Type != "epic" || b.CloseReason != "landed: x, y" ||
		!b.Created.Equal(time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)) || !b.Closed.Equal(time.Date(2026, 11, 2, 11, 30, 0, 0, time.UTC)) {
		t.Errorf("bead = %+v", b)
	}
	if o := sk.Beads[1]; o.Kind != "" || !o.Closed.IsZero() {
		t.Errorf("open bead = %+v", o)
	}
}

// fx is one bead of the default-set fixture; closedAgo is hours before the process clock.
type fx struct {
	id, kind, status, typ, reason string
	closedAgo                     int
}

func skeletonOf(beads []fx, edges ...SkeletonEdge) Skeleton {
	sk := Skeleton{Edges: edges}
	for _, b := range beads {
		sb := SkeletonBead{ID: b.id, Kind: contract.Kind(b.kind), Status: b.status, Type: b.typ, CloseReason: b.reason}
		if b.status == "closed" {
			sb.Closed = time.Now().Add(-time.Duration(b.closedAgo) * time.Hour)
		}
		sk.Beads = append(sk.Beads, sb)
	}
	return sk
}

func pc(from, to string) SkeletonEdge  { return SkeletonEdge{from, to, "parent-child"} }
func cb(from, to string) SkeletonEdge  { return SkeletonEdge{from, to, "caused-by"} }
func rel(from, to string) SkeletonEdge { return SkeletonEdge{from, to, "related"} }

func defaultIDsOver(t *testing.T, sk Skeleton) []string {
	t.Helper()
	useSkeleton(t, &skelCore{sk: sk})
	got, err := DefaultIDs()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The default set holds each of its arms, closed ones included, and nothing older.
func TestDefaultIDsOverASkeleton(t *testing.T) {
	sk := skeletonOf([]fx{
		{"open-chart", "chart", "open", "", "", 0},
		{"open-chart.1", "build", "closed", "", "", 900},
		{"open-cp", "checkpoint", "open", "", "", 0},
		{"open-cp.1", "build", "closed", "", "", 900},
		{"open-init", "initiative", "open", "", "", 0},
		{"open-init.1", "chart", "closed", "", "", 900},
		{"open-errand", "errand", "in_progress", "", "", 0},
		{"old-closed", "errand", "closed", "", "", 900},
		{"closed-init", "initiative", "closed", "", "", 900},
		{"closed-init.1", "build", "closed", "", "", 900},
		{"in-chart", "chart", "closed", "", "", 23},
		{"in-chart.1", "build", "closed", "", "", 900},
		{"in-spec", "spec", "closed", "", "", 900},
		{"out-chart", "chart", "closed", "", "", 25},
		{"out-chart.1", "build", "closed", "", "", 900},
		{"out-spec", "spec", "closed", "", "", 900},
		{"event-chart", "chart", "closed", "event", "", 1},
		{"event-chart.1", "build", "closed", "", "", 900},
		{"in-landing", "landing", "closed", "", "landed: y", 23},
		{"old-cp", "checkpoint", "closed", "", "", 900},
		{"out-landing", "landing", "closed", "", "landed: z", 25},
		{"older-cp", "checkpoint", "closed", "", "", 900},
		{"unlanded", "landing", "closed", "", "abandoned", 1},
		{"unlanded-cp", "checkpoint", "closed", "", "", 900},
		{"swept-cp", "checkpoint", "closed", "", "", 900},
		{"swept-cp.w", "mr-watch", "open", "", "", 0},
		{"quiet-cp", "checkpoint", "closed", "", "", 900},
		{"quiet-cp.w", "mr-watch", "closed", "", "", 900},
		{"open-rem", "remnant", "open", "", "", 0},
		{"rem-target", "checkpoint", "closed", "", "", 900},
		{"rem-gone", "errand", "closed", "", "", 900},
	},
		pc("open-chart.1", "open-chart"), pc("open-cp.1", "open-cp"), pc("open-init.1", "open-init"),
		pc("closed-init.1", "closed-init"), pc("in-chart.1", "in-chart"), cb("in-spec", "in-chart"),
		pc("out-chart.1", "out-chart"), cb("out-spec", "out-chart"), pc("event-chart.1", "event-chart"),
		pc("in-landing", "old-cp"), pc("out-landing", "older-cp"), pc("unlanded", "unlanded-cp"),
		pc("swept-cp.w", "swept-cp"), pc("quiet-cp.w", "quiet-cp"), rel("open-rem", "rem-target"))
	want := []string{
		"closed-init", "closed-init.1", "in-chart", "in-chart.1", "in-landing", "in-spec",
		"old-cp", "open-chart", "open-chart.1", "open-cp", "open-cp.1", "open-errand", "open-init",
		"open-init.1", "open-rem", "rem-target", "swept-cp", "swept-cp.w",
	}
	if got := defaultIDsOver(t, sk); !slices.Equal(got, want) {
		t.Errorf("default set\n got %v\nwant %v", got, want)
	}
}

// A respin's lineage rides the Remnant caused-by an open Checkpoint or Chart.
func TestDefaultIDsLoadsRespinLineage(t *testing.T) {
	sk := skeletonOf([]fx{
		{"cp", "checkpoint", "open", "", "", 0},
		{"rem", "remnant", "closed", "", "", 900},
		{"landed-cp", "checkpoint", "closed", "", "", 900},
		{"spec", "spec", "closed", "", "", 900},
		{"ch", "chart", "open", "", "", 0},
		{"chrem", "remnant", "closed", "", "", 900},
		{"landed-ch", "chart", "closed", "", "", 900},
		{"sig", "signal", "closed", "", "", 900},
		{"unrelated", "signal", "closed", "", "", 900},
	}, cb("cp", "rem"), rel("rem", "landed-cp"), cb("landed-cp", "spec"),
		cb("ch", "chrem"), pc("chrem", "landed-ch"), cb("landed-ch", "sig"))
	want := []string{"ch", "chrem", "cp", "landed-ch", "landed-cp", "rem", "sig", "spec"}
	if got := defaultIDsOver(t, sk); !slices.Equal(got, want) {
		t.Errorf("default set\n got %v\nwant %v", got, want)
	}
}

// The 24-hour windows read the process clock: a close time just inside is in, just outside is out.
func TestDefaultIDsWindowsReadTheProcessClock(t *testing.T) {
	edge := func(inside bool) []string {
		d := 24*time.Hour - time.Minute
		if !inside {
			d = 24*time.Hour + time.Minute
		}
		closed := time.Now().Add(-d)
		sk := Skeleton{
			Beads: []SkeletonBead{
				{ID: "ch", Kind: "chart", Status: "closed", Closed: closed},
				{ID: "ch.1", Kind: "build", Status: "closed", Closed: closed.Add(-time.Hour * 900)},
				{ID: "ld", Kind: "landing", Status: "closed", CloseReason: "landed: z", Closed: closed},
			},
			Edges: []SkeletonEdge{pc("ch.1", "ch")},
		}
		return defaultIDsOver(t, sk)
	}
	if got := edge(true); !slices.Equal(got, []string{"ch", "ch.1", "ld"}) {
		t.Errorf("inside the window = %v", got)
	}
	if got := edge(false); len(got) != 0 {
		t.Errorf("outside the window = %v", got)
	}
	// A pinned clock moves the edge with it: the same close time is outside a later "now".
	closed := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sk := Skeleton{Beads: []SkeletonBead{{ID: "ch", Kind: "chart", Status: "closed", Closed: closed}}}
	if got := defaultIDsOf(sk, closed.Add(23*time.Hour)); !slices.Equal(got, []string{"ch"}) {
		t.Errorf("23 h on = %v", got)
	}
	if got := defaultIDsOf(sk, closed.Add(25*time.Hour)); len(got) != 0 {
		t.Errorf("25 h on = %v", got)
	}
}

func TestKindsReadsTheSkeleton(t *testing.T) {
	useSkeleton(t, &skelCore{sk: Skeleton{Beads: []SkeletonBead{{ID: "mc-1", Kind: "build"}, {ID: "mc-1.2", Kind: "chart"}, {ID: "plain"}}}})
	ks, err := Kinds()
	if err != nil || ks["mc-1"] != contract.KindBuild || ks["mc-1.2"] != contract.KindChart || len(ks) != 2 {
		t.Fatalf("Kinds = %v, %v", ks, err)
	}
}

func TestLoadLineageReadsTheSkeleton(t *testing.T) {
	useSkeleton(t, &skelCore{sk: Skeleton{
		Beads: []SkeletonBead{{ID: "ch", Kind: "chart"}, {ID: "ch.1", Kind: "build"}},
		Edges: []SkeletonEdge{pc("ch.1", "ch"), {"ch.1", "x", "discovered-from"}},
	}})
	l, err := LoadLineage()
	if err != nil || !slices.Equal(l.Subtree("ch"), []string{"ch", "ch.1"}) {
		t.Fatalf("LoadLineage subtree = %v, %v", l, err)
	}
}
