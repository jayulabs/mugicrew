package launch

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/session"
)

// graphIO scripts the fresh reads over a fixed set of beads, in list shape.
func graphIO(calls *[]string, beads ...bd.Bead) IO {
	io := scripted(calls)
	rec := func(s string) { *calls = append(*calls, s) }
	io.StampModes = func() { rec("stamp") }
	io.Lock = func(id string) (func(), error) { rec("lock " + id); return func() { rec("unlock " + id) }, nil }
	io.DropOrphan = func(wt string) error { rec("drop " + wt); return nil }
	io.ListWithAncestors = func(id string) ([]bd.Bead, error) {
		rec("list-with-ancestors " + id)
		var out []bd.Bead
		for cur := id; cur != ""; {
			i := slices.IndexFunc(beads, func(b bd.Bead) bool { return b.ID == cur })
			if i < 0 {
				break
			}
			out = append(out, beads[i])
			cur = beads[i].Parent
		}
		return out, nil
	}
	io.ListByID = func(ids []string) ([]bd.Bead, error) {
		rec("list-by-id " + strings.Join(ids, ","))
		var out []bd.Bead
		for _, b := range beads {
			if slices.Contains(ids, b.ID) {
				out = append(out, b)
			}
		}
		return out, nil
	}
	return io
}

func TestReadStampsModesFirstAndReadsListShape(t *testing.T) {
	var calls []string
	b := bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open", BlockedBy: []string{"gone", "dep"}}
	io := graphIO(&calls, b, bd.Bead{ID: "dep", Status: "open", Kind: contract.KindResearch})
	f, err := Read(io, "x")
	if err != nil {
		t.Fatal(err)
	}
	if calls[0] != "stamp" {
		t.Errorf("first call = %q, want stamp (%v)", calls[0], calls)
	}
	if slices.Contains(calls, "show x") {
		t.Errorf("the single-bead show read was used: %v", calls)
	}
	if len(f.Blockers) != 1 || f.Blockers[0].ID != "dep" {
		t.Errorf("blockers = %v, want only dep (a bead bd no longer has counts as closed)", f.Blockers)
	}
}

func TestReadFailedSessionReadIsAnError(t *testing.T) {
	var calls []string
	io := graphIO(&calls, bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"})
	io.Sessions = func() (map[string]session.Info, error) { return nil, errors.New("tmux broke") }
	if _, err := Read(io, "x"); err == nil {
		t.Fatal("a failed session read was read as no session")
	}
	res := Run(io, plainCtx{}, crewFor(t, contract.KindGrilling), "x", Inputs{})
	if res.Outcome.Err == nil || slices.Contains(calls, "start x") || slices.Contains(calls, "claim x") {
		t.Errorf("launched on a failed session read: err=%v calls=%v", res.Outcome.Err, calls)
	}
}

func TestRunHoldNeedsAcknowledgement(t *testing.T) {
	b := bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open", BlockedBy: []string{"dep"}}
	dep := bd.Bead{ID: "dep", Status: "open", Kind: contract.KindResearch}
	var calls []string
	io := graphIO(&calls, b, dep)
	res := Run(io, plainCtx{}, crewFor(t, b.Kind), "x", Inputs{})
	if res.Hold == nil || len(res.Hold.Blockers) != 1 {
		t.Fatalf("hold = %+v, want one blocker", res.Hold)
	}
	if slices.Contains(calls, "claim x") || slices.Contains(calls, "start x") {
		t.Errorf("an unacknowledged hold ran something: %v", calls)
	}
	calls = nil
	res = Run(io, plainCtx{}, crewFor(t, b.Kind), "x", Inputs{AllowHold: true})
	if res.Hold != nil || res.Outcome.Err != nil || !slices.Contains(calls, "start x") {
		t.Errorf("acknowledged hold: res=%+v calls=%v", res, calls)
	}
}

func TestRunHoldsLockAroundReadAndStartAndReleases(t *testing.T) {
	var calls []string
	io := graphIO(&calls, bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"})
	Run(io, plainCtx{}, crewFor(t, contract.KindGrilling), "x", Inputs{})
	i := func(s string) int { return slices.Index(calls, s) }
	if !(i("lock x") < i("stamp") && i("stamp") < i("start x") && i("start x") < i("unlock x")) {
		t.Errorf("order = %v", calls)
	}
}

func TestRunLockRefusalRunsNothing(t *testing.T) {
	var calls []string
	io := graphIO(&calls, bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "open"})
	io.Lock = func(id string) (func(), error) {
		return nil, errors.New("a launch of x is still in progress: launch lock /l is still held")
	}
	res := Run(io, plainCtx{}, crewFor(t, contract.KindGrilling), "x", Inputs{})
	if !res.Outcome.Refused || res.Outcome.Err == nil || !strings.Contains(res.Outcome.Err.Error(), "still in progress") {
		t.Errorf("res = %+v", res)
	}
	if slices.Contains(calls, "start x") {
		t.Errorf("started without the lock: %v", calls)
	}
}

func TestRunSessionWinsUnderTheLock(t *testing.T) {
	b := bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "closed"}
	for _, c := range []struct {
		state session.State
		want  Action
		call  string
	}{{session.Alive, Reattach, ""}, {session.Exited, Resume, "resume x"}} {
		var calls []string
		io := graphIO(&calls, b)
		io.Sessions = func() (map[string]session.Info, error) {
			return map[string]session.Info{"x": {State: c.state, Session: "s"}}, nil
		}
		res := Run(io, plainCtx{}, crewFor(t, b.Kind), "x", Inputs{})
		if res.Action != c.want || res.Hold != nil || (c.call != "" && !slices.Contains(calls, c.call)) || slices.Contains(calls, "start x") {
			t.Errorf("%v: res=%+v calls=%v", c.state, res, calls)
		}
	}
}

func TestRunRefusesStrandedUnderTheLock(t *testing.T) {
	var calls []string
	io := graphIO(&calls, bd.Bead{ID: "x", Kind: contract.KindGrilling, Status: "in_progress"})
	res := Run(io, plainCtx{}, crewFor(t, contract.KindGrilling), "x", Inputs{})
	if res.Refusal != RefuseStranded || !res.Outcome.Refused || slices.Contains(calls, "start x") {
		t.Errorf("res=%+v calls=%v", res, calls)
	}
}

func TestDropOrphanUnderLock(t *testing.T) {
	wt := "/tmp/mugicrew-wt-1/wt"
	for _, c := range []struct {
		name     string
		sessions map[string]session.Info
		afk      []bd.Bead
		wantDrop bool
		holder   HolderKind
	}{
		{"still an orphan", nil, nil, true, HolderOrphan},
		{"a session holds it now", map[string]session.Info{"other": {State: session.Alive, Worktree: wt}}, nil, false, HolderSession},
		{"a live AFK effort holds it", nil, []bd.Bead{{ID: "afk", Kind: contract.KindBuild, Status: "in_progress", Parent: "cp"}}, false, HolderAFK},
	} {
		var calls []string
		io := graphIO(&calls)
		io.Sessions = func() (map[string]session.Info, error) { return c.sessions, nil }
		io.LiveAFK = func() ([]bd.Bead, error) { return c.afk, nil }
		branch := "effort/x"
		for _, a := range c.afk {
			d, err := route.Route(a)
			if err != nil {
				t.Fatal(err)
			}
			branch = d.Branch
		}
		bz := Busy{Path: wt, Branch: branch, Holder: HolderOrphan}
		got, dropped, err := DropOrphan(io, bz)
		if err != nil {
			t.Fatal(err)
		}
		if dropped != c.wantDrop || slices.Contains(calls, "drop "+wt) != c.wantDrop || got.Holder != c.holder {
			t.Errorf("%s: dropped=%v holder=%v calls=%v", c.name, dropped, got.Holder, calls)
		}
	}
}

func TestDropOrphanFailedSessionReadDropsNothing(t *testing.T) {
	var calls []string
	io := graphIO(&calls)
	io.Sessions = func() (map[string]session.Info, error) { return nil, errors.New("x") }
	got, dropped, _ := DropOrphan(io, Busy{Path: "/tmp/mugicrew-wt-1/wt", Holder: HolderOrphan})
	if dropped || got.Holder == HolderOrphan {
		t.Errorf("dropped=%v holder=%v", dropped, got.Holder)
	}
}
