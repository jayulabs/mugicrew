package launch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

type finishFake struct {
	beadErr  error
	sessions map[string]session.Info
	armed    bool
	finErr   error
	calls    []string
	locked   bool
}

func (f *finishFake) io() FinishIO {
	rec := func(s string) { f.calls = append(f.calls, s) }
	return FinishIO{
		Lock: func(string) (func(), error) {
			f.locked = true
			return func() { f.locked = false; rec("release") }, nil
		},
		Show: func(string) (bd.Bead, error) {
			if !f.locked {
				panic("Show outside the lock")
			}
			return bd.Bead{ID: "b"}, f.beadErr
		},
		Sessions: func() (map[string]session.Info, error) { return f.sessions, nil },
		Finish: func(b bd.Bead) (bool, error) {
			if !f.locked {
				panic("Finish outside the lock")
			}
			rec("finish " + b.ID)
			return f.armed, f.finErr
		},
	}
}

func newFinishFake() *finishFake {
	return &finishFake{
		sessions: map[string]session.Info{"b": {Session: "s1", State: session.Alive, AutoExit: time.Now().Add(time.Minute)}},
		armed:    true,
	}
}

func TestFinishRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		mut  func(*finishFake)
		want FinishRefusal
	}{
		{"no session", func(f *finishFake) { f.sessions = nil }, FinishNoSession},
		{"unarmed", func(f *finishFake) { f.sessions["b"] = session.Info{Session: "s1", State: session.Alive} }, FinishUnarmed},
		{"bead missing", func(f *finishFake) { f.beadErr = errors.New("issue not found") }, FinishBeadMissing},
		{"disarmed in the window", func(f *finishFake) { f.armed = false }, FinishDisarmed},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFinishFake()
			c.mut(f)
			r, err := Finish(f.io(), "b")
			if err != nil || r.Refusal != c.want || r.Finished {
				t.Fatalf("got %+v, %v; want refusal %d", r, err, c.want)
			}
			if strings.Contains(f.log(), "drop") {
				t.Errorf("calls = %q: a refused finish never drops", f.log())
			}
		})
	}
}

func (f *finishFake) log() string { return strings.Join(f.calls, ";") }

func TestFinishArmed(t *testing.T) {
	f := newFinishFake()
	r, err := Finish(f.io(), "b")
	if err != nil || !r.Finished || r.Refusal != FinishNotRefused || r.Session != "s1" {
		t.Fatalf("got %+v, %v", r, err)
	}
	if got := f.log(); got != "finish b;release" {
		t.Errorf("calls = %q", got)
	}
}

func TestFinishWriteError(t *testing.T) {
	f := newFinishFake()
	f.finErr = errors.New("tmux gone")
	r, err := Finish(f.io(), "b")
	if err == nil || r.Finished {
		t.Fatalf("got %+v, %v", r, err)
	}
}

func TestFinishLockBusyFromAnotherFd(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(150 * time.Millisecond)()
	release, err := launchlock.Lock("b")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	f := newFinishFake()
	io := f.io()
	io.Lock = launchlock.Lock
	r, err := Finish(io, "b")
	if err != nil || r.Refusal != FinishLockBusy || r.Finished || !strings.HasSuffix(r.LockFile, "launch-b.lock") {
		t.Fatalf("got %+v, %v", r, err)
	}
	if got := f.log(); got != "" {
		t.Errorf("calls = %q, want none", got)
	}
}
