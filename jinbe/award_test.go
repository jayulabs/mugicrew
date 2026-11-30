package jinbe

import (
	"errors"
	"reflect"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
)

const ledger = "11 file fix-a — real\n12 skip — nit\n13 fold ws-old — dup\n14 file fix-b,fix-c — two\n"

// awardedReview is whether the closed Forge Review's body carries an Awarded: line, read back
// from the graph.
func awardedReview(g *bdtest.Fake, id string) string {
	v, _ := git.ParseLine(g.Bead(id).Description, "Awarded:")
	return v
}

func ledgered(id, notes string) bd.Bead {
	b := closedReview(id, 14, 4, 5)
	b.Notes = notes
	return b
}

// awardTick runs one Landing tick over ledgered review ws-fr1 and returns the graph.
func awardTick(t *testing.T, r *jinbeSeamRec, b bd.Bead) *bdtest.Fake {
	t.Helper()
	g := forgeTickGraph(t, r, 4, b)
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestAwardsGoOnlyToFileAndFoldNotes(t *testing.T) {
	r := &jinbeSeamRec{}
	g := awardTick(t, r, ledgered("ws-fr1", ledger))
	if want := []string{"11 eyes", "13 eyes", "14 eyes"}; !reflect.DeepEqual(r.awards, want) {
		t.Errorf("awards %v, want %v (never the skip note 12)", r.awards, want)
	}
	if got := awardedReview(g, "ws-fr1"); got != "3" {
		t.Errorf("Awarded: %q, want 3 set once every award succeeded", got)
	}
}

func TestAwardedStopsReawarding(t *testing.T) {
	b := ledgered("ws-fr1", ledger)
	b.Description += "Awarded: 3\n"
	r := &jinbeSeamRec{}
	if err := forgeTick(t, r, 4, b); err != nil || len(r.awards) != 0 {
		t.Errorf("err %v awards %v, want none", err, r.awards)
	}
}

func TestAwardAlreadyThereCountsAsDone(t *testing.T) {
	r := &jinbeSeamRec{awardErrs: map[int]error{11: forge.ErrNotFound}}
	g := awardTick(t, r, ledgered("ws-fr1", ledger))
	if got := awardedReview(g, "ws-fr1"); got != "3" {
		t.Errorf("Awarded: %q, want it set despite the 404", got)
	}
}

func TestAwardFailureRetriesWithoutAwarded(t *testing.T) {
	r := &jinbeSeamRec{awardErrs: map[int]error{13: errors.New("boom")}}
	g := awardTick(t, r, ledgered("ws-fr1", ledger))
	if got := awardedReview(g, "ws-fr1"); got != "" {
		t.Errorf("Awarded: %q, want none after a failure", got)
	}
	g2 := awardTick(t, &jinbeSeamRec{}, ledgered("ws-fr1", ledger))
	if got := awardedReview(g2, "ws-fr1"); got != "3" {
		t.Errorf("retry: Awarded: %q, want it to complete", got)
	}
}

func TestAwardNotGatedByTheNotesCount(t *testing.T) {
	r := &jinbeSeamRec{}
	// count equals the closed review's Notes count: the discussions read is skipped, awards still run
	if err := forgeTick(t, r, 4, ledgered("ws-fr1", ledger)); err != nil || r.discussionsRead || len(r.awards) == 0 {
		t.Errorf("err %v read %v awards %v", err, r.discussionsRead, r.awards)
	}
}

func TestAwardRateLimitIsHeldNotRetriedPerNote(t *testing.T) {
	r := &jinbeSeamRec{awardErrs: map[int]error{11: forge.ErrRateLimited}}
	g := forgeTickGraph(t, r, 4, ledgered("ws-fr1", ledger))
	if err := reconcileLanding(g.Bead("ws-land")); err != nil {
		t.Errorf("err %v, want the 429 held by the Landing's arm", err)
	}
	if got := awardedReview(g, "ws-fr1"); got != "" || len(r.awards) != 1 {
		t.Errorf("awards %v Awarded: %q, want the first award tried and no more", r.awards, got)
	}
}
