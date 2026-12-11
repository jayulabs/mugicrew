package loop

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/bddirect"
)

// directSrc is the direct side under the test's hand.
type directSrc struct {
	probe   string
	cycles  int
	expired []string
	down    bool
}

func (d *directSrc) Probe(context.Context) (string, error) {
	if d.down {
		return "", errors.New("refused")
	}
	return d.probe, nil
}

func (d *directSrc) Cycle(_ context.Context, reads ...bddirect.Read) (bddirect.Cycle, error) {
	d.cycles++
	c := bddirect.Cycle{Probe: d.probe, Rows: map[bddirect.Read][]bd.Bead{}}
	for _, r := range reads {
		c.Rows[r] = []bd.Bead{{ID: "d-" + string(r)}}
	}
	return c, nil
}

func (d *directSrc) ExpiredDefer(context.Context) ([]string, error) { return d.expired, nil }

// readyCore counts the bd ready and the bd undefer (with their ids) the loop runs through bd.Core.
type readyCore struct {
	bd.Core
	ready    int
	undefers [][]string
	fail     bool
}

func (c *readyCore) Undefer(ids []string) error {
	c.undefers = append(c.undefers, ids)
	if c.fail {
		return errors.New("bd undefer failed")
	}
	return nil
}

func (c *readyCore) Ready() ([]bd.Bead, error) {
	c.ready++
	return c.Core.Ready()
}

func gatedLoop(t *testing.T) (*Loop, *directSrc, *readyCore, func()) {
	t.Helper()
	src := &directSrc{probe: "h"}
	core := &readyCore{Core: bdtest.New(t)}
	t.Cleanup(bd.Use(core))
	clock := time.Unix(1000, 0)
	oGate := gate
	t.Cleanup(func() { gate = oGate })
	gate = &bddirect.Gate{Src: src, Fallback: bd.BdReader(), Now: func() time.Time { return clock }}
	return &Loop{}, src, core, func() { clock = clock.Add(DefaultInterval) }
}

func TestIdleTickReusesSetsAndUndefersOnlyAtTheFloorWhenOneExpired(t *testing.T) {
	l, src, core, advance := gatedLoop(t)
	read := func() (ready []bd.Bead) {
		advance()
		sets, err := l.readSets()
		if err != nil {
			t.Fatal(err)
		}
		return sets.ready
	}
	read() // first: reads
	read() // 15 s, unchanged: skipped
	if src.cycles != 1 || core.ready != 0 {
		t.Fatalf("cycles=%d bd ready=%d after an idle tick", src.cycles, core.ready)
	}
	src.probe = "h2"
	read()
	if src.cycles != 2 {
		t.Fatalf("a changed probe ran %d cycles", src.cycles)
	}
	read()
	read() // the floor: reads, and no expired defer, so no bd undefer
	if src.cycles != 3 || len(core.undefers) != 0 {
		t.Fatalf("floor: cycles=%d undefers=%v, want a read and no bd undefer", src.cycles, core.undefers)
	}
	src.expired = []string{"x-1", "x-2"}
	read()
	read() // 30 s on: floor with an expired defer
	if len(core.undefers) != 1 || !slices.Equal(core.undefers[0], []string{"x-1", "x-2"}) {
		t.Fatalf("undefers = %v, want one with exactly the check's ids", core.undefers)
	}
	read() // 15 s: not a floor
	if len(core.undefers) != 1 || core.ready != 0 {
		t.Fatalf("off the floor: undefers=%v bd ready=%d", core.undefers, core.ready)
	}
}

func TestFailedDeferWakeIsRetriedAtTheNextFloor(t *testing.T) {
	l, src, core, advance := gatedLoop(t)
	src.expired, core.fail = []string{"x-1"}, true
	for range 3 { // read, idle, floor
		advance()
		if _, err := l.readSets(); err != nil {
			t.Fatalf("a failed wake broke the tick: %v", err)
		}
	}
	if len(core.undefers) < 1 {
		t.Fatal("no wake attempted")
	}
	first := len(core.undefers)
	for range 2 {
		advance()
		l.readSets()
	}
	if len(core.undefers) <= first {
		t.Fatalf("the next floor did not retry: %d then %d", first, len(core.undefers))
	}
}

func TestUngatedLoopReadsThroughBd(t *testing.T) {
	oGate := gate
	t.Cleanup(func() { gate = oGate })
	gate = nil
	var got []string
	oReads := reads
	t.Cleanup(func() { reads = oReads })
	reads = recordingReader{Reader: bd.BdReader(), got: &got}
	l := &Loop{}
	if _, err := l.readSets(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("ungated tick read %v, want the four bd reads", got)
	}
}

type recordingReader struct {
	bd.Reader
	got *[]string
}

func (r recordingReader) Ready() ([]bd.Bead, error) {
	*r.got = append(*r.got, "Ready")
	return r.Reader.Ready()
}
func (r recordingReader) InProgress() ([]bd.Bead, error) {
	*r.got = append(*r.got, "InProgress")
	return r.Reader.InProgress()
}
func (r recordingReader) PausedList() ([]bd.Bead, error) {
	*r.got = append(*r.got, "PausedList")
	return r.Reader.PausedList()
}
func (r recordingReader) OpenList() ([]bd.Bead, error) {
	*r.got = append(*r.got, "OpenList")
	return r.Reader.OpenList()
}

func TestExpiredDeferIsCheckedWithinOneWindowWhileTheProbeMovesEveryTick(t *testing.T) {
	l, src, core, advance := gatedLoop(t)
	src.expired = []string{"x-1"}
	for i := range 4 { // 15 s ticks, the probe moving on each: 60 s
		advance()
		src.probe = "h" + string(rune('a'+i))
		if _, err := l.readSets(); err != nil {
			t.Fatal(err)
		}
	}
	if len(core.undefers) == 0 {
		t.Fatalf("no bd undefer in 60 s of changing probes")
	}
}
