package bd

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/contract"
)

// serFormCore is a Core fake for the Serializer-taking forms: it records creates and
// field writes, and answers every Edges read with found.
type serFormCore struct {
	Core
	found   []EdgeRow
	creates []CreateSpec
	writes  []string
}

func (c *serFormCore) Edges(string, Dir, string) ([]EdgeRow, error) { return c.found, nil }

func (c *serFormCore) Create(spec CreateSpec) (string, error) {
	c.creates = append(c.creates, spec)
	return "new", nil
}

func (c *serFormCore) Show(id string) (Bead, error) {
	return Bead{ID: id, Kind: contract.KindRemnant}, nil
}

func (c *serFormCore) SetField(id string, f Field, value string, _ Serializer) error {
	c.writes = append(c.writes, id+"="+value)
	return nil
}

func useSerFormCore(t *testing.T, c *serFormCore) {
	t.Helper()
	old := core
	t.Cleanup(func() { core = old })
	core = c
}

func TestSpawnRemnantIfAbsentFilesOneUnderTheSerializer(t *testing.T) {
	c := &serFormCore{}
	useSerFormCore(t, c)
	s := UnderClaim("cp")
	cp := Bead{ID: "cp", Kind: contract.KindCheckpoint}
	if _, created, err := SpawnRemnantIfAbsent(cp, "Remnant: Remnant of cp", "body", "land", s); err != nil || !created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if len(c.creates) != 1 {
		t.Fatalf("%d creates, want 1", len(c.creates))
	}
	spec := c.creates[0]
	wantDeps := []Edge{{Type: "related", To: "cp"}, {Type: "discovered-from", To: "land"}}
	if !slices.Equal(spec.Deps, wantDeps) || spec.Parent != "" || spec.Priority != nil || spec.Deferred ||
		!spec.NoInherit || !slices.Equal(spec.Labels, []string{"kind:remnant"}) ||
		spec.Title != "Remnant of cp" || spec.Description != "body" || spec.Serializer != s {
		t.Errorf("spec = %+v", spec)
	}

	// With the Remnant already related to the container, a second call files none.
	c.found = []EdgeRow{{Bead: Bead{ID: "rem", Kind: contract.KindRemnant}, Type: "related"}}
	if b, created, err := SpawnRemnantIfAbsent(cp, "Remnant of cp", "body", "", s); err != nil || created || b.ID != "rem" || len(c.creates) != 1 {
		t.Errorf("second call = %v, %v, %v with %d creates", b.ID, created, err, len(c.creates))
	}
}

func TestSpawnRemnantWithoutLandingHasOnlyRelated(t *testing.T) {
	c := &serFormCore{}
	useSerFormCore(t, c)
	if _, _, err := SpawnRemnantIfAbsent(Bead{ID: "cp"}, "R", "b", "", UnderClaim("cp")); err != nil {
		t.Fatal(err)
	}
	if got := c.creates[0].Deps; !slices.Equal(got, []Edge{{Type: "related", To: "cp"}}) {
		t.Errorf("Deps = %v", got)
	}
}

func TestSetLineIfUnsetWritesOnlyWhenUnset(t *testing.T) {
	c := &serFormCore{}
	useSerFormCore(t, c)
	s := UnderClaim("x")
	got, err := SetLineIfUnset("x", "title\n", "Anchor:", "Anchor: abc", s)
	if err != nil || got != "title\nAnchor: abc\n" || len(c.writes) != 1 || c.writes[0] != "x="+got {
		t.Fatalf("absent: body %q err %v writes %q", got, err, c.writes)
	}
	c.writes = nil
	got, err = SetLineIfUnset("x", "title\nAnchor: old\n", "Anchor:", "Anchor: new", s)
	if err != nil || got != "title\nAnchor: old\n" || len(c.writes) != 0 {
		t.Errorf("present: body %q err %v writes %q", got, err, c.writes)
	}
}

func TestSpawnOffshootSignalTitledUnderDedupesOnTitleAndCarriesSerializer(t *testing.T) {
	beads := map[string]Bead{"c": {ID: "c", Kind: contract.KindBuild, Title: "C"}}
	existing := []Bead{{ID: "old", Kind: contract.KindSignal, Title: "Lost"}}
	s := UnderClaim("c")
	creates := useLoopCore(t, loopCore{beads: beads, found: existing})
	if id, created, err := SpawnOffshootSignalTitledUnder("c", "Lost", "b", s); err != nil || created || id != "old" || len(*creates) != 0 {
		t.Errorf("same title = %q, %v, %v, %d creates", id, created, err, len(*creates))
	}
	if _, created, err := SpawnOffshootSignalTitledUnder("c", "Other", "b", s); err != nil || !created || len(*creates) != 1 || (*creates)[0].Serializer != s {
		t.Errorf("other title: created=%v err=%v creates=%v", created, err, *creates)
	}
}
