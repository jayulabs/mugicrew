package bddirect

import (
	"context"
	"errors"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// slowSrc adds the slow tier's two direct reads to fakeSrc.
type slowSrc struct {
	*fakeSrc
	slowReads, byIDReads int
}

func (s *slowSrc) SlowCycle(_ context.Context, pick func(bd.Skeleton) []string) (SlowCycle, error) {
	if s.down {
		return SlowCycle{}, errors.New("dial refused")
	}
	s.slowReads++
	sk := bd.Skeleton{Beads: []bd.SkeletonBead{{ID: "a"}}}
	return SlowCycle{Probe: s.probe, Skeleton: sk, Beads: []bd.Bead{{ID: "slow-" + s.probe}}}, nil
}

func (s *slowSrc) ByIDs(_ context.Context, ids []string) ([]bd.Bead, error) {
	if s.down {
		return nil, errors.New("dial refused")
	}
	s.byIDReads++
	return []bd.Bead{{ID: ids[0]}}, nil
}

func slowRig() (*gateRig, *slowSrc) {
	r := newRig()
	s := &slowSrc{fakeSrc: r.src}
	r.g.Src = s
	return r, s
}

func (r *gateRig) slowRead(t *testing.T) bool {
	t.Helper()
	_, ok := r.g.Slow(context.Background(), func(bd.Skeleton) []string { return nil })
	return ok
}

// A slow read is due only after a probe change since the last slow read, and at most once per
// SlowSpacing; a change inside the spacing waits for it (ADR 0497).
func TestSlowDueNeedsAProbeChangeAndTheSpacing(t *testing.T) {
	r, s := slowRig()
	ctx := context.Background()
	r.g.Read(ctx, OpenReady)
	if !r.g.SlowDue() {
		t.Fatal("no slow read yet: due")
	}
	if !r.slowRead(t) || s.slowReads != 1 {
		t.Fatalf("slow read: reads %d", s.slowReads)
	}
	s.probe = "h2"
	r.clock = r.clock.Add(time.Second)
	r.g.Read(ctx, OpenReady)
	if r.g.SlowDue() {
		t.Error("a change inside the 60 s spacing runs only once the spacing is up")
	}
	r.clock = r.clock.Add(SlowSpacing)
	r.g.Read(ctx, OpenReady)
	if !r.g.SlowDue() {
		t.Error("the pending change is due once the spacing is up")
	}
	r.slowRead(t)
	r.clock = r.clock.Add(10 * time.Minute)
	r.g.Read(ctx, OpenReady)
	if r.g.SlowDue() {
		t.Error("no probe change since the slow read: never due, however long it has been")
	}
}

// A slow read stores the probe taken in its own snapshot: a write landing after it is not lost.
func TestSlowReadStoresItsOwnProbe(t *testing.T) {
	r, s := slowRig()
	ctx := context.Background()
	r.g.Read(ctx, OpenReady)
	r.slowRead(t)
	s.probe = "h2" // a write after the slow snapshot
	r.clock = r.clock.Add(SlowSpacing)
	r.g.Read(ctx, OpenReady)
	if !r.g.SlowDue() {
		t.Error("a write after the slow read is pending")
	}
}

// In fallback the gate offers no direct slow read, and no SlowDue: the caller keeps today's
// 30 s bd cadence. A failed direct slow read is the fallback, warned once.
func TestSlowFallsBackWhenTheDirectPathIsDown(t *testing.T) {
	r, s := slowRig()
	ctx := context.Background()
	r.g.Read(ctx, OpenReady)
	s.down = true
	if r.slowRead(t) {
		t.Fatal("a failed direct slow read must report fallback")
	}
	if r.slowRead(t) {
		t.Fatal("still down")
	}
	if r.g.SlowDue() || r.g.Direct() {
		t.Error("in fallback the gate is not direct and gates no slow read")
	}
	warns := 0
	for _, l := range r.logs {
		if l == "warn:bd.direct_lost" {
			warns++
		}
	}
	if warns != 1 {
		t.Errorf("warnings %d, want 1 (logs %v)", warns, r.logs)
	}
}

// A source with no slow reads (the loop's) is never direct for the slow tier.
func TestSlowNeedsASlowSource(t *testing.T) {
	r := newRig()
	r.g.Read(context.Background(), OpenReady)
	if r.g.Direct() || r.slowRead(t) {
		t.Error("a Source without SlowSource has no direct slow tier")
	}
}

func TestByIDsDirect(t *testing.T) {
	r, s := slowRig()
	r.g.Read(context.Background(), OpenReady)
	got, ok := r.g.ByIDs(context.Background(), []string{"x"})
	if !ok || len(got) != 1 || got[0].ID != "x" || s.byIDReads != 1 {
		t.Fatalf("ByIDs = %v %v", got, ok)
	}
	s.down = true
	if _, ok := r.g.ByIDs(context.Background(), []string{"x"}); ok {
		t.Error("a failed ByIDs is a fallback")
	}
}
