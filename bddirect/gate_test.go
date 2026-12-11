package bddirect

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// fakeSrc is a direct source under the test's hand: a probe value, a failure switch, and a
// count of the read cycles it ran. Each cycle answers one bead named for the probe it saw.
type fakeSrc struct {
	probe      string
	down       bool
	cycleFails bool
	cycles     int
	expired    []string
}

func (f *fakeSrc) Probe(context.Context) (string, error) {
	if f.down {
		return "", errors.New("dial refused")
	}
	return f.probe, nil
}

func (f *fakeSrc) Cycle(_ context.Context, reads ...Read) (Cycle, error) {
	if f.down || f.cycleFails {
		return Cycle{}, errors.New("dial refused")
	}
	f.cycles++
	c := Cycle{Probe: f.probe, Rows: map[Read][]bd.Bead{}}
	for _, r := range reads {
		c.Rows[r] = []bd.Bead{{ID: "direct-" + string(r) + "-" + f.probe}}
	}
	return c, nil
}

func (f *fakeSrc) ExpiredDefer(context.Context) ([]string, error) { return f.expired, nil }

// bdFake is the bd-backed Reader's stand-in: every read answers one bead and counts.
type bdFake struct {
	bd.Reader
	calls int
}

func (b *bdFake) read(name string) ([]bd.Bead, error) {
	b.calls++
	return []bd.Bead{{ID: "bd-" + name}}, nil
}
func (b *bdFake) Ready() ([]bd.Bead, error)      { return b.read("Ready") }
func (b *bdFake) InProgress() ([]bd.Bead, error) { return b.read("InProgress") }
func (b *bdFake) PausedList() ([]bd.Bead, error) { return b.read("PausedList") }
func (b *bdFake) OpenList() ([]bd.Bead, error)   { return b.read("OpenList") }
func (b *bdFake) OpenSet() ([]bd.Bead, error)    { return b.read("OpenSet") }

type gateRig struct {
	g     *Gate
	src   *fakeSrc
	bd    *bdFake
	clock time.Time
	logs  []string
}

func newRig() *gateRig {
	r := &gateRig{src: &fakeSrc{probe: "h1"}, bd: &bdFake{}, clock: time.Unix(1000, 0)}
	r.g = &Gate{
		Src:      r.src,
		Fallback: r.bd,
		Now:      func() time.Time { return r.clock },
		Warn:     func(msg string, _ ...any) { r.logs = append(r.logs, "warn:"+msg) },
		Info:     func(msg string, _ ...any) { r.logs = append(r.logs, "info:"+msg) },
	}
	return r
}

var four = []Read{Ready, InProgress, PausedList, OpenList}

func (r *gateRig) tick(t *testing.T) Result {
	t.Helper()
	r.clock = r.clock.Add(15 * time.Second)
	res, err := r.g.Read(context.Background(), four...)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func ids(res Result, rd Read) string {
	var s []string
	for _, b := range res.Rows[rd] {
		s = append(s, b.ID)
	}
	return strings.Join(s, ",")
}

func TestUnchangedProbeSkipsReadsUntilTheFloor(t *testing.T) {
	r := newRig()
	first := r.tick(t) // first tick: nothing stored, so it reads
	if r.src.cycles != 1 || ids(first, Ready) != "direct-Ready-h1" {
		t.Fatalf("first tick: cycles=%d ready=%s", r.src.cycles, ids(first, Ready))
	}
	again := r.tick(t) // 15 s on, hash equal, floor not due
	if r.src.cycles != 1 || ids(again, Ready) != "direct-Ready-h1" || again.Floor {
		t.Fatalf("unchanged tick: cycles=%d ready=%s floor=%v", r.src.cycles, ids(again, Ready), again.Floor)
	}
	r.src.probe = "h2"
	changed := r.tick(t) // hash moved: reads run
	if r.src.cycles != 2 || ids(changed, Ready) != "direct-Ready-h2" {
		t.Fatalf("changed tick: cycles=%d ready=%s", r.src.cycles, ids(changed, Ready))
	}
	r.tick(t)       // 15 s after the read
	fl := r.tick(t) // 30 s after the read: the floor forces one whatever the probe says
	if r.src.cycles != 3 || !fl.Floor {
		t.Fatalf("floor tick: cycles=%d floor=%v", r.src.cycles, fl.Floor)
	}
	if r.bd.calls != 0 {
		t.Fatalf("bd reads ran %d times on the direct path", r.bd.calls)
	}
}

func TestReusedSetsAreCopiesTheCallerMayShrink(t *testing.T) {
	r := newRig()
	r.src.probe = "h1"
	r.tick(t)
	a := r.tick(t)
	a.Rows[Ready][0] = bd.Bead{ID: "scribbled"}
	if got := ids(r.tick(t), Ready); got != "direct-Ready-h1" {
		t.Fatalf("a caller's edit reached the stored set: %s", got)
	}
}

func TestProbeFailureFallsBackWarnsOnceAndRecoversWithOneForcedRead(t *testing.T) {
	r := newRig()
	r.tick(t)
	r.src.down = true
	for i := 0; i < 3; i++ {
		res := r.tick(t)
		if ids(res, Ready) != "bd-Ready" || ids(res, OpenList) != "bd-OpenList" {
			t.Fatalf("outage tick %d: ready=%s", i, ids(res, Ready))
		}
	}
	if r.bd.calls != 12 {
		t.Fatalf("bd reads = %d, want four per outage tick", r.bd.calls)
	}
	if got := strings.Join(r.logs, ","); got != "warn:bd.direct_lost" {
		t.Fatalf("logs during outage = %s, want one warning", got)
	}
	// recovery: the hash equals the pre-outage one, yet the first success forces a read
	r.src.down = false
	before := r.src.cycles
	res := r.tick(t)
	if r.src.cycles != before+1 || ids(res, Ready) != "direct-Ready-h1" {
		t.Fatalf("recovery tick: cycles %d→%d ready=%s", before, r.src.cycles, ids(res, Ready))
	}
	r.tick(t)
	if r.src.cycles != before+1 {
		t.Fatalf("a second tick after recovery read again")
	}
	if got := strings.Join(r.logs, ","); got != "warn:bd.direct_lost,info:bd.direct_recovered" {
		t.Fatalf("logs = %s", got)
	}
	// the warning re-arms
	r.src.down = true
	r.tick(t)
	if got := strings.Join(r.logs, ","); !strings.HasSuffix(got, ",warn:bd.direct_lost") {
		t.Fatalf("second outage did not warn again: %s", got)
	}
}

func TestVersionOrSchemaMismatchNeverOpensTheDirectPathAndWarnsOnce(t *testing.T) {
	for name, guard := range map[string]func(context.Context) error{
		"version": func(context.Context) error { return fmt.Errorf("%w: bd 9.9.9", ErrNotPinned) },
		"schema":  func(context.Context) error { return fmt.Errorf("%w: schema 99", ErrNotPinned) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig()
			r.g.Guard = guard
			for i := 0; i < 3; i++ {
				res := r.tick(t)
				if ids(res, Ready) != "bd-Ready" {
					t.Fatalf("tick %d read %s", i, ids(res, Ready))
				}
			}
			if r.src.cycles != 0 {
				t.Fatalf("the direct path ran %d cycles", r.src.cycles)
			}
			if got := strings.Join(r.logs, ","); got != "warn:bd.direct_unpinned" {
				t.Fatalf("logs = %s, want one warning", got)
			}
		})
	}
}

func TestGuardThatCannotAnswerYetIsRetriedNotRemembered(t *testing.T) {
	r := newRig()
	asks := 0
	r.g.Guard = func(context.Context) error {
		asks++
		if asks == 1 {
			return errors.New("server down")
		}
		return nil
	}
	if res := r.tick(t); ids(res, Ready) != "bd-Ready" {
		t.Fatalf("unverified tick read %s", ids(res, Ready))
	}
	if res := r.tick(t); ids(res, Ready) != "direct-Ready-h1" {
		t.Fatalf("verified tick read %s", ids(res, Ready))
	}
	r.tick(t)
	if asks != 2 {
		t.Fatalf("guard asked %d times, want it settled after the first answer", asks)
	}
}

func TestDeferCheckThatLostItsTickToAFailedCycleComesDueOnTheNext(t *testing.T) {
	r := newRig()
	r.tick(t) // 15 s: the defer clock starts
	r.tick(t) // 30 s
	r.src.probe, r.src.cycleFails = "h2", true
	r.tick(t) // 45 s: the check is due, but the cycle fails and the bd fallback answers
	r.src.cycleFails = false
	if res := r.tick(t); !res.DeferDue { // 60 s
		t.Fatalf("the failed tick swallowed the defer check")
	}
}

func TestGuardThatAnswersAfterAFailureLogsTheRecovery(t *testing.T) {
	r := newRig()
	asks := 0
	r.g.Guard = func(context.Context) error {
		asks++
		if asks == 1 {
			return errors.New("server down")
		}
		return nil
	}
	r.tick(t)
	r.tick(t)
	if got := strings.Join(r.logs, ","); got != "warn:bd.direct_guard_failed,info:bd.direct_guard_recovered" {
		t.Fatalf("logs = %s", got)
	}
}
