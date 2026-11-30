package bd_test

import (
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
)

func latchGraph(t *testing.T) *bdtest.Fake {
	gittest.InScratchRepo(t)
	return bdtest.New(t,
		bd.Bead{ID: "t-a", Kind: contract.KindErrand, Status: "open"},
		bd.Bead{ID: "t-b", Kind: contract.KindErrand, Status: "open"})
}

// NewLatch files under the land lock (the fake refuses a create whose token is dead) with one
// Incoming blocks edge per target, born in the one create.
func TestNewLatchFilesUnderTheLandLockBornBlockingEveryTarget(t *testing.T) {
	g := latchGraph(t)
	id, found, err := bd.NewLatch("Jira A-1 is done", "body", "jira-latch-A-1", "t-me", []string{"t-a", "t-b"})
	if err != nil || found {
		t.Fatalf("NewLatch = %q %v %v, want a fresh filing", id, found, err)
	}
	l := g.Bead(id)
	if l.Kind != contract.KindLatch || l.ExternalRef != "jira-latch-A-1" || l.Status != "deferred" {
		t.Errorf("latch = %+v", l)
	}
	for _, target := range []string{"t-a", "t-b"} {
		rows, _ := g.Edges(target, bd.Down, "blocks")
		if len(rows) != 1 || rows[0].Bead.ID != id {
			t.Errorf("%s blocked by %v, want %s", target, rows, id)
		}
	}
	for _, c := range g.Calls() {
		if strings.HasPrefix(c, "AddEdge") {
			t.Errorf("edge laid after the create: %s", c)
		}
	}
}

// A Latch another writer filed between the verb's read and the lock is found by the re-read
// inside the lock: nothing is filed, and its id returns with found.
func TestNewLatchRereadsInsideTheLockAndReturnsTheLatchFiledMeanwhile(t *testing.T) {
	g := latchGraph(t)
	g.Seed(bd.Bead{ID: "t-old", Kind: contract.KindLatch, Status: "open", ExternalRef: "jira-latch-A-1"})
	id, found, err := bd.NewLatch("Jira A-1 is done", "body", "jira-latch-A-1", "", []string{"t-a"})
	if err != nil || !found || id != "t-old" {
		t.Fatalf("NewLatch = %q %v %v, want t-old found", id, found, err)
	}
	if n := len(g.CreatedByRun()); n != 0 {
		t.Errorf("%d beads created, want none", n)
	}
	if rows, _ := g.Edges("t-a", bd.Down, "blocks"); len(rows) != 0 {
		t.Errorf("t-a blocked by %v: the caller lays edges, not NewLatch", rows)
	}
}

// A land held past the lock's timeout is an ordinary error, and nothing is filed.
func TestNewLatchReportsALandLockTimeout(t *testing.T) {
	g := latchGraph(t)
	t.Cleanup(git.SetLandLockTimeout(50 * time.Millisecond))
	var err error
	if herr := bd.WithLandLock(func(bd.Serializer) error {
		_, _, err = bd.NewLatch("t", "b", "jira-latch-A-1", "", []string{"t-a"})
		return nil
	}); herr != nil {
		t.Fatal(herr)
	}
	if err == nil || len(g.CreatedByRun()) != 0 {
		t.Errorf("err = %v, created %d, want a timeout and nothing filed", err, len(g.CreatedByRun()))
	}
}
