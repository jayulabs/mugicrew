package bd_test

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// A Chart's Remnant is a child of the Chart (no related edge), a Checkpoint's stays
// unparented and related; both lookups resolve each way and a second spawn is a no-op
// (ADR 0434 point 1).
func TestSpawnRemnantIfAbsentByContainerKind(t *testing.T) {
	f := bdtest.New(t,
		bdtest.Claimed(bd.Bead{ID: "t-ch", Kind: contract.KindChart, Container: true, Title: "A Chart", Labels: []string{"kind:chart"}}),
		bdtest.Claimed(bd.Bead{ID: "t-cp", Kind: contract.KindCheckpoint, Container: true, Title: "A Checkpoint", Labels: []string{"kind:checkpoint"}}),
		bd.Bead{ID: "t-land", Kind: contract.KindLanding, Status: "closed", Labels: []string{"kind:landing"}},
	)
	for _, tc := range []struct {
		container, parent string
		related           []string
	}{
		{"t-ch", "t-ch", nil},
		{"t-cp", "", []string{"t-cp"}},
	} {
		c := f.Bead(tc.container)
		rem, created, err := bd.SpawnRemnantIfAbsent(c, "Remnant of "+c.Title, "body", "t-land", bd.UnderClaim(c.ID))
		if err != nil || !created {
			t.Fatalf("%s: spawn = %v, %v", tc.container, created, err)
		}
		got := f.Bead(rem.ID)
		if got.Kind != contract.KindRemnant || got.Parent != tc.parent || !slices.Equal(got.Related, tc.related) ||
			!slices.Equal(got.DiscoveredFrom, []string{"t-land"}) || slices.Contains(got.Labels, "kind:chart") {
			t.Errorf("%s: remnant = %+v", tc.container, got)
		}
		again, created, err := bd.SpawnRemnantIfAbsent(c, "Remnant of "+c.Title, "body", "t-land", bd.UnderClaim(c.ID))
		if err != nil || created || again.ID != rem.ID {
			t.Errorf("%s: second spawn = %q, %v, %v", tc.container, again.ID, created, err)
		}
		if of, ok, err := bd.RemnantOf(tc.container); err != nil || !ok || of.ID != rem.ID {
			t.Errorf("%s: RemnantOf = %q, %v, %v", tc.container, of.ID, ok, err)
		}
		if landed, ok, err := bd.RemnantLanded(rem.ID); err != nil || !ok || landed != tc.container {
			t.Errorf("%s: RemnantLanded = %q, %v, %v", tc.container, landed, ok, err)
		}
	}
}
