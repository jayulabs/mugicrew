package main

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/peerliveness"
)

// checkupWorld scripts runCheckup over a seeded bdtest graph: the target, its refusal and
// the session's Launch record, with the graph's end state read back through fake.
type checkupWorld struct {
	target   bd.Bead
	refusal  error
	open     *bd.Bead // the target's open Checkup
	fake     *bdtest.Fake
	out      bytes.Buffer // stdout
	launched []string     // the session half: each Launch's checkup id
	detached []bool       // each Launch's detach choice
}

func (w *checkupWorld) wire(t *testing.T) {
	gittest.InScratchRepo(t) // FileCheckup takes the real land lock
	w.fake = bdtest.New(t, w.target)
	if w.open != nil {
		w.fake.Seed(*w.open)
	}
	orig := checkupSeams
	t.Cleanup(func() { checkupSeams = orig })
	checkupSeams = checkupIO{
		Refusal: func(bd.Bead) error { return w.refusal },
		Launch: func(id string, detach bool) error {
			w.launched = append(w.launched, id)
			w.detached = append(w.detached, detach)
			return nil
		},
	}
}

func runCheckupT(t *testing.T, w *checkupWorld, args ...string) (int, string) {
	t.Helper()
	w.wire(t)
	var errb bytes.Buffer
	return runCheckup(args, &w.out, &errb), errb.String()
}

// checkups is every Checkup the run filed.
func (w *checkupWorld) checkups() []bd.Bead {
	var out []bd.Bead
	for _, b := range w.fake.CreatedByRun() {
		if b.Kind == contract.KindCheckup {
			out = append(out, b)
		}
	}
	return out
}

func TestCheckupFilesFencesThenLaunches(t *testing.T) {
	for _, args := range [][]string{{"mc-t", "--problem", "wrong edge"}, {"--problem", "wrong edge", "mc-t"}} {
		w := &checkupWorld{target: bd.Bead{ID: "mc-t", Title: "Odd"}}
		if rc, msg := runCheckupT(t, w, args...); rc != 0 {
			t.Fatalf("%v: rc %d: %s", args, rc, msg)
		}
		cks := w.checkups()
		if len(cks) != 1 || !slices.Equal(w.launched, []string{cks[0].ID}) {
			t.Fatalf("%v: filed %v, launched %v; want one Checkup, launched", args, cks, w.launched)
		}
		if !slices.Contains(cks[0].Related, "mc-t") || !strings.Contains(cks[0].Description, "wrong edge") {
			t.Errorf("%v: Checkup = %+v; want related to mc-t and carrying the problem", args, cks[0])
		}
		if !w.fake.Bead("mc-t").HasLabel("paused:" + bd.PausedCheckup) {
			t.Errorf("%v: target labels = %v; want it fenced", args, w.fake.Bead("mc-t").Labels)
		}
	}
}

func TestCheckupAttachesToAnOpenCheckup(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}, open: &bd.Bead{ID: "mc-old", Kind: contract.KindCheckup, Status: "in_progress", Related: []string{"mc-t"}}}
	if rc, msg := runCheckupT(t, w, "mc-t"); rc != 0 {
		t.Fatalf("rc %d: %s", rc, msg)
	}
	if !slices.Equal(w.launched, []string{"mc-old"}) || len(w.checkups()) != 0 {
		t.Errorf("launched %v, filed %v; want mc-old attached, no second create", w.launched, w.checkups())
	}
	if !w.fake.Bead("mc-t").HasLabel("paused:" + bd.PausedCheckup) {
		t.Error("target not fenced")
	}
}

func TestCheckupDetachFilesFencesAndNeverAttaches(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}}
	if rc, msg := runCheckupT(t, w, "mc-t", "--detach"); rc != 0 {
		t.Fatalf("rc %d: %s", rc, msg)
	}
	cks := w.checkups()
	if len(cks) != 1 || !slices.Equal(w.launched, []string{cks[0].ID}) || !slices.Equal(w.detached, []bool{true}) {
		t.Fatalf("filed %v, launched %v, detached %v", cks, w.launched, w.detached)
	}
	if !strings.Contains(w.out.String(), cks[0].ID+": session running, detached") {
		t.Errorf("stdout %q does not name the Checkup", w.out.String())
	}
	if !w.fake.Bead("mc-t").HasLabel("paused:" + bd.PausedCheckup) {
		t.Error("target not fenced")
	}
}

func TestCheckupDetachResumesAnOpenCheckup(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}, open: &bd.Bead{ID: "mc-old", Kind: contract.KindCheckup, Status: "in_progress", Related: []string{"mc-t"}}}
	if rc, msg := runCheckupT(t, w, "--detach", "mc-t"); rc != 0 {
		t.Fatalf("rc %d: %s", rc, msg)
	}
	if !slices.Equal(w.launched, []string{"mc-old"}) || !strings.Contains(w.out.String(), "mc-old: session running, detached") {
		t.Errorf("launched %v, stdout %q", w.launched, w.out.String())
	}
}

func TestCheckupWithoutDetachAttachesAndPrintsNothing(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}}
	if rc, msg := runCheckupT(t, w, "mc-t"); rc != 0 {
		t.Fatalf("rc %d: %s", rc, msg)
	}
	if !slices.Equal(w.detached, []bool{false}) || w.out.Len() != 0 {
		t.Errorf("detached %v, stdout %q", w.detached, w.out.String())
	}
}

func TestCheckupDetachRefusalExits1AndWritesNothing(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}, refusal: errors.New("a session is open on Odd")}
	rc, msg := runCheckupT(t, w, "mc-t", "--detach")
	if rc != 1 || strings.TrimSpace(msg) != "a session is open on Odd" || len(w.launched) != 0 || w.out.Len() != 0 || len(w.fake.CreatedByRun()) != 0 || len(w.fake.Bead("mc-t").Labels) != 0 {
		t.Errorf("rc %d, msg %q, launched %v, stdout %q", rc, msg, w.launched, w.out.String())
	}
}

func TestCheckupRefusalExits1WithItsMessageAndWritesNothing(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}, refusal: errors.New("a session is open on Odd")}
	rc, msg := runCheckupT(t, w, "mc-t")
	if rc != 1 || strings.TrimSpace(msg) != "a session is open on Odd" || len(w.launched) != 0 || len(w.fake.CreatedByRun()) != 0 || len(w.fake.Bead("mc-t").Labels) != 0 {
		t.Errorf("rc %d, msg %q, launched %v", rc, msg, w.launched)
	}
}

func TestCheckupFailedCreateLeavesTargetUnfenced(t *testing.T) {
	w := &checkupWorld{target: bd.Bead{ID: "mc-t"}}
	w.wire(t)
	w.fake.FailOn("Create", "*", errors.New("bd down"))
	var errb bytes.Buffer
	rc := runCheckup([]string{"mc-t"}, io.Discard, &errb)
	if rc != 1 || !strings.Contains(errb.String(), "bd down") || len(w.launched) != 0 || w.fake.Bead("mc-t").HasLabel("paused:"+bd.PausedCheckup) {
		t.Errorf("rc %d, msg %q, launched %v; want only the failed create", rc, errb.String(), w.launched)
	}
}

func TestCheckupUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"--problem"}, {"mc-t", "--force"}} {
		w := &checkupWorld{target: bd.Bead{ID: "mc-t"}}
		if rc, msg := runCheckupT(t, w, args...); rc != 1 || !strings.Contains(msg, "usage: mugicrew checkup") || len(w.launched) != 0 {
			t.Errorf("%v: rc %d, msg %q, launched %v", args, rc, msg, w.launched)
		}
	}
}

func TestCheckupIsInTopLevelHelp(t *testing.T) {
	if !strings.Contains(usage, "mugicrew checkup <bead>") || !strings.Contains(usage, "[--detach]") {
		t.Error("usage does not list checkup with --detach")
	}
	if !strings.Contains(checkupUsage, `[--problem "<one line>"] [--detach]`) {
		t.Errorf("checkupUsage = %q", checkupUsage)
	}
}

// closeWorld runs runCheckup close over a seeded bdtest graph: one Checkup and its target.
type closeWorld struct {
	ck    bd.Bead
	other bool // another open Checkup holds the target
	fake  *bdtest.Fake
}

func (w *closeWorld) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	gittest.InScratchRepo(t) // CloseCheckup takes the real land lock
	w.fake = bdtest.New(t, w.ck, bd.Bead{ID: "mc-t", Status: "open", Labels: []string{"paused:" + bd.PausedCheckup}})
	if w.other {
		w.fake.Seed(bd.Bead{ID: "mc-ck2", Kind: contract.KindCheckup, Status: "open", Related: []string{"mc-t"}})
	}
	var errb bytes.Buffer
	return runCheckup(append([]string{"close"}, args...), io.Discard, &errb), errb.String()
}

// fenced is whether the target still carries paused:checkup.
func (w *closeWorld) fenced() bool { return w.fake.Bead("mc-t").HasLabel("paused:" + bd.PausedCheckup) }

// closed is whether the Checkup is closed.
func (w *closeWorld) closed() bool { return w.fake.Bead(w.ck.ID).Status == "closed" }

func openCheckup() bd.Bead {
	return bd.Bead{ID: "mc-ck", Kind: contract.KindCheckup, Status: "in_progress", Related: []string{"mc-t"}}
}

func TestCheckupCloseClosesAndLifts(t *testing.T) {
	for _, reason := range []string{"repaired: fixed the label", "not a bead fault: nothing wrong"} {
		w := &closeWorld{ck: openCheckup()}
		if code, msg := w.run(t, "mc-ck", "--reason", reason); code != 0 {
			t.Fatalf("%q: exit %d: %s", reason, code, msg)
		}
		if !w.closed() || w.fenced() {
			t.Errorf("%q: closed %v, fenced %v; want closed and unpaused", reason, w.closed(), w.fenced())
		}
	}
}

func TestCheckupCloseKeepsHeldFence(t *testing.T) {
	w := &closeWorld{ck: openCheckup(), other: true}
	if code, _ := w.run(t, "mc-ck", "--reason", "repaired: x"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !w.closed() || !w.fenced() {
		t.Errorf("closed %v, fenced %v; want closed with the fence kept", w.closed(), w.fenced())
	}
}

func TestCheckupCloseRefusals(t *testing.T) {
	closed := openCheckup()
	closed.Status = "closed"
	notCheckup := openCheckup()
	notCheckup.Kind = contract.KindSignal
	for name, c := range map[string]struct {
		ck   bd.Bead
		args []string
	}{
		"bare repaired":     {openCheckup(), []string{"mc-ck", "--reason", "repaired:"}},
		"blank detail":      {openCheckup(), []string{"mc-ck", "--reason", "not a bead fault:  "}},
		"dropped":           {openCheckup(), []string{"mc-ck", "--reason", "dropped"}},
		"arbitrary":         {openCheckup(), []string{"mc-ck", "--reason", "done"}},
		"no reason":         {openCheckup(), []string{"mc-ck"}},
		"no checkup":        {openCheckup(), []string{"--reason", "repaired: x"}},
		"not a Checkup":     {notCheckup, []string{"mc-ck", "--reason", "repaired: x"}},
		"closed Checkup":    {closed, []string{"mc-ck", "--reason", "repaired: x"}},
		"unknown bead":      {openCheckup(), []string{"mc-zz", "--reason", "repaired: x"}},
		"extra positionals": {openCheckup(), []string{"mc-ck", "mc-t", "--reason", "repaired: x"}},
	} {
		w := &closeWorld{ck: c.ck}
		code, msg := w.run(t, c.args...)
		if code != 1 || len(w.fake.ClosedByRun()) != 0 || !w.fenced() {
			t.Errorf("%s: exit %d, closed %v; want exit 1 and no writes", name, code, w.fake.ClosedByRun())
		}
		if !strings.Contains(msg, "repaired: <what changed>") {
			t.Errorf("%s: stderr lacks the usage line: %q", name, msg)
		}
	}
}

// takeoverRig scripts takeOverCheckup's seams over one claimed Checkup.
type takeoverRig struct {
	io      takeoverIO
	prompts []string
	handed  []string
	answer  bool
	out     graphsync.HandoverOutcome
}

func newTakeoverRig(rec peerliveness.Record) (*takeoverRig, bd.Bead) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := &takeoverRig{}
	r.io = takeoverIO{
		Records: func() (map[string]peerliveness.Record, error) {
			return map[string]peerliveness.Record{"desk": rec}, nil
		},
		Now:  func() time.Time { return now },
		Hold: func() string { return "" },
		Confirm: func(p string) bool {
			r.prompts = append(r.prompts, p)
			return r.answer
		},
		Handover: func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
			r.handed = append(r.handed, b.ID+" from "+holder)
			return r.out, nil
		},
	}
	return r, bd.Bead{ID: "ck-1", Kind: contract.KindCheckup, Status: "in_progress", Assignee: "al@desk", Started: now.Add(-time.Hour)}
}

func noSessionRecord() peerliveness.Record {
	return peerliveness.Record{Device: "desk", WrittenAt: time.Date(2026, 12, 10, 11, 59, 0, 0, time.UTC)}
}

func TestTakeOverCheckupYHandsOverAfterTheQuestion(t *testing.T) {
	r, b := newTakeoverRig(noSessionRecord())
	r.answer = true
	if err := takeOverCheckup(r.io, b); err != nil {
		t.Fatal(err)
	}
	if len(r.prompts) != 1 || r.prompts[0] != "take over ck-1 from desk? [y/N] " || len(r.handed) != 1 || r.handed[0] != "ck-1 from al@desk" {
		t.Errorf("prompts %q handed %q", r.prompts, r.handed)
	}
}

func TestTakeOverCheckupNWritesNothing(t *testing.T) {
	r, b := newTakeoverRig(noSessionRecord())
	if err := takeOverCheckup(r.io, b); err == nil || len(r.handed) != 0 {
		t.Fatalf("n refuses without handing over: %v %q", err, r.handed)
	}
}

func TestTakeOverCheckupLiveAndUnknownRefuseNamingTheReading(t *testing.T) {
	live := noSessionRecord()
	live.Claims = []string{"ck-1"}
	stale := noSessionRecord()
	stale.WrittenAt = stale.WrittenAt.Add(-time.Hour)
	for want, rec := range map[string]peerliveness.Record{"live on desk": live, "liveness unknown": stale} {
		r, b := newTakeoverRig(rec)
		r.answer = true
		err := takeOverCheckup(r.io, b)
		if err == nil || !strings.Contains(err.Error(), want) || len(r.prompts) != 0 || len(r.handed) != 0 {
			t.Errorf("%s: %v prompts %q handed %q", want, err, r.prompts, r.handed)
		}
	}
}

func TestTakeOverCheckupRefusesAHandoverThatDidNotWin(t *testing.T) {
	for _, out := range []graphsync.HandoverOutcome{graphsync.HandoverLost, graphsync.HandoverHeld, graphsync.HandoverNoRemote, graphsync.HandoverFailed} {
		r, b := newTakeoverRig(noSessionRecord())
		r.answer, r.out = true, out
		if err := takeOverCheckup(r.io, b); err == nil {
			t.Errorf("outcome %v starts anyway", out)
		}
	}
}

// The launch lock is taken before the reads and released before the attach, and on
// every failure path (ADR 0440 §2, §5).
func TestLaunchCheckupHoldsTheLockAroundPrepareOnly(t *testing.T) {
	var calls []string
	mk := func(lockErr, prepErr, attErr error) checkupLaunchIO {
		calls = nil
		return checkupLaunchIO{
			Lock: func(id string) (func(), error) {
				calls = append(calls, "lock "+id)
				if lockErr != nil {
					return nil, lockErr
				}
				return func() { calls = append(calls, "release") }, nil
			},
			Prepare: func(string) error { calls = append(calls, "prepare"); return prepErr },
			Attach:  func(string) error { calls = append(calls, "attach"); return attErr },
		}
	}
	boom := errors.New("boom")
	cases := []struct {
		name               string
		lockErr, prep, att error
		want               []string
		wantErr            error
	}{
		{"success", nil, nil, nil, []string{"lock mc-ck", "prepare", "release", "attach"}, nil},
		{"lock refused", boom, nil, nil, []string{"lock mc-ck"}, boom},
		{"prepare fails", nil, boom, nil, []string{"lock mc-ck", "prepare", "release"}, boom},
		{"attach fails", nil, nil, boom, []string{"lock mc-ck", "prepare", "release", "attach"}, boom},
	}
	for _, c := range cases {
		err := launchCheckupWith(mk(c.lockErr, c.prep, c.att), "mc-ck", false)
		if !errors.Is(err, c.wantErr) || !slices.Equal(calls, c.want) {
			t.Errorf("%s: err %v, calls %v; want %v, %v", c.name, err, calls, c.wantErr, c.want)
		}
	}
}

func TestLaunchCheckupDetachedPreparesUnderTheLockAndSkipsAttach(t *testing.T) {
	var calls []string
	x := checkupLaunchIO{
		Lock: func(id string) (func(), error) {
			calls = append(calls, "lock")
			return func() { calls = append(calls, "release") }, nil
		},
		Prepare: func(string) error { calls = append(calls, "prepare"); return nil },
		Attach:  func(string) error { calls = append(calls, "attach"); return nil },
	}
	if err := launchCheckupWith(x, "mc-ck", true); err != nil || !slices.Equal(calls, []string{"lock", "prepare", "release"}) {
		t.Errorf("err %v, calls %v", err, calls)
	}
}
