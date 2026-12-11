package rebase

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

type rec struct {
	fetched  []string
	repo     git.Repo
	headRepo git.Repo
	order    []string
}

// fake builds scripted git and forge seams; the bd half is a per-test bdtest graph.
func fake(r *rec) Seams {
	return Seams{
		Repo:      func(bd.Bead) (git.Repo, string) { return r.repo, "" },
		Strategy:  func() (string, error) { return git.LandStrategyLocal, nil },
		Fetch:     func(git.Repo) error { r.order = append(r.order, "fetch"); return nil },
		HasBranch: func(git.Repo, string) bool { return true },
		Landed:    func(git.Repo, string) (bool, error) { return false, nil },
		Base:      func(git.Repo) (string, error) { r.order = append(r.order, "base"); return "base1", nil },
		Head: func(rp git.Repo, ref string) (string, error) {
			r.headRepo = rp
			return "tip1", nil
		},
		IsAncestor: func(git.Repo, string, string) bool { return false },
		FindOpenMR: func(git.Repo, string) (*forge.MR, error) { return nil, nil },
	}
}

// created is the beads Request filed under the container.
func created(f *bdtest.Fake) []bd.Bead { return f.CreatedByRun() }

func open(kind contract.Kind) bd.Bead {
	return bd.Bead{ID: "mc-c", Kind: kind, Title: "My chart", Status: "open"}
}

// standing is an open child of the container that Request's spawn finds instead of filing.
func standing(kind contract.Kind, desc string) bd.Bead {
	return bd.Bead{ID: "mc-old", Kind: kind, Title: "old", Description: desc, Status: "open", Parent: "mc-c"}
}

func TestRequest(t *testing.T) {
	gitlab := func(s *Seams) { s.Strategy = func() (string, error) { return git.LandStrategyGitlab, nil } }
	tests := []struct {
		name   string
		beads  []bd.Bead // the seeded graph; none seeds nothing, so mc-c is not found
		tweak  func(*Seams)
		want   Result
		reason string
		warn   string
	}{
		{"filed checkpoint", []bd.Bead{open(contract.KindCheckpoint)}, nil, Filed, "", ""},
		{"filed chart", []bd.Bead{open(contract.KindChart)}, nil, Filed, "", ""},
		{"other kind", []bd.Bead{open(contract.KindErrand)}, nil, Refused, "errand", ""},
		{"closed", []bd.Bead{{ID: "mc-c", Kind: contract.KindChart, Status: "closed"}}, nil, Refused, "closed", ""},
		{"no bead", nil, nil, Refused, "no such bead", ""},
		{"no branch", []bd.Bead{open(contract.KindChart)}, func(s *Seams) { s.HasBranch = func(git.Repo, string) bool { return false } }, Refused, "no branch", ""},
		{"landed", []bd.Bead{open(contract.KindChart)}, func(s *Seams) { s.Landed = func(git.Repo, string) (bool, error) { return true, nil } }, Refused, "landed", ""},
		{"already on mainline", []bd.Bead{open(contract.KindChart)}, func(s *Seams) { s.IsAncestor = func(git.Repo, string, string) bool { return true } }, AlreadyOnMain, "", ""},
		{"already requested", []bd.Bead{open(contract.KindCheckpoint), standing(contract.KindConflict, "Base: b0\nvariant: requested")}, nil, AlreadyRequested, "", ""},
		{"open conflict", []bd.Bead{open(contract.KindCheckpoint), standing(contract.KindConflict, "rebase conflict\nBase: b0\nTip: t0")}, nil, OpenConflict, "", ""},
		{"mr warning", []bd.Bead{open(contract.KindChart)}, func(s *Seams) {
			gitlab(s)
			s.FindOpenMR = func(git.Repo, string) (*forge.MR, error) { return &forge.MR{WebURL: "http://mr/1"}, nil }
		}, Filed, "", "http://mr/1"},
		{"mr lookup fails", []bd.Bead{open(contract.KindChart)}, func(s *Seams) {
			gitlab(s)
			s.FindOpenMR = func(git.Repo, string) (*forge.MR, error) { return nil, errors.New("429") }
		}, Filed, "", "could not check for an open MR"},
		{"local strategy skips MR lookup", []bd.Bead{open(contract.KindChart)}, func(s *Seams) {
			s.FindOpenMR = func(git.Repo, string) (*forge.MR, error) { t.Error("MR looked up off gitlab"); return nil, nil }
		}, Filed, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := bdtest.New(t, tc.beads...)
			s := fake(&rec{})
			if tc.tweak != nil {
				tc.tweak(&s)
			}
			out, err := Request(s, "mc-c")
			if err != nil || out.Result != tc.want {
				t.Fatalf("got %+v, %v; want result %v", out, err, tc.want)
			}
			if !strings.Contains(out.Reason, tc.reason) || !strings.Contains(out.Warning, tc.warn) || (tc.warn != "" && out.Warning == "") {
				t.Errorf("reason %q warning %q, want %q / %q", out.Reason, out.Warning, tc.reason, tc.warn)
			}
			if tc.want != Filed && len(created(f)) != 0 {
				t.Errorf("a %v filed %v", tc.want, created(f))
			}
			if tc.name == "open conflict" && out.Base != "b0" {
				t.Errorf("open conflict Base = %q, want b0", out.Base)
			}
		})
	}
}

func TestFiledShape(t *testing.T) {
	f := bdtest.New(t, open(contract.KindCheckpoint))
	r := &rec{repo: "/ws/child"}
	s := fake(r)
	s.Strategy = func() (string, error) { return git.LandStrategyGitlab, nil }
	out, err := Request(s, "mc-c")
	if err != nil || out.Result != Filed {
		t.Fatalf("got %+v, %v", out, err)
	}
	kids := created(f)
	if len(kids) != 1 || out.ID != kids[0].ID || kids[0].Parent != "mc-c" || kids[0].Kind != contract.KindConflict || kids[0].Title != nami.RequestedCheckpointTitle("mc-c") {
		t.Fatalf("filed %+v under mc-c, outcome %+v", kids, out)
	}
	desc := kids[0].Description
	if b, _ := git.ParseBase(desc); b != "base1" {
		t.Errorf("Base pin = %q", b)
	}
	if tp, _ := git.ParseTip(desc); tp != "tip1" || nami.BodyVariant(desc) != nami.ConflictRequested {
		t.Errorf("body %q", desc)
	}
	if r.headRepo != "/ws/child" {
		t.Errorf("tip read in %q, want the nested child repo", r.headRepo)
	}
	if strings.Join(r.order, ",") != "fetch,base" {
		t.Errorf("order %v: gitlab must fetch before pinning", r.order)
	}

	f = bdtest.New(t, open(contract.KindChart))
	Request(fake(&rec{}), "mc-c")
	kids = created(f)
	if len(kids) != 1 || kids[0].Kind != contract.KindChartConflict || kids[0].Title != "My chart rebases onto main" || nami.BodyVariant(kids[0].Description) != nami.ConflictRequested {
		t.Errorf("chart spawn %+v", kids)
	}
}

func TestInfraErrorFilesNothing(t *testing.T) {
	f := bdtest.New(t, open(contract.KindChart))
	s := fake(&rec{})
	s.Strategy = func() (string, error) { return git.LandStrategyGitlab, nil }
	s.Fetch = func(git.Repo) error { return errors.New("offline") }
	if _, err := Request(s, "mc-c"); err == nil || len(created(f)) != 0 {
		t.Errorf("err %v, filed %v: a failed fetch must error and file nothing", err, created(f))
	}
}

func TestRequestShowOutageIsAnErrorNotARefusal(t *testing.T) {
	f := bdtest.New(t, open(contract.KindChart))
	f.FailOn("Show", "mc-c", errors.New("dolt unreachable"))
	if out, err := Request(fake(&rec{}), "mc-c"); err == nil {
		t.Fatalf("got %+v, nil; want the infrastructure error", out)
	}
}

// The Conflict and chart-conflict spawns file as the run's own creates under the fake, which reports any
// ADR 0070 violation. The pinned accepted-race token itself is pinned in bd/accepted_race_test.go.
func TestRequestSpawnFilesUnderTheFake(t *testing.T) {
	for _, kind := range []contract.Kind{contract.KindCheckpoint, contract.KindChart} {
		f := bdtest.New(t, open(kind))
		if out, err := Request(fake(&rec{}), "mc-c"); err != nil || out.Result != Filed {
			t.Fatalf("%s: got %+v, %v", kind, out, err)
		}
		if n := len(created(f)); n != 1 {
			t.Errorf("%s: filed %d beads, want 1", kind, n)
		}
	}
}

func TestRequestEdgesBehindMainlineMembers(t *testing.T) {
	member := func(id string, labels ...string) bd.Bead {
		return bd.Bead{ID: id, Status: "open", Parent: "mc-c", Labels: labels}
	}
	graph := func(kind contract.Kind, extra ...bd.Bead) []bd.Bead {
		return append([]bd.Bead{open(kind), member("mc-p", "paused:behind-mainline"), member("mc-q", "paused:not-built"), member("mc-r")}, extra...)
	}
	tests := []struct {
		name  string
		beads []bd.Bead
		edged int
		// blocker is "" for the filed child, resolved after the run
		standing string
	}{
		{"filed", graph(contract.KindCheckpoint), 1, ""},
		{"already requested", graph(contract.KindCheckpoint, standing(contract.KindConflict, "Base: b0\nvariant: requested")), 1, "mc-old"},
		{"chart writes no edges", graph(contract.KindChart), 0, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := bdtest.New(t, tc.beads...)
			r := &rec{}
			out, err := Request(fake(r), "mc-c")
			if err != nil || len(out.Edged) != tc.edged {
				t.Fatalf("got %+v, %v", out, err)
			}
			calls := strings.Join(f.Calls(), ";")
			if tc.edged == 0 {
				if strings.Contains(calls, "AddEdge") || strings.Contains(calls, "RemoveLabel") {
					t.Errorf("calls %v on a chart", f.Calls())
				}
				return
			}
			blocker := tc.standing
			if blocker == "" {
				blocker = out.ID
			}
			p := f.Bead("mc-p")
			if !slices.Contains(p.BlockedBy, blocker) || slices.Contains(p.Labels, "paused:behind-mainline") {
				t.Errorf("mc-p blocked by %v labels %v, want edge to %s and the pause lifted", p.BlockedBy, p.Labels, blocker)
			}
			if q := f.Bead("mc-q"); len(q.BlockedBy) != 0 || !slices.Contains(q.Labels, "paused:not-built") {
				t.Errorf("mc-q touched: %+v", q)
			}
			// ADR 0463 (mugicrew-session-tests-split-cross-seam-order…) item 1: the bd half of the order
			// reads off the Core's calls, the git half (base) off the git record.
			edge := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "AddEdge mc-p") })
			lift := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "RemoveLabel mc-p") })
			if edge < 0 || lift < 0 || edge > lift {
				t.Errorf("calls %v: edge must precede lift", f.Calls())
			}
			if strings.Join(r.order, ",") != "base" {
				t.Errorf("git order %v", r.order)
			}
		})
	}
}

// Under push the helper-free fetch runs before the landed read; local fetches nothing.
func TestPushFetchesBeforeLandedRead(t *testing.T) {
	for strat, want := range map[string]string{git.LandStrategyPush: "pushfetch,base", git.LandStrategyLocal: "base"} {
		bdtest.New(t, open(contract.KindChart))
		r := &rec{}
		s := fake(r)
		s.Strategy = func() (string, error) { return strat, nil }
		s.Fetch = func(git.Repo) error { t.Fatal("gitlab fetch"); return nil }
		s.FetchPush = func(git.Repo) error { r.order = append(r.order, "pushfetch"); return nil }
		if _, err := Request(s, "mc-c"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(r.order, ","); got != want {
			t.Errorf("%s: order %q, want %q", strat, got, want)
		}
	}
}

// On a synced graph a request on another Device's stamp refuses with the one line and files
// nothing; this Device's stamp, no stamp and a graph without a sync remote file.
func TestRequestForeignDeviceStamp(t *testing.T) {
	for _, c := range []struct {
		name, stamp string
		sync, deny  bool
	}{{"other", "other", true, true}, {"mine", "here", true, false}, {"unstamped", "", true, false}, {"no remote", "other", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			b := open(contract.KindCheckpoint)
			if c.stamp != "" {
				b.Labels = []string{"device:" + c.stamp}
			}
			f := bdtest.New(t, b)
			t.Cleanup(bd.PinActor("me@here")) // after the graph: its stub pins its own actor
			t.Cleanup(bd.PinSyncRemote(c.sync))
			r := &rec{}
			out, err := Request(fake(r), b.ID)
			if err != nil {
				t.Fatal(err)
			}
			if c.deny {
				if out.Result != Refused || out.Reason != "branch on Device other" || len(created(f)) != 0 || len(r.order) != 0 {
					t.Errorf("out %+v, rec %+v, filed %v: want the refusal and nothing written", out, r, created(f))
				}
			} else if out.Result != Filed {
				t.Errorf("out %+v, want Filed", out)
			}
		})
	}
}
