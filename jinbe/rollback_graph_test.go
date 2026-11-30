package jinbe

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/forge"
)

// faultT is a testing.TB that records Errorf instead of failing the test, so a test can
// watch the fake refuse a write made without the claim.
type faultT struct {
	testing.TB
	errs []string
}

func (f *faultT) Errorf(format string, args ...any) { f.errs = append(f.errs, format) }

// A successor spawn on a Rollback that is not claimed is refused by the fake: handOff files
// its successor Checkpoint under the Rollback's claim, so an unclaimed one births nothing.
func TestRollbackHandOffRefusedWithoutTheRollbacksClaim(t *testing.T) {
	ft := &faultT{TB: t}
	g := bdtest.New(ft,
		bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Status: "open", Related: []string{"ws-cp"}},
		bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "closed", CausedBy: "ws-spec"},
		bd.Bead{ID: "ws-spec", Kind: contract.KindSpec, Status: "closed"})
	cut := func(string, string) (bool, error) { return true, nil }
	seed := func(string, string) (string, error) { return "seedsha", nil }
	if _, err := handOff(g.Bead("ws-rb"), g.Bead("ws-cp"), "squashsha", "revertsha", nil, cut, seed); err == nil || len(ft.errs) == 0 {
		t.Errorf("err = %v, violations = %v, want the successor spawn refused", err, ft.errs)
	}
	if kids, _ := g.Edges("ws-rb", bd.Up, "caused-by"); len(kids) != 0 {
		t.Errorf("successors = %v, want none born unserialized", kids)
	}
}

// A Rollback closed by its pass keeps its body: the marker cleanup re-reads the bead and
// writes nothing once it is closed (ADR 0430 §2).
func TestRollbackMarkerCleanupSkipsAClosedRollback(t *testing.T) {
	body := "evidence\nRate limited: logged\n"
	g := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Description: body}))
	rb := g.Bead("ws-rb")
	g.Mutate("ws-rb", func(b *bd.Bead) { b.Status, b.CloseReason = "closed", "handed off: ws-new" })
	if err := holdRateLimited(rb, bd.UnderClaim("ws-rb"), "revert.rate_limited", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-rb").Description; got != body {
		t.Errorf("a closed Rollback's body = %q, want it unrewritten %q", got, body)
	}
}

// An open Rollback's 429 marker is written and cleared under its claim, keeping the lines
// another arm wrote since the tick began.
func TestRollbackMarkerWritesUnderTheClaim(t *testing.T) {
	g := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-rb", Kind: contract.KindRollback, Description: "evidence\n"}))
	stale := g.Bead("ws-rb")
	g.Mutate("ws-rb", func(b *bd.Bead) { b.Description += "MR: !9\n" })
	if err := holdRateLimited(stale, bd.UnderClaim("ws-rb"), "revert.rate_limited", forge.ErrRateLimited, nil); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-rb").Description; !strings.Contains(got, "MR: !9") || !strings.Contains(got, "Rate limited: logged") {
		t.Errorf("body = %q, want the marker beside the later MR: line", got)
	}
	cleared := g.Bead("ws-rb")
	if err := holdRateLimited(cleared, bd.UnderClaim("ws-rb"), "revert.rate_limited", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := g.Bead("ws-rb").Description; slices.Contains(strings.Split(got, "\n"), "Rate limited: logged") {
		t.Errorf("body = %q, want the marker cleared", got)
	}
}
