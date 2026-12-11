package bdtest_test

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

func TestFloorReadsAnswerEmpty(t *testing.T) {
	t.Cleanup(bd.Use(bdtest.Floor()))
	if got, err := bdtest.Floor().List(bd.Query{}); err != nil || len(got) != 0 {
		t.Errorf("List = %v, %v; want empty", got, err)
	}
	if got, err := bd.Ready(); err != nil || len(got) != 0 {
		t.Errorf("Ready = %v, %v; want empty", got, err)
	}
	if got, err := bd.SearchClosed("x"); err != nil || len(got) != 0 {
		t.Errorf("search = %v, %v; want empty", got, err)
	}
	if _, err := bd.Show("t-a"); !bd.IsNotFound(err) {
		t.Errorf("Show = %v, want not found", err)
	}
}

func TestFloorWritesNameTheRig(t *testing.T) {
	t.Cleanup(bd.Use(bdtest.Floor()))
	c := bdtest.Floor()
	writes := map[string]error{
		"AddEdge":  c.AddEdge("a", "b", "blocks"),
		"Close":    c.Close([]string{"a"}, "r", false),
		"Undefer":  c.Undefer([]string{"a"}),
		"Comment":  c.AddComment("a", "x"),
		"SetField": c.SetField("a", bd.TitleField, "x", nil),
		"Batch":    c.Batch(nil),
	}
	_, writes["Create"] = c.Create(bd.CreateSpec{})
	for verb, err := range writes {
		if err == nil || !strings.Contains(err.Error(), bdtest.FloorName) {
			t.Errorf("%s = %v, want an error naming %q", verb, err, bdtest.FloorName)
		}
	}
}

func TestReplaceLeavesExactlyTheGivenBeads(t *testing.T) {
	boom := errors.New("boom")
	f := bdtest.New(t, bd.Bead{ID: "t-a", Status: "open"}, bd.Bead{ID: "t-b", Status: "open"})
	if err := f.AddComment("t-a", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := f.Supersede("t-a", "t-b"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Create(bd.CreateSpec{Title: "made"}); err != nil {
		t.Fatal(err)
	}
	f.FailOn("Show", "t-zz", boom)
	calls := len(f.Calls())

	f.Replace(bd.Bead{ID: "t-a", Status: "open"}, bd.Bead{ID: "t-c", Status: "open"})

	got, _ := f.List(bd.Query{All: true})
	var ids []string
	for _, b := range got {
		ids = append(ids, b.ID)
	}
	if strings.Join(ids, ",") != "t-a,t-c" {
		t.Errorf("beads = %v, want t-a,t-c", ids)
	}
	if cs, _ := f.Comments("t-a"); len(cs) != 0 {
		t.Errorf("comments = %v, want dropped", cs)
	}
	sk, _ := f.Skeleton()
	if len(sk.Edges) != 0 {
		t.Errorf("edges = %v, want the supersedes edge dropped", sk.Edges)
	}
	if len(f.CreatedByRun()) != 0 || len(f.ClosedByRun()) != 0 {
		t.Errorf("run lists = %v, %v; want empty", f.CreatedByRun(), f.ClosedByRun())
	}
	if len(f.Calls()) < calls {
		t.Errorf("Calls shrank")
	}
	if _, err := f.Show("t-zz"); !errors.Is(err, boom) {
		t.Errorf("FailOn fault lost: %v", err)
	}
}

func TestFloorGraphDirIsSeededOrNoGraph(t *testing.T) {
	var ng *bd.NoGraphError
	if _, err := bdtest.Floor().GraphDir("/r"); !errors.As(err, &ng) {
		t.Errorf("unseeded floor GraphDir = %v, want a *bd.NoGraphError", err)
	}
	t.Cleanup(bd.Use(bdtest.FloorAt("/g/.beads")))
	if got, err := bd.GraphDir("/anywhere"); err != nil || got != "/g/.beads" {
		t.Errorf("seeded floor GraphDir = %q, %v; want /g/.beads", got, err)
	}
}

func TestFakeGraphDirAnswersTheSeededRepo(t *testing.T) {
	f := bdtest.New(t)
	var ng *bd.NoGraphError
	if _, err := bd.GraphDir("/r"); !errors.As(err, &ng) {
		t.Errorf("unseeded fake GraphDir = %v, want a *bd.NoGraphError", err)
	}
	f.SetGraphDir("/r/.beads")
	if got, err := bd.GraphDir("/r/sub"); err != nil || got != "/r/.beads" {
		t.Errorf("GraphDir(inside) = %q, %v; want /r/.beads", got, err)
	}
	if _, err := bd.GraphDir("/elsewhere"); !errors.As(err, &ng) {
		t.Errorf("GraphDir(outside) = %v, want a *bd.NoGraphError", err)
	}
	if len(f.Calls()) != 0 {
		t.Errorf("GraphDir logged calls %v, it is not a bead op", f.Calls())
	}
}
