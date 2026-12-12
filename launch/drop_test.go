package launch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

type dropFake struct {
	bead     bd.Bead
	beadErr  error
	sessions map[string]session.Info
	dropErr  error
	closeErr error
	unclaim  error
	calls    []string
	locked   bool
}

func (f *dropFake) io() DropIO {
	rec := func(s string) { f.calls = append(f.calls, s) }
	return DropIO{
		Lock: func(string) (func(), error) {
			f.locked = true
			return func() { f.locked = false; rec("release") }, nil
		},
		Show: func(string) (bd.Bead, error) {
			if !f.locked {
				panic("Show outside the lock")
			}
			return f.bead, f.beadErr
		},
		Sessions: func() (map[string]session.Info, error) { return f.sessions, nil },
		DropSession: func(b bd.Bead, _ session.Info) error {
			rec("dropSession")
			return f.dropErr
		},
		Record:       func(bd.Bead, string, string, error) { rec("record") },
		Close:        func(_, r string) error { rec("close " + r); return f.closeErr },
		CloseCheckup: func(bd.Bead) error { rec("closeCheckup"); return f.closeErr },
		Unclaim:      func(string) error { rec("unclaim"); return f.unclaim },
	}
}

func newDropFake(kind contract.Kind) *dropFake {
	return &dropFake{
		bead:     bd.Bead{ID: "b", Kind: kind, Status: "in_progress"},
		sessions: map[string]session.Info{"b": {Session: "s1", State: session.Alive}},
	}
}

func (f *dropFake) log() string { return strings.Join(f.calls, ";") }

func TestDropRefusals(t *testing.T) {
	for _, c := range []struct {
		name   string
		mut    func(*dropFake)
		expect string
		want   DropRefusal
	}{
		{"no session", func(f *dropFake) { f.sessions = nil }, "", DropNoSession},
		{"closing", func(f *dropFake) { f.sessions["b"] = session.Info{Session: "s1", State: session.Alive, Closing: true} }, "", DropClosing},
		{"bead missing", func(f *dropFake) { f.beadErr = errors.New("issue not found") }, "", DropBeadMissing},
		{"changed under the lock", func(f *dropFake) {}, "s0", DropSessionChanged},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newDropFake(contract.KindErrand)
			c.mut(f)
			r, err := Drop(f.io(), "b", c.expect)
			if err != nil || r.Refusal != c.want || r.Dropped {
				t.Fatalf("got %+v, %v; want refusal %d", r, err, c.want)
			}
			if got := f.log(); got != "release" {
				t.Errorf("calls = %q, want only the release", got)
			}
		})
	}
}

func TestDropLockBusyFromAnotherFd(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(150 * time.Millisecond)()
	release, err := launchlock.Lock("b")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	f := newDropFake(contract.KindErrand)
	io := f.io()
	io.Lock = launchlock.Lock
	r, err := Drop(io, "b", "")
	if err != nil || r.Refusal != DropLockBusy || r.Dropped || !strings.HasSuffix(r.LockFile, "launch-b.lock") {
		t.Fatalf("got %+v, %v", r, err)
	}
	if got := f.log(); got != "" {
		t.Errorf("calls = %q, want none", got)
	}
}

func TestDropFollowUps(t *testing.T) {
	for _, c := range []struct {
		name string
		kind contract.Kind
		want string
	}{
		{"discussion closes dropped", contract.KindDiscussion, "dropSession;record;close dropped;release"},
		{"checkup closes", contract.KindCheckup, "dropSession;record;closeCheckup;release"},
		{"errand unclaims", contract.KindErrand, "dropSession;record;unclaim;release"},
		{"surgery stays in progress", contract.KindSurgery, "dropSession;record;release"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newDropFake(c.kind)
			f.sessions["b"] = session.Info{Session: "s1", State: session.Alive, AutoExit: time.Now().Add(time.Hour)} // armed: dropped, not finished
			r, err := Drop(f.io(), "b", "s1")
			if err != nil || !r.Dropped || r.Session != "s1" || r.StepErr != nil || r.Refusal != DropNotRefused {
				t.Fatalf("got %+v, %v", r, err)
			}
			if got := f.log(); got != c.want {
				t.Errorf("calls = %q, want %q", got, c.want)
			}
		})
	}
	t.Run("an open bead is not unclaimed", func(t *testing.T) {
		f := newDropFake(contract.KindErrand)
		f.bead.Status = "open"
		if r, _ := Drop(f.io(), "b", ""); !r.Dropped || f.log() != "dropSession;record;release" {
			t.Errorf("r %+v calls %q", r, f.log())
		}
	})
}

func TestDropFollowUpErrorStillCountsTheDrop(t *testing.T) {
	for _, c := range []struct {
		kind contract.Kind
		step string
	}{{contract.KindDiscussion, "close"}, {contract.KindCheckup, "close"}, {contract.KindErrand, "unclaim"}} {
		f := newDropFake(c.kind)
		f.closeErr, f.unclaim = errors.New("boom"), errors.New("boom")
		r, err := Drop(f.io(), "b", "")
		if err != nil || !r.Dropped || r.Step != c.step || r.StepErr == nil {
			t.Errorf("%s: got %+v, %v", c.kind, r, err)
		}
	}
}

func TestDropSessionErrorIsNotADrop(t *testing.T) {
	f := newDropFake(contract.KindErrand)
	f.dropErr = errors.New("kill failed")
	r, err := Drop(f.io(), "b", "")
	if err != nil || r.Dropped || r.DropErr == nil || f.log() != "dropSession;record;release" {
		t.Errorf("got %+v, %v, calls %q", r, err, f.log())
	}
}

func TestDropFailureAfterKillStillDropsAndUnclaims(t *testing.T) {
	f := newDropFake(contract.KindErrand)
	f.dropErr = &session.AfterKillError{Err: errors.New("rm tree failed")}
	r, err := Drop(f.io(), "b", "")
	if err != nil || !r.Dropped || r.DropErr != nil || r.Step != "remove tree" || r.StepErr == nil {
		t.Fatalf("got %+v, %v", r, err)
	}
	if f.log() != "dropSession;record;unclaim;release" {
		t.Errorf("calls %q", f.log())
	}
}
