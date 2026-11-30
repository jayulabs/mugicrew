package jinbe

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

// seeded: the shared-body helper writes a bead no claim covers, so only a live land-lock
// token passes the fake; it re-reads inside the lock; it returns what it wrote.
func TestEditSharedWritesUnderTheLandLockAndRereadsInsideIt(t *testing.T) {
	g := seedJinbe(t, &jinbeSeamRec{}, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "in_progress", Description: "body"})
	g.Mutate("ws-cp", func(b *bd.Bead) { b.Status, b.Assignee = "open", "" })    // no claim covers it
	g.Mutate("ws-cp", func(b *bd.Bead) { b.Description += "\nRate limited: 5" }) // lands after the caller's read

	got, err := editShared("ws-cp", func(body string) (string, bool) { return body + "\nAnchor: a1", true })
	if err != nil {
		t.Fatalf("editShared = %v, want the write to pass under the land lock", err)
	}
	b, _ := g.Show("ws-cp")
	if want := "body\nRate limited: 5\nAnchor: a1"; b.Description != want || got != want {
		t.Errorf("body %q returned %q, want %q: the interleaved line survives and the return is what was written", b.Description, got, want)
	}
}

// An edit that declines writes nothing, and a missing bead errors.
func TestEditSharedWritesNothingOnSkip(t *testing.T) {
	g := seedJinbe(t, &jinbeSeamRec{}, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "in_progress", Description: "body"})
	got, err := editShared("ws-cp", func(string) (string, bool) { return "never", false })
	if err != nil {
		t.Fatalf("editShared = %v", err)
	}
	if b, _ := g.Show("ws-cp"); b.Description != "body" || got != "body" || strings.Contains(b.Description, "never") {
		t.Errorf("body %q returned %q, want nothing written", b.Description, got)
	}
	if _, err := editShared("ws-missing", func(b string) (string, bool) { return b, true }); err == nil {
		t.Error("editShared of a missing bead = nil, want the Show error")
	}
}
