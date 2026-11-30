package bd_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// scratchRepo enters a fresh git repo, where the land lock lives.
func scratchRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(dir)
}

func foreignLand() *git.ForeignLanding {
	return &git.ForeignLanding{Trailer: "Checkpoint: x", Ours: "a", Theirs: "b", Sha: "f00d"}
}

// stubSpawn swaps the create seam for fn and restores it.
func stubSpawn(t *testing.T, fn func(container, key, title, body, raiser string, s bd.Serializer) (string, bool, error)) {
	t.Helper()
	o := bd.SpawnBlockingErrand
	t.Cleanup(func() { bd.SpawnBlockingErrand = o })
	bd.SpawnBlockingErrand = fn
}

// holdsOf is the open foreign-land hold Errands blocking id.
func holdsOf(t *testing.T, id string) []bd.Bead {
	t.Helper()
	open, err := bd.OpenBlockersOfKind(id, contract.KindErrand)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(open, func(b bd.Bead) bool { return !strings.Contains(b.Description, "Foreign: f00d\n") })
}

// A nested container's foreign-land hold names whose mainline holds it; a Workspace one doesn't.
func TestHoldForeignNamesTheNestedContext(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	var body string
	stubSpawn(t, func(_, _, _, b, _ string, _ bd.Serializer) (string, bool, error) { body = b; return "t", true, nil })
	bd.HoldForeign(bd.Bead{ID: "cp", Labels: []string{"context:kid", "repo:kid"}}, foreignLand())
	if !strings.HasPrefix(body, `Mainline of context kid holds "Checkpoint: x"`) {
		t.Errorf("nested body = %q", body)
	}
	bd.HoldForeign(bd.Bead{ID: "cp"}, foreignLand())
	if !strings.HasPrefix(body, `Mainline holds "Checkpoint: x"`) {
		t.Errorf("workspace body = %q", body)
	}
}

// The foreign-land hold Errand body (Spec D8): lead, the Foreign: key line whole before
// ## Steps, then the three steps with markers and the probe Check, and no Fix: line.
func TestHoldForeignBodyCarriesSteps(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	var body string
	stubSpawn(t, func(_, _, _, b, _ string, _ bd.Serializer) (string, bool, error) { body = b; return "t", true, nil })
	bd.HoldForeign(bd.Bead{ID: "cp", Kind: "checkpoint"}, foreignLand())
	lines := strings.Split(body, "\n")
	idx := func(want string) int { return slices.Index(lines, want) }
	key, steps := idx("Foreign: f00d"), idx("## Steps")
	if !(key > 0 && steps > key && idx("Graph (theirs): b") > 0 && idx("Graph (ours): a") > 0) {
		t.Fatalf("layout wrong (key %d steps %d) in %q", key, steps, body)
	}
	for _, want := range []string{
		"1. Close the merge request",
		"[irreversible]",
		"Check: `mugicrew probe mr --branch checkpoint/cp` prints `none`.",
		"Do: run `mugicrew loop stop`.",
		"Ask: is the loop stopped?",
		"Ask: will you run the rename, the branch re-cuts and the loop restart after this Errand closes?",
		"`bd rename-prefix`",
		"`mugicrew probe foreign`",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q lacks %q", body, want)
		}
	}
	if strings.Contains(body, "Fix:") {
		t.Errorf("body %q carries a Fix: line", body)
	}
}

// A nested container's foreign-land body names its context on the probe foreign hint.
func TestHoldForeignNestedHintsContext(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	var body string
	stubSpawn(t, func(_, _, _, b, _ string, _ bd.Serializer) (string, bool, error) { body = b; return "t", true, nil })
	bd.HoldForeign(bd.Bead{ID: "cp", Kind: "checkpoint", Labels: []string{"context:nest", "repo:nest"}}, foreignLand())
	if !strings.Contains(body, "`mugicrew probe foreign --context nest`") {
		t.Errorf("body %q lacks the --context hint", body)
	}
}

// Spec D2: HoldForeign returns the refusal on the call that files the Errand and nil once it exists.
func TestHoldForeignReturnsNilOnceAlreadyFiled(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	created := true
	stubSpawn(t, func(_, _, _, _, raiser string, _ bd.Serializer) (string, bool, error) {
		if raiser != "" {
			t.Errorf("HoldForeign passed raiser %q, want none", raiser)
		}
		c := created
		created = false
		return "t", c, nil
	})
	f := foreignLand()
	if err := bd.HoldForeign(bd.Bead{ID: "cp"}, f); err != error(f) {
		t.Fatalf("first call = %v, want the refusal", err)
	}
	if err := bd.HoldForeign(bd.Bead{ID: "cp"}, f); err != nil {
		t.Fatalf("second call = %v, want nil", err)
	}
}

// The create carries a live land token: the fake refuses (and fails the test on) any create
// without one, and the hold is filed once, returning the refusal.
func TestHoldForeignCreateCarriesALiveLandToken(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	var seen bd.Serializer
	o := bd.SpawnBlockingErrandUnder
	stubSpawn(t, func(c, k, ti, b, r string, s bd.Serializer) (string, bool, error) {
		seen = s
		if l, ok := s.(bd.LockSer); !ok || !l.Live() || l.Name != "land" {
			t.Errorf("create ran under %#v, want the live land token", s)
		}
		return o(c, k, ti, b, r, s)
	})
	f := foreignLand()
	if err := bd.HoldForeign(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint}, f); err != error(f) {
		t.Fatalf("HoldForeign = %v, want the refusal", err)
	}
	if seen == nil {
		t.Fatal("no create reached the seam")
	}
	if n := len(holdsOf(t, "cp")); n != 1 {
		t.Errorf("%d hold Errands, want 1", n)
	}
}

// The read inside the lock decides: a hold filed after the unlocked read is found.
func TestHoldForeignRereadsInsideTheLock(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"}))
	t.Cleanup(bd.SetBetweenHoldReads(func() {
		if _, made, err := bd.SpawnBlockingErrandUnder("cp", "Foreign: f00d\n", "rival", "Foreign: f00d\n", "", bd.UnderClaim("cp")); err != nil || !made {
			t.Errorf("rival hold = made %v, %v", made, err)
		}
	}))
	if err := bd.HoldForeign(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint}, foreignLand()); err != nil {
		t.Fatalf("HoldForeign = %v, want nil: the competing hold decides", err)
	}
	if n := len(holdsOf(t, "cp")); n != 1 {
		t.Errorf("%d hold Errands, want 1", n)
	}
}

// An existing hold returns nil without the land lock, even while another holder has it.
func TestHoldForeignExistingHoldTakesNoLock(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"}))
	if _, made, err := bd.SpawnBlockingErrandUnder("cp", "Foreign: f00d\n", "hold", "Foreign: f00d\n", "", bd.UnderClaim("cp")); err != nil || !made {
		t.Fatalf("seed = made %v, %v", made, err)
	}
	t.Cleanup(git.SetLandLockTimeout(50 * time.Millisecond))
	err := bd.WithLandLock(func(bd.Serializer) error {
		return bd.HoldForeign(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint}, foreignLand())
	})
	if err != nil {
		t.Fatalf("HoldForeign with the lock held elsewhere = %v, want nil", err)
	}
}

// A land-lock timeout is the filing error and creates nothing.
func TestHoldForeignLockTimeoutIsTheError(t *testing.T) {
	scratchRepo(t)
	bdtest.New(t, bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"})
	t.Cleanup(git.SetLandLockTimeout(50 * time.Millisecond))
	f := foreignLand()
	var got error
	if err := bd.WithLandLock(func(bd.Serializer) error {
		got = bd.HoldForeign(bd.Bead{ID: "cp", Kind: contract.KindCheckpoint}, f)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got == nil || got == error(f) {
		t.Fatalf("HoldForeign = %v, want the lock timeout", got)
	}
	if n := len(holdsOf(t, "cp")); n != 0 {
		t.Errorf("%d hold Errands after a timeout, want none", n)
	}
}
