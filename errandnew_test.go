package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

// errandGraph seeds an Initiative with a Checkpoint and an open member Errand.
func errandGraph(t *testing.T) *bdtest.Fake {
	t.Helper()
	return bdtest.New(t,
		bd.Bead{ID: "init", Kind: contract.KindInitiative, Status: "open", Title: "Init", Container: true},
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Title: "CP", Parent: "init", Container: true},
		bd.Bead{ID: "later", Kind: contract.KindErrand, Status: "open", Title: "Later", Parent: "init"},
		bd.Bead{ID: "me", Kind: contract.KindBuild, Status: "in_progress", Title: "Me", Parent: "cp"},
		bd.Bead{ID: "other", Kind: contract.KindErrand, Status: "open", Title: "Other", Parent: "init"},
	)
}

// errand new files the Errand born as a Draft of the filer, with discovered-from, every --after as a
// blocked-by and every --before as a blocks edge, and prints the id then the placement line.
func TestErrandNewFilesTheBeadWithEveryEdge(t *testing.T) {
	f := errandGraph(t)
	var out bytes.Buffer
	err := runErrandNew([]string{"--drafted-by", "me", "--after", "cp", "--after", "other", "--before", "later", "--title", "T", "--description", "D"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	b := filedOffshoot(t, f)
	if out.String() != b.ID+"\nInitiative: Init\n" {
		t.Errorf("stdout %q", out.String())
	}
	if b.Kind != contract.KindErrand || b.Parent != "init" || b.Status != "deferred" || !slices.Contains(b.Labels, "drafted-by:me") || b.Title != "T" || b.Description != "D\nInitiative: Init" {
		t.Errorf("filed %+v", b)
	}
	if heldType(t, f, b.ID, "me") != "discovered-from" {
		t.Error("no discovered-from edge to the filer")
	}
	for _, id := range []string{"cp", "other"} {
		if heldType(t, f, b.ID, id) != "blocks" {
			t.Errorf("no blocked-by edge to %s", id)
		}
	}
	if heldType(t, f, "later", b.ID) != "blocks" {
		t.Error("later is not blocked by the new Errand")
	}
}

// Born outside, the Errand still prints its placement line.
func TestErrandNewOutsidePrintsIDThenPlacement(t *testing.T) {
	f := errandGraph(t)
	var out bytes.Buffer
	if err := runErrandNew([]string{"--drafted-by", "me", "--after", "cp", "--outside", "--title", "T", "--description", "D"}, &out); err != nil {
		t.Fatal(err)
	}
	b := filedOffshoot(t, f)
	if out.String() != b.ID+"\nInitiative: outside (kept outside)\n" || b.Parent != "" {
		t.Errorf("stdout %q, parent %q", out.String(), b.Parent)
	}
}

// --drafted-by, --title and --description are required; stray arguments are refused.
func TestErrandNewRequiresFlags(t *testing.T) {
	for _, argv := range [][]string{
		{"--title", "T", "--description", "D"},
		{"--drafted-by", "me", "--description", "D"},
		{"--drafted-by", "me", "--title", "T"},
		{"--drafted-by", "me", "--title", "T", "--description", "D", "extra"},
	} {
		f := errandGraph(t)
		var out bytes.Buffer
		if err := runErrandNew(argv, &out); err == nil || out.Len() != 0 || len(f.CreatedByRun()) != 0 {
			t.Errorf("runErrandNew(%v) = %v, stdout %q; want a usage refusal", argv, err, out.String())
		}
	}
}

// A refused edge surfaces bd's reason as the error, prints nothing and files nothing.
func TestErrandNewRefusedEdge(t *testing.T) {
	f := errandGraph(t)
	var out bytes.Buffer
	err := runErrandNew([]string{"--drafted-by", "me", "--after", "ghost", "--title", "T", "--description", "D"}, &out)
	if err == nil || out.Len() != 0 || len(f.CreatedByRun()) != 0 {
		t.Errorf("runErrandNew = %v, stdout %q, %d filed; want an error and nothing filed", err, out.String(), len(f.CreatedByRun()))
	}
}

func TestTaskVerbRefusesAndNamesErrandNew(t *testing.T) {
	f := errandGraph(t)
	for _, argv := range [][]string{{}, {"new", "--drafted-by", "b", "--title", "t", "--description", "d"}} {
		err := runRetiredTask(argv)
		if err == nil || !strings.Contains(err.Error(), "mugicrew errand new") {
			t.Errorf("task %v: err = %v, want a refusal naming mugicrew errand new", argv, err)
		}
	}
	if len(f.CreatedByRun()) != 0 {
		t.Error("the retired task verb filed an Errand")
	}
}

// --on files the Errand carrying checkpoint:<id>, with the ordering placement as without it.
func TestErrandNewOnBindsWithoutEdges(t *testing.T) {
	f := errandGraph(t)
	var out bytes.Buffer
	if err := runErrandNew([]string{"--drafted-by", "me", "--on", "cp", "--before", "later", "--title", "T", "--description", "D"}, &out); err != nil {
		t.Fatal(err)
	}
	b := filedOffshoot(t, f)
	if !slices.Contains(b.Labels, "checkpoint:cp") || !slices.Contains(b.Labels, "drafted-by:me") || b.Parent != "init" {
		t.Errorf("filed %+v", b)
	}
	if heldType(t, f, b.ID, "cp") == "blocks" || strings.Contains(b.Description, "checkpoint") {
		t.Error("the binding became an edge or leaked into the body")
	}
}

// --on naming a non-Checkpoint, a closed Checkpoint or an unknown id is refused and files nothing.
func TestErrandNewOnRefused(t *testing.T) {
	for _, on := range []string{"me", "other", "ghost"} {
		f := errandGraph(t)
		var out bytes.Buffer
		err := runErrandNew([]string{"--drafted-by", "me", "--on", on, "--title", "T", "--description", "D"}, &out)
		if err == nil || !strings.Contains(err.Error(), on) || len(f.CreatedByRun()) != 0 {
			t.Errorf("--on %s: err = %v, %d filed", on, err, len(f.CreatedByRun()))
		}
	}
}
