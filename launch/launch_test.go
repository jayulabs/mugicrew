package launch

import (
	"errors"
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/session"
)

type fakeCrew struct{}

func (fakeCrew) Run(contract.Ctx, contract.Bead) error { return nil }
func (fakeCrew) Launch(contract.Ctx, contract.Bead) (contract.LaunchCommand, error) {
	return contract.AgentCommand{Argv: []string{"agent"}}, nil
}

func crewFor(t *testing.T, k contract.Kind) map[string]contract.Crewmate {
	t.Helper()
	e, err := registry.Lookup(k)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]contract.Crewmate{e.Owner: fakeCrew{}}
}

func scripted(calls *[]string) IO {
	rec := func(s string) { *calls = append(*calls, s) }
	return IO{
		Legacy:       func() error { return nil },
		Show:         func(string) (bd.Bead, error) { return bd.Bead{}, errors.New("no fresh read") }, // the caller's bead stands
		Branch:       func(bd.Bead) error { return nil },
		PlaceBound:   func(bd.Bead) (session.BoundTree, bool, error) { return session.BoundTree{}, false, nil },
		ReleaseBound: func(string) {},
		Claim:        func(id string) error { rec("claim " + id); return nil },
		Unclaim:      func(id string) error { rec("unclaim " + id); return nil },
		Start:        func(b bd.Bead, _ contract.AgentCommand) error { rec("start " + b.ID); return nil },
		Resume:       func(b bd.Bead, _ session.Info, _ contract.Harness) error { rec("resume " + b.ID); return nil },
		Sessions:     func() (map[string]session.Info, error) { return nil, nil },
		LiveAFK:      func() ([]bd.Bead, error) { return nil, nil },
		StampModes:   func() {},
	}
}

func TestSessionClaimTable(t *testing.T) {
	for _, c := range []struct {
		name string
		b    bd.Bead
		want bool
	}{
		{"surgery", bd.Bead{ID: "x", Kind: contract.KindSurgery, Status: "in_progress"}, false},
		{"in_progress errand", bd.Bead{ID: "x", Kind: contract.KindErrand, Status: "in_progress"}, false},
		{"in_progress discussion", bd.Bead{ID: "x", Kind: contract.KindDiscussion, Status: "in_progress"}, false},
		{"in_progress checkup", bd.Bead{ID: "x", Kind: contract.KindCheckup, Status: "in_progress"}, false},
		{"open errand", bd.Bead{ID: "x", Kind: contract.KindErrand, Status: "open"}, true},
		{"initiative head", bd.Bead{ID: "x", Kind: contract.KindInitiative, Status: "open", Container: true}, true},
		{"leaf", bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"}, true},
	} {
		for _, fail := range []bool{false, true} {
			var calls []string
			io := scripted(&calls)
			if fail {
				io.Start = func(bd.Bead, contract.AgentCommand) error { return errors.New("no tmux") }
			}
			out := Session(io, nil, crewFor(t, c.b.Kind), c.b)
			if (out.Err != nil) != fail {
				t.Fatalf("%s fail=%v: err = %v", c.name, fail, out.Err)
			}
			if got := slices.Contains(calls, "claim x"); got != c.want {
				t.Errorf("%s: claimed = %v, want %v (%v)", c.name, got, c.want, calls)
			}
			if got := slices.Contains(calls, "unclaim x"); got != (c.want && fail) {
				t.Errorf("%s fail=%v: unclaimed = %v (%v)", c.name, fail, got, calls)
			}
		}
	}
}

func TestSessionRefusals(t *testing.T) {
	b := bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"}
	var calls []string
	io := scripted(&calls)
	io.Legacy = func() error { return errors.New("legacy") }
	if out := Session(io, nil, crewFor(t, b.Kind), b); !out.Refused || len(calls) != 0 {
		t.Errorf("legacy: %+v %v", out, calls)
	}
	io = scripted(&calls)
	io.Claim = func(string) error { return &bd.HeldError{Holder: "someone"} }
	out := Session(io, nil, crewFor(t, b.Kind), b)
	if !out.Refused || !out.Reload || out.Err == nil || slices.Contains(calls, "start x") {
		t.Errorf("held: %+v %v", out, calls)
	}
}

type plainCtx struct{}

func (plainCtx) Harness() contract.Harness { return nil }

// profCtx records which profile a resume asked for and refuses "bad".
type profCtx struct {
	plainCtx
	asked *string
}

func (c profCtx) ForKind(contract.Kind) (contract.Ctx, string, error) {
	return c, "kindprof", nil
}
func (c profCtx) ForProfile(name string) (contract.Ctx, error) {
	*c.asked = name
	if name == "bad" {
		return nil, errors.New("not declared")
	}
	return c, nil
}

func TestResumeUsesRecordedProfile(t *testing.T) {
	var calls []string
	var asked string
	b := bd.Bead{ID: "x"}
	ctx := profCtx{asked: &asked}
	out := ResumeSession(scripted(&calls), ctx, b, session.Info{Profile: "rec"})
	if !out.Resume || out.Err != nil || asked != "rec" || !slices.Equal(calls, []string{"resume x"}) {
		t.Errorf("%+v asked %q %v", out, asked, calls)
	}
	calls = nil
	out = ResumeSession(scripted(&calls), ctx, b, session.Info{Profile: "bad"})
	if !out.Refused || out.Err == nil || out.Err.Error() != "profile bad: not declared" || len(calls) != 0 {
		t.Errorf("unrunnable: %+v %v", out, calls)
	}
}

func TestSessionUnrunnableProfileRefusesBeforeClaim(t *testing.T) {
	var calls []string
	b := bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"}
	ctx := badKindCtx{}
	out := Session(scripted(&calls), ctx, crewFor(t, b.Kind), b)
	if !out.Refused || len(calls) != 0 {
		t.Errorf("%+v %v", out, calls)
	}
}

type badKindCtx struct{ plainCtx }

func (c badKindCtx) ForKind(contract.Kind) (contract.Ctx, string, error) {
	return c, "bad", errors.New("not declared")
}
func (c badKindCtx) ForProfile(string) (contract.Ctx, error) { return c, nil }

func TestResumeLegacyRefuses(t *testing.T) {
	var calls []string
	io := scripted(&calls)
	io.Legacy = func() error { return errors.New("legacy") }
	if out := ResumeSession(io, plainCtx{}, bd.Bead{ID: "x"}, session.Info{}); !out.Refused || len(calls) != 0 {
		t.Errorf("legacy not refused: %+v", out)
	}
}

func TestClassify(t *testing.T) {
	const wt = "/tmp/mugicrew-wt-orphan/wt"
	var calls []string
	io := scripted(&calls)
	if got := Classify(io, wt, "effort/x"); got.Holder != HolderOrphan {
		t.Errorf("orphan: %+v", got)
	}
	io.Sessions = func() (map[string]session.Info, error) {
		return map[string]session.Info{"s1": {Worktree: wt}}, nil
	}
	if got := Classify(io, wt, "effort/x"); got.Holder != HolderSession || got.Bead != "s1" {
		t.Errorf("session: %+v", got)
	}
	io = scripted(&calls)
	afkBead := bd.Bead{ID: "afk1", Kind: contract.KindBuild, Status: "in_progress", Parent: "cp"}
	d, err := route.Route(afkBead)
	if err != nil {
		t.Fatal(err)
	}
	io.LiveAFK = func() ([]bd.Bead, error) { return []bd.Bead{afkBead}, nil }
	if got := Classify(io, wt, d.Branch); got.Holder != HolderAFK || got.Bead != "afk1" {
		t.Errorf("afk: %+v", got)
	}
	io = scripted(&calls)
	io.Sessions = func() (map[string]session.Info, error) { return nil, errors.New("tmux") }
	if got := Classify(io, wt, "effort/x"); got.Holder != HolderUnknown {
		t.Errorf("failed session read: %+v", got)
	}
	io = scripted(&calls)
	io.LiveAFK = func() ([]bd.Bead, error) { return nil, errors.New("bd") }
	if got := Classify(io, wt, "effort/x"); got.Holder != HolderUnknown {
		t.Errorf("failed AFK read: %+v", got)
	}
	io = scripted(&calls)
	if got := Classify(io, "/home/me/repo", "effort/x"); got.Holder != HolderUnknown {
		t.Errorf("non-mugicrew holder: %+v", got)
	}
}
