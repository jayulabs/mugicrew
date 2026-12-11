package withdraw

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/registry"
)

type closeCall struct {
	ids    []string
	reason string
}

// seeded installs a per-test bdtest fake holding bs as bd's core, and stubs the non-bd seams
// (takeInventory, required) as graph does. The real liveness holds run under a per-test
// BEADS_DIR. The tests read what the fake holds afterwards.
func seeded(t *testing.T, bs ...bd.Bead) *bdtest.Fake {
	t.Helper()
	f := bdtest.New(t, bs...)
	stubSeams(t)
	return f
}

// stubSeams stubs the non-bd seams (takeInventory, required) and points the real liveness
// holds at a per-test BEADS_DIR.
func stubSeams(t *testing.T) {
	t.Helper()
	oi, oq := takeInventory, required
	t.Cleanup(func() { takeInventory, required = oi, oq })
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) { return Inventory{}, nil }
	required = func() bool { return false }
	t.Setenv("BEADS_DIR", t.TempDir()) // the real liveness holds
}

// closedIDs is the ids closed through f, in close order.
func closedIDs(f *bdtest.Fake) []string { return bd.IDs(f.ClosedByRun()) }

// closeBatches is each Close call through f as the ids it closed and the reason they carry,
// in call order, so a test sees the batches a withdraw closed in.
func closeBatches(f *bdtest.Fake) []closeCall {
	var out []closeCall
	for _, c := range f.Calls() {
		if ids, ok := strings.CutPrefix(c, "Close "); ok {
			batch := strings.Split(ids, ",")
			out = append(out, closeCall{batch, f.Bead(batch[0]).CloseReason})
		}
	}
	return out
}

// closedWith is the ids closed through f with exactly reason, in close order.
func closedWith(f *bdtest.Fake, reason string) []string {
	var out []string
	for _, b := range f.ClosedByRun() {
		if b.CloseReason == reason {
			out = append(out, b.ID)
		}
	}
	return out
}

// claimCalls is the claim and unclaim calls f saw, in order, as "Claim s2" or "Unclaim s2".
func claimCalls(f *bdtest.Fake) []string {
	return slices.DeleteFunc(f.Calls(), func(c string) bool {
		return !strings.HasPrefix(c, "Claim ") && !strings.HasPrefix(c, "Unclaim ")
	})
}

// writeCalls is every call f saw that is no read: a verb that wrote nothing has none.
func writeCalls(f *bdtest.Fake) []string {
	return slices.DeleteFunc(f.Calls(), func(c string) bool {
		verb, _, _ := strings.Cut(c, " ")
		return slices.Contains([]string{"Show", "List", "Ready", "Edges", "Skeleton", "Comments", "SearchClosed", "GraphDir"}, verb)
	})
}

// closeCore is f with its Close overridden: onClose runs first, and an error it returns is
// Close's own (nothing closes); nil lets f close.
type closeCore struct {
	*bdtest.Fake
	onClose func(ids []string, reason string) error
}

func (c closeCore) Close(ids []string, reason string, force bool) error {
	if err := c.onClose(ids, reason); err != nil {
		return err
	}
	return c.Fake.Close(ids, reason, force)
}

// onClose installs f behind a closeCore running hook on each Close.
func onClose(t *testing.T, f *bdtest.Fake, hook func(ids []string, reason string) error) {
	t.Helper()
	t.Cleanup(bd.Use(closeCore{f, hook}))
}

// beforeAcquire wraps the acquire seam: hook runs with each id before liveness.Acquire takes it.
func beforeAcquire(t *testing.T, hook func(id string)) {
	t.Helper()
	oa := acquire
	t.Cleanup(func() { acquire = oa })
	acquire = func(id string) (*liveness.Hold, error) { hook(id); return liveness.Acquire(id) }
}

// releasing is seeded for a test whose cancel releases a chain: bd's release reads Require
// Initiatives from the cwd's repo, so it runs from a dir that has none.
func releasing(t *testing.T, bs ...bd.Bead) *bdtest.Fake {
	t.Helper()
	f := seeded(t, bs...)
	t.Chdir(t.TempDir())
	return f
}

func b(id string, kind contract.Kind, parent string, blockedBy ...string) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: "open", Parent: parent, BlockedBy: blockedBy}
}

func fixture() []bd.Bead {
	spec := b("spec", contract.KindSpec, "in")
	cp := b("cp", contract.KindCheckpoint, "in")
	cp.CausedBy = "spec"
	return []bd.Bead{
		b("in", contract.KindInitiative, ""), spec, cp,
		b("b1", contract.KindBuild, "cp"), b("b2", contract.KindBuild, "cp", "b1"),
		b("s2", contract.KindSignal, "in"),
	}
}

func busy(ids ...string) Opts {
	return Opts{InFlight: func(x bd.Bead) bool { return slices.Contains(ids, x.ID) }}
}

// A Checkpoint whose Spec is still open withdraws both, leaves first, head last;
// the Initiative's other chain and the Initiative stay.
func TestWithdrawClosesChain(t *testing.T) {
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	res, err := Withdraw("cp", Opts{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"spec", "b1", "b2", "cp"}
	if !slices.Equal(res.Closed, want) || !slices.Equal(closedWith(f, "withdrawn"), want) || len(closedIDs(f)) != len(want) {
		t.Errorf("res %v closed %v", res, closedIDs(f))
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.done"}) {
		t.Errorf("events = %v", got)
	}
	e := (*evs)[0]
	if e.Attrs["bead"] != "cp" || e.Attrs["reason"] != "withdrawn" {
		t.Errorf("attrs = %v", e.Attrs)
	}
}

// Withdrawing an Initiative's last chain leaves it drained; cancel closes the
// rest, Initiative last, with its reason, and logs on the Initiative.
func TestCancelClosesMembersThenInitiative(t *testing.T) {
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	if _, err := Cancel("in", Opts{Why: "why"}); err != nil {
		t.Fatal(err)
	}
	if got, want := closedWith(f, "cancelled: in"), []string{"spec", "b1", "b2", "cp", "s2"}; !slices.Equal(got, want) {
		t.Errorf("members closed %v, want %v", got, want)
	}
	if got := closedWith(f, "cancelled: why"); !slices.Equal(got, []string{"in"}) || closedIDs(f)[5] != "in" {
		t.Errorf("initiative closed %v in order %v", got, closedIDs(f))
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"cancel.done"}) {
		t.Errorf("events = %v", got)
	}
}

// Cancel with a released chain closes the rest and the Initiative, releases the
// head (clears its parent) before the close, and records it on cancel.done.
func TestCancelReleasesChosenChain(t *testing.T) {
	f := releasing(t, fixture()...)
	evs := eventlogtest.Capture(t)
	res, err := Cancel("in", Opts{Why: "why", Release: []string{"cp"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := closedIDs(f); !slices.Equal(got, []string{"s2", "in"}) || !slices.Equal(res.Released, []string{"cp"}) {
		t.Errorf("closed %v res %v", got, res)
	}
	if cp := f.Bead("cp"); cp.Parent != "" || cp.Status != "open" {
		t.Errorf("released head = parent %q status %q, want a parentless open bead", cp.Parent, cp.Status)
	}
	if got := (*evs)[len(*evs)-1]; got.Name != "cancel.done" || !slices.Equal(got.Attrs["released"].([]string), []string{"cp"}) {
		t.Errorf("events = %v", *evs)
	}
}

// A released chain ordered after a closing chain refuses and writes nothing.
func TestCancelRefusesReleasedChainOrderedAfterClosing(t *testing.T) {
	g := append(fixture(), b("s3", contract.KindSignal, "in", "s2"))
	f := seeded(t, g...)
	_, err := Cancel("in", Opts{Why: "why", Release: []string{"s3"}})
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != OrderedAfter || !slices.Equal(re.Refusals[0].Beads, []string{"s3"}) {
		t.Fatalf("err = %v", err)
	}
	if w := writeCalls(f); len(w) != 0 || f.Bead("s3").Parent != "in" {
		t.Errorf("a refusal wrote: %v", w)
	}
}

// Under Require Initiatives every unclosed member is locked with the reason and
// a --release naming one refuses.
func TestCancelLockedUnderRequire(t *testing.T) {
	f := seeded(t, fixture()...)
	required = func() bool { return true }
	p, err := plan("in", fixture(), Opts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Locked) != 3 || p.Locked[0].Why != bd.ReleaseRequiredWhy(bd.Bead{ID: p.Locked[0].Head}) {
		t.Errorf("locked = %v", p.Locked)
	}
	_, err = Cancel("in", Opts{Why: "why", Release: []string{"cp"}})
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != ReleaseLocked || re.Refusals[0].Fix != bd.ReleaseRequiredWhy(bd.Bead{ID: "cp"}) {
		t.Fatalf("err = %v", err)
	}
	if w := writeCalls(f); len(w) != 0 {
		t.Errorf("a refusal wrote: %v", w)
	}
}

// --release names an unclosed member chain head of the Initiative, nothing else.
func TestReleaseRejectsNonMember(t *testing.T) {
	seeded(t, fixture()...)
	for _, h := range []string{"b1", "nope", "in"} {
		if _, err := Cancel("in", Opts{Why: "why", Release: []string{h}}); err == nil || errors.As(err, new(*RefusedError)) {
			t.Errorf("release %s: err = %v, want a plain error", h, err)
		}
	}
	if _, err := Withdraw("cp", Opts{Release: []string{"cp"}}); err == nil {
		t.Error("withdraw accepted --release")
	}
}

// A refusal writes nothing, names each blocker with its fix, and logs one
// <verb>.refused; an ordering refusal fires from a bead outside any Initiative.
func TestRefusals(t *testing.T) {
	g := append(fixture(), b("far", contract.KindSignal, "", "b1"))
	for _, c := range []struct {
		name   string
		o      Opts
		kind   RefusalKind
		blamed []string
	}{
		{"in flight", busy("b2"), InFlight, []string{"b2"}},
		{"ordered after", Opts{}, OrderedAfter, []string{"far"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := seeded(t, g...)
			evs := eventlogtest.Capture(t)
			_, err := Withdraw("cp", c.o)
			var re *RefusedError
			if !errors.As(err, &re) || re.Refusals[0].Kind != c.kind || !slices.Equal(re.Refusals[0].Beads, c.blamed) || re.Refusals[0].Fix == "" {
				t.Fatalf("err = %v", err)
			}
			if w := writeCalls(f); len(w) != 0 {
				t.Errorf("a refusal wrote %v", w)
			}
			if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.refused"}) {
				t.Errorf("events = %v", got)
			}
		})
	}
}

// A Spec's not-yet-carried dependent refuses its withdrawal.
func TestRefusesSpecDependent(t *testing.T) {
	g := []bd.Bead{b("spec", contract.KindSpec, ""), b("dep", contract.KindSignal, "", "spec")}
	seeded(t, g...)
	if _, err := Withdraw("spec", Opts{}); !errors.As(err, new(*RefusedError)) {
		t.Errorf("err = %v, want a refusal", err)
	}
}

// Anything but a chain head is a plain error, nothing written, no event.
func TestRejectsNonHead(t *testing.T) {
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	for _, id := range []string{"b1", "spec", "in", "nope"} {
		_, err := Withdraw(id, Opts{})
		if err == nil || errors.As(err, new(*RefusedError)) {
			t.Errorf("withdraw %s = %v, want a plain error", id, err)
		}
	}
	if _, err := Cancel("cp", Opts{Why: "why"}); err == nil {
		t.Error("cancel on a Checkpoint: want an error")
	}
	if w := writeCalls(f); len(w) != 0 || len(*evs) != 0 {
		t.Errorf("wrote %v, events %v", w, eventlogtest.Names(*evs))
	}
}

// PlanOf is read-only: it reports refusals and records nothing.
func TestPlanWritesNothing(t *testing.T) {
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	p, err := PlanOf("cp", busy("b1"))
	if err != nil || p.Kind != KindWithdraw || len(p.Refusals) != 1 {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	if w := writeCalls(f); len(w) != 0 || len(*evs) != 0 {
		t.Errorf("wrote %v, events %v", w, eventlogtest.Names(*evs))
	}
}

// A failed close is withdraw.failed on the head, step close, and returns the error.
func TestCloseFailure(t *testing.T) {
	f := seeded(t, fixture()...)
	boom := errors.New("boom")
	onClose(t, f, func([]string, string) error { return boom })
	evs := eventlogtest.Capture(t)
	if _, err := Withdraw("cp", Opts{}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.failed"}) || (*evs)[0].Attrs["step"] != "close" {
		t.Errorf("events = %v", *evs)
	}
}

func TestReadFailure(t *testing.T) {
	f := seeded(t)
	f.FailOn("List", "*", errors.New("down"))
	evs := eventlogtest.Capture(t)
	if _, err := Cancel("in", Opts{Why: "why"}); err == nil {
		t.Fatal("want an error")
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"cancel.failed"}) || (*evs)[0].Attrs["step"] != "read" {
		t.Errorf("events = %v", *evs)
	}
}

// A hold on a set member refuses as in flight on that bead and writes nothing.
func TestHeldMemberRefuses(t *testing.T) {
	f := seeded(t, fixture()...)
	h, err := liveness.Acquire("b2")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	evs := eventlogtest.Capture(t)
	_, err = Withdraw("cp", Opts{})
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != InFlight || !slices.Equal(re.Refusals[0].Beads, []string{"b2"}) {
		t.Fatalf("err = %v", err)
	}
	if w := writeCalls(f); len(w) != 0 {
		t.Errorf("wrote %v", w)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.refused"}) {
		t.Errorf("events = %v", got)
	}
	free(t, "spec", "b1", "cp") // the refused verb's holds are gone
}

func free(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		h, err := liveness.Acquire(id)
		if err != nil {
			t.Errorf("%s still held: %v", id, err)
			continue
		}
		h.Release()
	}
}

// While the verb is closing, a claim's Acquire on a set member fails; after, it succeeds.
func TestFenceHoldsDuringClose(t *testing.T) {
	f := seeded(t, fixture()...)
	onClose(t, f, func(ids []string, _ string) error {
		for _, id := range ids {
			if h, err := liveness.Acquire(id); err == nil {
				h.Release()
				t.Errorf("%s acquirable under the fence", id)
			}
		}
		return nil
	})
	if _, err := Withdraw("cp", Opts{}); err != nil {
		t.Fatal(err)
	}
	free(t, "spec", "b1", "b2", "cp")
}

// A CAS mismatch on the second HITL bead reverts the first to open and refuses. The mismatch
// is "in" turning up this actor's in_progress between the plan read and its claim.
func TestCASMismatchReverts(t *testing.T) {
	f := seeded(t, fixture()...)
	beforeAcquire(t, func(id string) {
		if id == "in" {
			f.Seed(bdtest.Claimed(b("in", contract.KindInitiative, "")))
		}
	})
	_, err := Cancel("in", Opts{Why: "why"})
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != InFlight || !slices.Equal(re.Refusals[0].Beads, []string{"in"}) {
		t.Fatalf("err = %v", err)
	}
	if got := claimCalls(f); !slices.Equal(got, []string{"Claim s2", "Claim in", "Unclaim s2"}) {
		t.Errorf("claims = %v", got)
	}
	if s2 := f.Bead("s2"); s2.Status != "open" || s2.Assignee != "" || len(closedIDs(f)) != 0 {
		t.Errorf("s2 = %s/%q, closed %v", s2.Status, s2.Assignee, closedIDs(f))
	}
	free(t, "spec", "b1", "b2", "cp", "s2", "in")
}

// A CAS failure that is no mismatch (bd itself broke) is withdraw.failed step
// fence, not an in-flight refusal; the claims taken so far revert.
func TestCASFaultFailsFence(t *testing.T) {
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	f.FailOn("Claim", "in", errors.New("dolt down"))
	_, err := Cancel("in", Opts{Why: "why"})
	if err == nil || errors.As(err, new(*RefusedError)) {
		t.Fatalf("err = %v", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"cancel.failed"}) || (*evs)[0].Attrs["step"] != "fence" {
		t.Errorf("events = %v", got)
	}
	if got := claimCalls(f); !slices.Equal(got, []string{"Claim s2", "Claim in", "Unclaim s2"}) || len(closedIDs(f)) != 0 {
		t.Errorf("claims = %v, closed %v", got, closedIDs(f))
	}
}

// A close that failed after closing a HITL bead must not unclaim it: bd unclaim
// resets status to open.
func TestCloseFailureSparesClosedHITL(t *testing.T) {
	f := seeded(t, fixture()...)
	onClose(t, f, func([]string, string) error {
		f.Mutate("s2", func(x *bd.Bead) { x.Status = "closed" })
		return errors.New("boom")
	})
	if _, err := Cancel("in", Opts{Why: "why"}); err == nil {
		t.Fatal("want an error")
	}
	if got := claimCalls(f); !slices.Equal(got, []string{"Claim s2", "Claim in", "Unclaim in"}) {
		t.Errorf("claims = %v", got)
	}
	if s2, in := f.Bead("s2"), f.Bead("in"); s2.Status != "closed" || in.Status != "open" {
		t.Errorf("s2 %s, in %s", s2.Status, in.Status)
	}
}

// A failed close reverts the CAS claims and frees the holds, step close.
func TestCloseFailureReverts(t *testing.T) {
	f := seeded(t, fixture()...)
	onClose(t, f, func([]string, string) error { return errors.New("boom") })
	if _, err := Cancel("in", Opts{Why: "why"}); err == nil {
		t.Fatal("want an error")
	}
	if got := claimCalls(f); !slices.Equal(got, []string{"Claim s2", "Claim in", "Unclaim s2", "Unclaim in"}) {
		t.Errorf("claims = %v", got)
	}
	if s2, in := f.Bead("s2"), f.Bead("in"); s2.Status != "open" || in.Status != "open" {
		t.Errorf("s2 %s, in %s", s2.Status, in.Status)
	}
	free(t, "spec", "b1", "b2", "cp", "s2", "in")
}

// A refusal found only on the re-read under the fence reverts and frees too.
func TestRefusalUnderFence(t *testing.T) {
	f := seeded(t, fixture()...)
	seen := false
	beforeAcquire(t, func(string) {
		if !seen { // the blocker appears between the plan read and the re-read
			seen = true
			f.Seed(b("far", contract.KindSignal, "", "b1"))
		}
	})
	if _, err := Cancel("in", Opts{Why: "why"}); !errors.As(err, new(*RefusedError)) {
		t.Fatalf("err = %v", err)
	}
	if got := claimCalls(f); len(closedIDs(f)) != 0 || !slices.Contains(got, "Unclaim s2") {
		t.Errorf("closed %v, claims %v", closedIDs(f), got)
	}
	free(t, "spec", "b1", "b2", "cp", "s2", "in")
}

// A lossy inventory without Discard stops the verb before it closes anything and
// logs nothing; with Discard the close goes ahead. A lossless chain needs no flag.
func TestDiscardGate(t *testing.T) {
	lossy := Inventory{Beads: []BeadLeftovers{{ID: "b1", Branch: "effort/b1", Unintegrated: 2}}}
	f := seeded(t, fixture()...)
	evs := eventlogtest.Capture(t)
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) { return lossy, nil }
	_, err := Withdraw("cp", Opts{})
	var de *DiscardRequiredError
	if !errors.As(err, &de) || !strings.Contains(err.Error(), "effort/b1") || !strings.Contains(err.Error(), "--discard") {
		t.Fatalf("err = %v, want a discard-required error naming the inventory", err)
	}
	if len(closedIDs(f)) != 0 || len(*evs) != 0 {
		t.Errorf("closed %v, events %v", closedIDs(f), eventlogtest.Names(*evs))
	}
	if _, err := Withdraw("cp", Opts{Discard: true}); err != nil || !slices.Equal(closedWith(f, "withdrawn"), []string{"spec", "b1", "b2", "cp"}) {
		t.Errorf("with Discard: err = %v, closed %v", err, closedIDs(f))
	}
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) { return Inventory{}, nil }
	if _, err := Cancel("in", Opts{Why: "why"}); err != nil {
		t.Errorf("lossless cancel: %v", err)
	}
}

// A failed inventory read (a session table that can't be read) fails the verb with
// nothing written; PlanOf carries the inventory.
func TestInventoryFailureFailsTheVerb(t *testing.T) {
	f := seeded(t, fixture()...)
	boom := errors.New("tmux down")
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) { return Inventory{}, boom }
	evs := eventlogtest.Capture(t)
	if _, err := Withdraw("cp", Opts{Discard: true}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if len(closedIDs(f)) != 0 {
		t.Errorf("closed %v", closedIDs(f))
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.failed"}) || (*evs)[0].Attrs["step"] != "inventory" {
		t.Errorf("events = %v", *evs)
	}
	if _, err := PlanOf("cp", Opts{}); !errors.Is(err, boom) {
		t.Errorf("PlanOf err = %v", err)
	}
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) {
		return Inventory{Containers: []ContainerBranch{{ID: "cp", Ahead: 1}}}, nil
	}
	if p, err := PlanOf("cp", Opts{}); err != nil || len(p.Inventory.Containers) != 1 {
		t.Errorf("plan inventory = %+v, %v", p.Inventory, err)
	}
}

// A fence failure that is not contention (no lock dir) is a failed step fence, not an
// in-flight refusal.
func TestFenceNonContentionErrorFails(t *testing.T) {
	f := seeded(t, fixture()...)
	t.Setenv("BEADS_DIR", "")
	evs := eventlogtest.Capture(t)
	_, err := Withdraw("cp", Opts{})
	if err == nil || errors.As(err, new(*RefusedError)) {
		t.Fatalf("err = %v, want a plain failure", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.failed"}) || (*evs)[0].Attrs["step"] != "fence" {
		t.Errorf("events = %v", *evs)
	}
	if len(closedIDs(f)) != 0 {
		t.Errorf("closed %v", closedIDs(f))
	}
}

// Cleanup runs while the fence is still held (close → cleanup → release).
func TestFenceHeldDuringCleanup(t *testing.T) {
	seeded(t, fixture()...)
	takeInventory = func([]bd.Bead, Opts) (Inventory, error) {
		return Inventory{Beads: []BeadLeftovers{{ID: "b1", Drafts: []string{"d"}}}}, nil
	}
	od := dropDrafts
	t.Cleanup(func() { dropDrafts = od })
	dropDrafts = func(bd.Bead, bd.Serializer, ...any) error {
		if h, err := liveness.Acquire("b1"); err == nil {
			h.Release()
			t.Error("b1 acquirable during cleanup")
		}
		return nil
	}
	if _, err := Withdraw("cp", Opts{}); err != nil {
		t.Fatal(err)
	}
	free(t, "b1")
}

// A target that is no chain head emits no verb.failed (it is a usage error), and an
// unreadable land strategy does fail the step.
func TestStrategyErrorEmitsFailed(t *testing.T) {
	forgeWorld(t, git.LandStrategyGitlab)
	strategyName = func() (string, error) { return "", errors.New("no config") }
	rb := b("rb", contract.KindRollback, "")
	rb.Description = "MR: !9"
	seeded(t, rb)
	evs := eventlogtest.Capture(t)
	if _, err := Withdraw("rb", Opts{}); err == nil {
		t.Fatal("want an error")
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"withdraw.failed"}) || (*evs)[0].Attrs["step"] != "plan" {
		t.Errorf("events = %v", *evs)
	}
}

// The in-flight test is re-read under the fence: an effort that started after the
// first read refuses the verb.
func TestInFlightRereadUnderFence(t *testing.T) {
	f := seeded(t, fixture()...)
	o := Opts{Reread: func() (func(bd.Bead) bool, error) { return busy("b2").InFlight, nil }}
	_, err := Withdraw("cp", o)
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != InFlight || !slices.Equal(re.Refusals[0].Beads, []string{"b2"}) {
		t.Fatalf("err = %v", err)
	}
	if len(closedIDs(f)) != 0 {
		t.Errorf("closed %v", closedIDs(f))
	}
	free(t, "spec", "b1", "b2", "cp")
}

// An open Approval is CAS-claimed as a HITL bead while auto-approve is off; while
// it is on, the Approval is an AFK effort the liveness hold fences, not a claim.
func TestFencesApprovalByAutoApproveMode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		on      bool
		labels  []string
		claimed bool
	}{
		{"setting off", false, nil, true},
		{"setting on", true, nil, false},
		{"setting on, marked failed", true, []string{registry.AutoApproveFailedLabel}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ap := b("ap", contract.KindApproval, "cp")
			ap.Labels = tc.labels
			f := seeded(t, append(fixture(), ap)...)
			registry.SetApprovalModes(map[string]registry.Mode{"ap": modeOf(tc.on)})
			t.Cleanup(registry.ResetModeSnapshots)
			if _, err := Withdraw("cp", Opts{}); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(claimCalls(f), "Claim ap"); got != tc.claimed {
				t.Errorf("claimed ap = %v, want %v (claims %v)", got, tc.claimed, claimCalls(f))
			}
		})
	}
}

// modeOf is the Decision mode a fallthrough gives with the bool on or off.
func modeOf(on bool) registry.Mode {
	if on {
		return registry.AFK
	}
	return registry.HITL
}

// An Approval in the busy set follows the live auto-approve mode: AFK on, it is
// reported under the in-flight effort refusal; off, under the HITL session one.
func TestInFlightRefusalsFollowApprovalMode(t *testing.T) {
	for _, tc := range []struct {
		on  bool
		fix string
	}{{true, inFlightFix}, {false, sessionFix}} {
		registry.SetApprovalModes(map[string]registry.Mode{"ap": modeOf(tc.on)})
		t.Cleanup(registry.ResetModeSnapshots)
		got := inFlightRefusals([]bd.Bead{b("ap", contract.KindApproval, "cp")})
		if len(got) != 1 || got[0].Kind != InFlight || got[0].Fix != tc.fix || !slices.Equal(got[0].Beads, []string{"ap"}) {
			t.Errorf("auto-approve %v: got %+v, want one InFlight with fix %q", tc.on, got, tc.fix)
		}
	}
}

// ADR 0349: a member Errand closes first, withdrawn: <initiative>; a released one is
// kept out of the set and the ordered-after refusal, its edges untouched.
func TestCancelWithdrawsMemberErrandAndReleasesOne(t *testing.T) {
	g := append(fixture(),
		b("tk", contract.KindErrand, "in"),
		b("keep", contract.KindErrand, "in", "b2"),
	)
	f := releasing(t, g...)
	p, err := plan("in", g, Opts{Release: []string{"keep"}})
	if err != nil || len(p.Refusals) != 0 || len(p.Errands) != 2 || len(p.Locked) != 0 {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	if _, err := Cancel("in", Opts{Why: "why", Release: []string{"keep"}}); err != nil {
		t.Fatal(err)
	}
	if got := closedWith(f, "withdrawn: in"); !slices.Equal(got, []string{"tk"}) || closedIDs(f)[0] != "tk" {
		t.Errorf("errands closed %v in order %v", got, closedIDs(f))
	}
	if got := closedWith(f, "cancelled: in"); slices.Contains(got, "keep") || !slices.Contains(got, "cp") {
		t.Errorf("members closed %v", got)
	}
	if got := closedWith(f, "cancelled: why"); !slices.Equal(got, []string{"in"}) || closedIDs(f)[len(closedIDs(f))-1] != "in" {
		t.Errorf("initiative closed %v in order %v", got, closedIDs(f))
	}
	if keep := f.Bead("keep"); keep.Parent != "" || keep.Status != "open" {
		t.Errorf("released errand = parent %q status %q", keep.Parent, keep.Status)
	}
}

// Under Require Initiatives an Errand is not locked and --release accepts it; a
// Checkpoint stays locked.
func TestCancelErrandNotLockedUnderRequire(t *testing.T) {
	g := append(fixture(), b("tk", contract.KindErrand, "in"))
	seeded(t, g...)
	required = func() bool { return true }
	p, err := plan("in", g, Opts{Release: []string{"tk"}})
	if err != nil || len(p.Refusals) != 0 || !slices.Equal(p.Released, []string{"tk"}) {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	for _, l := range p.Locked {
		if l.Head == "tk" {
			t.Errorf("errand locked: %v", p.Locked)
		}
	}
	if _, err := plan("in", g, Opts{Release: []string{"b1"}}); err == nil || !strings.Contains(err.Error(), "member chain head or member Errand") {
		t.Errorf("err = %v", err)
	}
}

// A kept-outside Errand ordered after a member is not in the set: the cancel refuses.
func TestCancelRefusesKeptOutsideErrand(t *testing.T) {
	g := append(fixture(), b("out", contract.KindErrand, "", "b2"))
	seeded(t, g...)
	_, err := Cancel("in", Opts{Why: "why"})
	var re *RefusedError
	if !errors.As(err, &re) || re.Refusals[0].Kind != OrderedAfter || !slices.Equal(re.Refusals[0].Beads, []string{"out"}) {
		t.Fatalf("err = %v", err)
	}
}

// A cancel with a blank or whitespace-only why is refused and closes nothing.
func TestCancelRefusesBlankWhy(t *testing.T) {
	f := seeded(t, fixture()...)
	for _, why := range []string{"", "  \t\n"} {
		if _, err := Cancel("in", Opts{Why: why}); err == nil || !strings.Contains(err.Error(), "why") {
			t.Errorf("Cancel why %q = %v, want a why error", why, err)
		}
	}
	if len(closedIDs(f)) != 0 {
		t.Errorf("closed %v", closedIDs(f))
	}
}
