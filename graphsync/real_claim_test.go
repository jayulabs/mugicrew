package graphsync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bdpkg "jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/peerliveness"
)

// realClaim is bd's own CAS, which claimBD wraps in these tests.
var realClaim = bdpkg.Claim

// enter points the process at this Device (its relay dir, bd actor, graph and pin) and
// returns the restore, so a Device can act inside another's cycle and hand back.
func (d *device) enter() (restore func()) {
	oc, oa, oenv := commonDir, actor, os.Getenv("BEADS_DIR")
	commonDir = func() (string, error) { return filepath.Dir(d.mugicrew), nil }
	actor = func() (string, bool) { return "me@" + d.name, false }
	os.Setenv("BEADS_DIR", d.beadsDir)
	unpin, unactor := bdpkg.PinGraph(d.beadsDir), bdpkg.PinActor("me@"+d.name)
	return func() {
		unactor()
		unpin()
		os.Setenv("BEADS_DIR", oenv)
		commonDir, actor = oc, oa
	}
}

func (d *device) syncIn(trigger string) (Outcome, Result, error) {
	defer d.enter()()
	return Sync(d.beadsDir, trigger)
}

// claim is Claim as this Device; hook(n) runs after the n-th real CAS and before the
// push, where the other Device's writes land.
func (d *device) claim(id string, hook func(n int)) (ClaimOutcome, error) {
	defer d.enter()()
	prev, n := claimBD, 0
	claimBD = func(id string) error {
		err := realClaim(id)
		n++
		if hook != nil {
			hook(n)
		}
		return err
	}
	defer func() { claimBD = prev }()
	return Claim(d.beadsDir, id, false)
}

func (d *device) row(id string) string {
	return d.scalar("select concat(status, '|', coalesce(assignee, ''), '|', title) from issues where id = " + fmt.Sprintf("'%s'", id))
}

func (d *device) mustSync(trigger string) {
	d.t.Helper()
	if out, _, err := d.syncIn(trigger); out != Synced || err != nil {
		d.t.Fatalf("%s sync: %v %v", d.name, out, err)
	}
}

// seeded is a task both Devices hold, open.
func seeded(t *testing.T, title string) (a, b *device, id string) {
	a, b = twoDevices(t)
	a.bd("create", title, "--type", "task", "-q")
	a.mustSync("cli")
	b.mustSync("timer")
	return a, b, a.id(title)
}

func TestRealClaimRaceOneWinsAndTheLosersNextSyncIsClean(t *testing.T) {
	a, b, id := seeded(t, "contested")
	if out, err := a.claim(id, nil); out != ClaimWon || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	if out, err := b.claim(id, nil); out != ClaimLost || err == nil {
		t.Fatalf("B pulled A's claim in and its CAS must be refused: %v %v", out, err)
	}
	a.mustSync("timer")
	b.mustSync("timer")
	want := "in_progress|me@devA|contested"
	if a.row(id) != want || b.row(id) != want {
		t.Errorf("both Devices hold A's claim: A %q B %q", a.row(id), b.row(id))
	}
}

func TestRealClaimBehindThenLostToTheOtherDevicesClaim(t *testing.T) {
	a, b, id := seeded(t, "contested")
	a.bd("create", "mid", "--type", "task", "-q") // another session's write on A, mid-claim
	out, err := a.claim(id, func(n int) {
		if n == 1 { // B claims and pushes between A's CAS and A's push
			if o, e := b.claim(id, nil); o != ClaimWon || e != nil {
				t.Errorf("B: %v %v", o, e)
			}
		}
	})
	if out != ClaimLost || err == nil {
		t.Fatalf("A's push was behind, its retry meets B's claim: %v %v", out, err)
	}
	a.mustSync("timer")
	b.mustSync("timer")
	want := "in_progress|me@devB|contested"
	if a.row(id) != want || b.row(id) != want {
		t.Errorf("both Devices hold B's claim: A %q B %q", a.row(id), b.row(id))
	}
	if a.titles() != b.titles() || a.titles() != "contested,mid,root" {
		t.Errorf("the other session's bead reaches the other Device: A %q B %q", a.titles(), b.titles())
	}
}

func TestRealClaimBehindThreeTimesLeavesNoGhostClaim(t *testing.T) {
	a, b, id := seeded(t, "contested")
	out, err := a.claim(id, func(n int) { // unrelated writes keep beating A's push
		b.bd("create", fmt.Sprintf("noise-%d", n), "--type", "task", "-q")
		b.mustSync("timer")
	})
	var se *Error
	if out != ClaimLost || !asError(err, &se) || se.Class != "transient" {
		t.Fatalf("%v %v", out, err)
	}
	if got := a.row(id); got != "open||contested" {
		t.Errorf("the row is put back: %q", got)
	}
	a.mustSync("timer")
	b.mustSync("timer")
	if a.row(id) != "open||contested" || b.row(id) != "open||contested" {
		t.Errorf("no ghost claim on either Device: A %q B %q", a.row(id), b.row(id))
	}
}

func TestRealClaimLossPutsBackOnlyTheClaimColumnsOfAnEditedBead(t *testing.T) {
	a, b, id := seeded(t, "contested")
	out, _ := a.claim(id, func(n int) {
		if n == 1 { // another session retitles the bead mid-claim, then B's write beats the push
			a.bd("update", id, "--title", "retitled")
		}
		b.bd("create", fmt.Sprintf("noise-%d", n), "--type", "task", "-q")
		b.mustSync("timer")
	})
	if out != ClaimLost {
		t.Fatalf("%v", out)
	}
	if got := a.row(id); got != "open||retitled" {
		t.Errorf("the claim columns are back and the edit stays: %q", got)
	}
}

func TestRealClaimWonLeavesTheClaimOnTheRemote(t *testing.T) {
	a, b, id := seeded(t, "solo")
	if out, err := a.claim(id, nil); out != ClaimWon || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	b.mustSync("timer")
	if got := b.row(id); got != "in_progress|me@devA|solo" {
		t.Errorf("B reads A's claim after one plain sync: %q", got)
	}
}

// release is Release as this Device; hook runs after the real unclaim and before the push,
// where the other Device's writes land.
func (d *device) release(id, holder string, wait bool, hook func()) (ReleaseOutcome, error) {
	defer d.enter()()
	prev := releaseUnclaim
	releaseUnclaim = func(id, holder string) error {
		err := bdpkg.UnclaimFrom(id, holder)
		if hook != nil {
			hook()
		}
		return err
	}
	defer func() { releaseUnclaim = prev }()
	return Release(d.beadsDir, id, holder, wait)
}

// stranded has A claim id and publish a record that reads it not live for 20 minutes.
func stranded(t *testing.T, a *device, id string) {
	t.Helper()
	if out, err := a.claim(id, nil); out != ClaimWon || err != nil {
		t.Fatalf("A claim: %v %v", out, err)
	}
	orig := LiveClaims
	t.Cleanup(func() { LiveClaims = orig })
	LiveClaims = func() ([]string, map[string]time.Time, error) {
		return nil, map[string]time.Time{id: time.Now().Add(-time.Hour)}, nil
	}
	a.mustSync("timer") // stamps dead since = now
	a.sql("UPDATE mugicrew_liveness SET dead_since = JSON_OBJECT('" + id + "', DATE_FORMAT(UTC_TIMESTAMP() - INTERVAL 20 MINUTE, '%Y-%m-%dT%H:%i:%sZ')) WHERE device = 'devA'")
	a.mustSync("timer") // carries the older entry forward
}

func TestRealReleaseByTheOtherDeviceAndTheHoldersNextSyncIsClean(t *testing.T) {
	a, b, id := seeded(t, "stranded")
	stranded(t, a, id)
	b.mustSync("timer")
	if out, err := b.release(id, "me@devA", false, nil); out != ReleaseWon || err != nil {
		t.Fatalf("B release: %v %v", out, err)
	}
	a.mustSync("timer")
	b.mustSync("timer")
	if a.row(id) != "open||stranded" || b.row(id) != "open||stranded" {
		t.Errorf("released on both Devices: A %q B %q", a.row(id), b.row(id))
	}
}

func TestRealReleaseRacingTheHolderComingBackLosesWithNothingChanged(t *testing.T) {
	a, b, id := seeded(t, "stranded")
	stranded(t, a, id)
	b.mustSync("timer")
	LiveClaims = func() ([]string, map[string]time.Time, error) { return []string{id}, nil, nil }
	a.mustSync("timer") // A is live again before B's release pulls
	if out, err := b.release(id, "me@devA", false, nil); out != ReleaseLost || err == nil {
		t.Fatalf("B release: %v %v", out, err)
	}
	if got := b.row(id); got != "in_progress|me@devA|stranded" {
		t.Errorf("nothing changed on B: %q", got)
	}
}

func TestRealReleaseRacingAPublishThatClosedTheBeadIsNotASilentWin(t *testing.T) {
	a, b, id := seeded(t, "stranded")
	stranded(t, a, id)
	b.mustSync("timer")
	out, err := b.release(id, "me@devA", false, func() { // A closes the bead and pushes between B's CAS and push
		a.bd("close", id)
		a.mustSync("timer")
	})
	if out == ReleaseWon {
		t.Fatalf("B won over a closed bead: %v", err)
	}
	a.mustSync("timer")
	var se *Error
	if asError(err, &se) { // a classified conflict hold: the holder's close is kept, the hold names the row
		if se.Class != "conflict" {
			t.Fatalf("class %q: %v", se.Class, err)
		}
		return
	}
	b.mustSync("timer")
	if got := b.row(id); !strings.HasPrefix(got, "closed|") {
		t.Errorf("A's close stands on B: %q", got)
	}
}

// Spec mc-wuaek.26 D6 against real Dolt: B hands A's no-session claim over, and A then
// reads it as liveness unknown, not no session, until B's next cycle.
func TestRealHandoverReadsLivenessUnknownOnTheOldHolderUntilTheNewOnesNextCycle(t *testing.T) {
	a, b, id := seeded(t, "idle")
	orig := LiveClaims
	t.Cleanup(func() { LiveClaims = orig })
	LiveClaims = func() ([]string, map[string]time.Time, error) { return nil, nil, nil }
	if out, err := a.claim(id, nil); out != ClaimWon || err != nil {
		t.Fatalf("A: %v %v", out, err)
	}
	time.Sleep(1100 * time.Millisecond) // A's record must post-date the claim's second-grained started_at
	a.mustSync("timer")
	reading := func(d *device) string {
		t.Helper()
		defer d.enter()()
		bead, err := bdpkg.Show(id)
		if err != nil {
			t.Fatal(err)
		}
		recs, err := peerliveness.Read()
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s|%s", bead.Assignee, peerliveness.Reading(bead, recs, time.Now()).Text())
	}
	b.mustSync("timer")
	if got := reading(b); !strings.HasPrefix(got, "me@devA|no session on devA") {
		t.Fatalf("B reads A's claim as no session: %q", got)
	}
	time.Sleep(1100 * time.Millisecond) // B's record post-dates started_at by the CAS's own second
	out, err := func() (HandoverOutcome, error) {
		defer b.enter()()
		return Handover(b.beadsDir, id, "me@devA", true)
	}()
	if out != HandoverWon || err != nil {
		t.Fatalf("B: %v %v", out, err)
	}
	a.mustSync("timer")
	if got := reading(a); !strings.HasPrefix(got, "me@devB|liveness unknown") {
		t.Errorf("A reads the taken claim as liveness unknown: %q", got)
	}
	if want := "in_progress|me@devB|idle"; a.row(id) != want || b.row(id) != want {
		t.Errorf("both Devices hold B's claim: A %q B %q", a.row(id), b.row(id))
	}
}
