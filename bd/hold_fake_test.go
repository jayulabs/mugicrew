package bd_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func errandsOf(f *bdtest.Fake) []bd.Bead {
	all, err := f.List(bd.Query{Label: "kind:errand", All: true})
	if err != nil {
		panic(err)
	}
	return all
}

func TestSpawnBlockingErrandOnFakeBlocksTheContainerAndIsIdempotent(t *testing.T) {
	f := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "t-cp", Kind: contract.KindCheckpoint, Status: "open"}))
	id, made, err := bd.SpawnBlockingErrandUnder("t-cp", "Foreign: abc\n", "hold", "Foreign: abc\n", "", bd.UnderClaim("t-cp"))
	if err != nil || !made {
		t.Fatalf("spawn = %q, %v, %v", id, made, err)
	}
	if got := edgeTypeHeld(t, f, "t-cp", id); got != "blocks" {
		t.Errorf("t-cp -> %s = %q, want blocks", id, got)
	}
	again, made, err := bd.SpawnBlockingErrandIfAbsent("t-cp", "Foreign: abc\n", "hold", "Foreign: abc\n", "")
	if err != nil || made || again != id {
		t.Errorf("re-run = %q, %v, %v; want %s, nothing created", again, made, err, id)
	}
	if n := len(errandsOf(f)); n != 1 {
		t.Errorf("%d Errands, want 1", n)
	}
}

func TestSpawnBlockingErrandOnFakeRefilesRelatedToTheClosedOne(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-cp", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "t-old", Kind: contract.KindErrand, Status: "closed", Description: "Foreign: abc\n", Closed: time.Now(), Labels: []string{"kind:errand"}})
	if err := bd.Blocks("t-cp", "t-old"); err != nil {
		t.Fatal(err)
	}
	id, made, err := bd.SpawnBlockingErrandIfAbsent("t-cp", "Foreign: abc\n", "hold", "Foreign: abc\n", "")
	if err != nil || !made {
		t.Fatalf("spawn = %q, %v, %v", id, made, err)
	}
	if got := edgeTypeHeld(t, f, id, "t-old"); got != "related" {
		t.Errorf("%s -> t-old = %q, want related", id, got)
	}
	if got := edgeTypeHeld(t, f, "t-cp", id); got != "blocks" {
		t.Errorf("t-cp -> %s = %q, want blocks", id, got)
	}
}

func TestSpawnBlockingErrandOnFakeRefusedCreateLeavesNoErrand(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "t-cp", Kind: contract.KindCheckpoint, Status: "open"})
	boom := errors.New("refused")
	f.FailOn("Create", "*", boom)
	_, made, err := bd.SpawnBlockingErrandIfAbsent("t-cp", "Foreign: abc\n", "hold", "Foreign: abc\n", "")
	if !errors.Is(err, boom) || made {
		t.Fatalf("spawn = %v, made %v; want the refusal", err, made)
	}
	if n := len(errandsOf(f)); n != 0 {
		t.Errorf("%d Errands after a refused create, want none", n)
	}
	if b := f.Bead("t-cp"); slices.Contains(b.BlockedBy, "bdct-1") {
		t.Errorf("container blocked by an orphan: %v", b.BlockedBy)
	}
}

func TestSpawnBlockingErrandUnderRefusedWithoutItsClaim(t *testing.T) {
	ft := &fakeT{TB: t}
	f := bdtest.New(ft, bd.Bead{ID: "t-cp", Kind: contract.KindCheckpoint, Status: "open"}) // not claimed
	_, made, err := bd.SpawnBlockingErrandUnder("t-cp", "Foreign: abc\n", "hold", "Foreign: abc\n", "", bd.UnderClaim("t-cp"))
	if err == nil || made || !ft.failed {
		t.Errorf("unclaimed hold = %v, made %v, failed %v; want a refusal", err, made, ft.failed)
	}
	if n := len(errandsOf(f)); n != 0 {
		t.Errorf("%d Errands, want none", n)
	}
}

// refusedTB records a fake's refusals instead of failing the test.
type refusedTB struct {
	testing.TB
	errs []string
}

func (r *refusedTB) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

func TestSpawnOffshootSignalTitledUnderOnFakeRefusesAnUnheldClaim(t *testing.T) {
	rec := &refusedTB{TB: t}
	f := bdtest.New(rec, bd.Bead{ID: "t-w", Kind: contract.KindBuild, Status: "open"}) // not Claimed
	_, _, err := bd.SpawnOffshootSignalTitledUnder("t-w", "Lost", "body", bd.UnderClaim("t-w"))
	if err == nil && len(rec.errs) == 0 {
		t.Fatal("an unheld UnderClaim was not refused")
	}
	if all, _ := f.List(bd.Query{Label: "kind:signal", All: true}); len(all) != 0 {
		t.Errorf("%d Signals filed under an unheld claim", len(all))
	}
}
