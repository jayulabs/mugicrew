package jinbe

import (
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/nami"
)

// chartGateRun runs a Chart's Landing under the local strategy with a commit ahead of main.
func chartGateRun(t *testing.T, r *jinbeSeamRec) (error, []eventlogtest.Event) {
	t.Helper()
	r.gated, r.head, r.rewritten = true, "cafef00d", true
	evs := eventlogtest.Capture(t)
	stubJinbeSeams(t, r)
	err := chartLandingRun(r, "cafef00d")
	return err, *evs
}

// A builder failure, under the nix gate and the command gate, lands nothing, closes the
// Landing obsolete: build failed and files one gate-failed chart-conflict on the Chart (ADR 0443).
func TestChartGateBuilderFailureFilesAGateFailedChartConflict(t *testing.T) {
	for name, tc := range map[string]struct {
		spec     cfglayer.GateSpec
		fail     *looplock.BuilderError
		evidence string
		field    string
	}{
		"nix":     {cfglayer.GateSpec{Kind: cfglayer.GateNix, Value: "mugicrew"}, &looplock.BuilderError{Drv: "/nix/store/x.drv", Log: "boom"}, "Drv: /nix/store/x.drv", "drv"},
		"command": {cmdSpec, &looplock.BuilderError{Exit: 2, Log: "boom"}, "Exit: 2", "exit"},
	} {
		t.Run(name, func(t *testing.T) {
			r := &jinbeSeamRec{gateErr: tc.fail}
			err, evs := chartGateRunWith(t, r, tc.spec, tc.fail)
			if err != nil || len(r.landed) != 0 {
				t.Fatalf("err %v landed %v, want nothing landed", err, r.landed)
			}
			if !slices.Equal(r.reasons(), []string{"obsolete: build failed"}) {
				t.Errorf("reasons %v", r.reasons())
			}
			if len(r.spawned()) != 1 {
				t.Fatalf("spawned %+v, want exactly one chart-conflict", r.spawned())
			}
			c := r.spawned()[0]
			if c.Kind != contract.KindChartConflict || c.Title != "a chart fails the land gate" || !slices.Equal(c.DiscoveredFrom, []string{"ws-land"}) {
				t.Errorf("chart-conflict = %+v", c)
			}
			base, _ := git.ParseBase(c.Description)
			tip, _ := git.ParseTip(c.Description)
			if base != "base1" || tip != "cafef00d" || nami.BodyVariant(c.Description) != nami.ConflictGateFailed {
				t.Errorf("pins %q %q variant %q in %q", base, tip, nami.BodyVariant(c.Description), c.Description)
			}
			for _, want := range []string{"branch: chart/ws-cp", tc.evidence, "```\nboom\n```", "Repro: "} {
				if !strings.Contains(c.Description, want) {
					t.Errorf("body missing %q:\n%s", want, c.Description)
				}
			}
			e := evs[len(evs)-1]
			if e.Name != "gate.failed" || e.Level != slog.LevelError || e.Attrs["chart_conflict"] != "ws-cp.1" || e.Attrs["critique"] != nil || e.Attrs[tc.field] == nil {
				t.Errorf("gate.failed = %+v", e)
			}
		})
	}
}

// chartGateRunWith is chartGateRun with the gate spec and the command runner's failure set.
func chartGateRunWith(t *testing.T, r *jinbeSeamRec, spec cfglayer.GateSpec, fail error) (error, []eventlogtest.Event) {
	t.Helper()
	t.Chdir(t.TempDir()) // a command gate runs at git.TopLevelOf("."): root it in a scratch repo
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	r.gated, r.head, r.rewritten = true, "cafef00d", true
	evs := eventlogtest.Capture(t)
	stubJinbeSeams(t, r)
	gateSpec = func() cfglayer.GateSpec { return spec }
	old := gateCommand
	t.Cleanup(func() { gateCommand = old })
	gateCommand = func(string, string) error { return fail }
	err := chartLandingRun(r, "cafef00d")
	return err, *evs
}

// An infra failure leaves the Chart's Landing open and files nothing; no gate key skips and lands.
func TestChartGateInfraAndNoKey(t *testing.T) {
	t.Run("infra", func(t *testing.T) {
		r := &jinbeSeamRec{gateErr: &looplock.InfraError{Err: errors.New("no nix"), Tail: "tail"}}
		err, evs := chartGateRun(t, r)
		if err == nil || len(r.closed()) != 0 || len(r.spawned()) != 0 || evs[len(evs)-1].Name != "gate.infra" {
			t.Errorf("err %v closed %v spawned %v events %v", err, r.closed(), r.spawned(), eventlogtest.Names(evs))
		}
	})
	t.Run("both keys", func(t *testing.T) {
		r := &jinbeSeamRec{}
		r.gated, r.head, r.rewritten = true, "cafef00d", true
		evs := eventlogtest.Capture(t)
		stubJinbeSeams(t, r)
		gateSpec = func() cfglayer.GateSpec { return cfglayer.GateSpec{Err: errors.New("both")} }
		err := chartLandingRun(r, "cafef00d")
		if err == nil || len(r.closed()) != 0 || r.gates != 0 || eventlogtest.Names(*evs)[0] != "gate.infra" {
			t.Errorf("err %v closed %v events %v", err, r.closed(), eventlogtest.Names(*evs))
		}
	})
	t.Run("no key", func(t *testing.T) {
		r := &jinbeSeamRec{}
		r.gated, r.head, r.rewritten = true, "cafef00d", true
		evs := eventlogtest.Capture(t)
		stubJinbeSeams(t, r)
		gateSpec = func() cfglayer.GateSpec { return cfglayer.GateSpec{} }
		err := chartLandingRun(r, "cafef00d")
		if err != nil || r.gates != 0 || len(r.landed) != 1 || eventlogtest.Names(*evs)[0] != "gate.skipped" {
			t.Errorf("err %v gates %d landed %v events %v", err, r.gates, r.landed, eventlogtest.Names(*evs))
		}
	})
}

// An open gate-failed chart-conflict at the same (pin, base) dedupes without a gate run; one
// at another pin or another base does not.
func TestChartGateDedupesOnTheSamePinAndBase(t *testing.T) {
	kid := func(base, tip string) bd.Bead {
		return bd.Bead{ID: "ws-gf", Kind: contract.KindChartConflict, Status: "open",
			Description: git.BasePin(base) + "\n" + git.TipPin(tip) + "\nvariant: gate-failed"}
	}
	t.Run("same pin and base", func(t *testing.T) {
		r := &jinbeSeamRec{kids: []bd.Bead{kid("base1", "cafef00d")}}
		err, evs := chartGateRun(t, r)
		if err != nil || r.gates != 0 || len(r.spawned()) != 0 || !slices.Equal(r.reasons(), []string{"obsolete: build failed"}) {
			t.Fatalf("err %v gates %d spawned %v reasons %v", err, r.gates, r.spawned(), r.reasons())
		}
		if e := evs[len(evs)-1]; e.Name != "gate.failed" || e.Attrs["chart_conflict"] != "deduped" || fmt.Sprint(e.Attrs["dur_ms"]) != "0" {
			t.Errorf("gate.failed = %+v", e)
		}
	})
	for name, k := range map[string]bd.Bead{"another pin": kid("base1", "old"), "another base": kid("old", "cafef00d")} {
		t.Run(name, func(t *testing.T) {
			r := &jinbeSeamRec{kids: []bd.Bead{k}}
			if _, _ = chartGateRun(t, r); r.gates != 1 {
				t.Errorf("gates %d, want the gate to run", r.gates)
			}
		})
	}
}

// Mainline moving under the gate three times leaves the Landing open with gate.pending.
func TestChartGateMainlineMovingIsPending(t *testing.T) {
	moved := &git.BaseMoved{}
	r := &jinbeSeamRec{landErrs: []error{moved, moved, moved}}
	err, evs := chartGateRun(t, r)
	if err != nil || len(r.closed()) != 0 || evs[len(evs)-1].Name != "gate.pending" {
		t.Errorf("err %v closed %v events %v", err, r.closed(), eventlogtest.Names(evs))
	}
}

// The Chart branch advancing past the pin closes the Landing obsolete without a gate.
func TestChartGateBranchAdvancedPastThePin(t *testing.T) {
	r := &jinbeSeamRec{composePins: []string{"newtip"}}
	if err, _ := chartGateRun(t, r); err != nil || r.gates != 0 || !slices.Equal(r.reasons(), []string{"obsolete: branch advanced without landing"}) {
		t.Errorf("err %v gates %d reasons %v", err, r.gates, r.reasons())
	}
}

// A rebase conflict or number clash at compose files the existing variant and never builds.
func TestChartGateComposeConflictNeverBuilds(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		variant string
	}{
		"rebase": {&git.RebaseConflict{Base: "basesha"}, nami.ConflictRebase},
		"clash":  {&git.NumberClash{Base: "basesha", Clashes: []string{"docs/adr/0031-a.md"}}, nami.ConflictNumberClash},
	} {
		t.Run(name, func(t *testing.T) {
			r := &jinbeSeamRec{composeErr: tc.err}
			err, _ := chartGateRun(t, r)
			if err != nil || r.gates != 0 || len(r.spawned()) != 1 || nami.BodyVariant(r.spawned()[0].Description) != tc.variant || !slices.Equal(r.reasons(), []string{"obsolete: conflict"}) {
				t.Errorf("err %v gates %d spawned %v reasons %v", err, r.gates, r.spawned(), r.reasons())
			}
		})
	}
}

// The gate-failed chart-conflict is born under the Landing's claim, discovered-from the
// Landing; an unclaimed requested chart-conflict on the Chart is closed superseded: and linked.
func TestChartGateFailedConflictIsBornUnderTheLandingsClaimAndSupersedesARequest(t *testing.T) {
	r := &jinbeSeamRec{head: "cafef00d"}
	chart := bd.Bead{ID: "ws-cp", Kind: contract.KindChart, Title: "a chart", Status: "in_progress"}
	req := bd.Bead{ID: "ws-req", Kind: contract.KindChartConflict, Parent: "ws-cp", Status: "open",
		Description: nami.ChartConflictBody("ws-cp", "b", "t", nami.ConflictRequested, nil)}
	g := seedJinbe(t, r, openLanding("cafef00d"), chart, req)
	fail := &looplock.BuilderError{Drv: "/nix/store/x.drv", Log: "boom"}
	err := gateOutcome(g.Bead("ws-land"), g.Bead("ws-cp"), gateFollowUpFor(g.Bead("ws-cp")), fail, "basesha", "cafef00d", cfglayer.GateSpec{Kind: cfglayer.GateNix, Value: "check"}, legs{}, 5, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	found, err := g.Edges("ws-land", bd.Up, "discovered-from")
	if err != nil || len(found) != 1 || found[0].Kind != contract.KindChartConflict || nami.BodyVariant(found[0].Description) != nami.ConflictGateFailed {
		t.Fatalf("discovered-from the Landing %v err %v, want one gate-failed chart-conflict", found, err)
	}
	if q := g.Bead("ws-req"); q.Open() || q.CloseReason != "superseded: a chart fails the land gate" {
		t.Errorf("requested rebase %s %q, want closed superseded", q.Status, q.CloseReason)
	}
	if l := g.Bead("ws-land"); l.Open() || l.CloseReason != "obsolete: build failed" {
		t.Errorf("Landing %s %q", l.Status, l.CloseReason)
	}
}

// An open chart-conflict of any other variant absorbs the failure: nothing is filed and the
// Landing closes obsolete: build failed (accepted limit, ADR 0443).
func TestChartGateOtherOpenChartConflictAbsorbsTheFailure(t *testing.T) {
	r := &jinbeSeamRec{gateErr: &looplock.BuilderError{Drv: "x", Log: "boom"},
		kids: []bd.Bead{{ID: "ws-rc", Kind: contract.KindChartConflict, Status: "open", Description: "variant: rebase-conflict"}}}
	err, evs := chartGateRun(t, r)
	if err != nil || len(r.spawned()) != 0 || !slices.Equal(r.reasons(), []string{"obsolete: build failed"}) || evs[len(evs)-1].Attrs["chart_conflict"] != "absorbed" {
		t.Errorf("err %v spawned %v reasons %v events %+v", err, r.spawned(), r.reasons(), evs)
	}
}

// The gate-failed body is pure: both gate kinds, root and nested; the variant reader and
// both pin parsers read it back.
func TestGateFailedChartConflictBody(t *testing.T) {
	for name, tc := range map[string]struct {
		g     gateRanInfo
		wants []string
	}{
		"nix root":       {gateRanInfo{Attr: "mugicrew", Drv: "d.drv", Log: "l\n"}, []string{"Drv: d.drv", "```\nl\n```", "nix build .#mugicrew -L` at the repo root."}},
		"nix nested":     {gateRanInfo{Attr: "kid", Drv: "d.drv", Log: "l", Dir: "kid"}, []string{"Drv: d.drv", "at the root of the nested repo `kid` (git -C kid)."}},
		"command root":   {gateRanInfo{Command: "make test", Exit: 3, Log: "l"}, []string{"Exit: 3", "`sh -c 'make test'` at the repo root, in the loop's environment."}},
		"command nested": {gateRanInfo{Command: "make test", Exit: 3, Log: "l", Dir: "kid"}, []string{"Exit: 3", "at the root of the nested repo `kid` (git -C kid), in the loop's environment."}},
	} {
		t.Run(name, func(t *testing.T) {
			body := nami.GateFailedChartConflictBody("c1", "bsha", "tsha", gateEvidence(tc.g))
			for _, want := range append(tc.wants, "branch: chart/c1", "ADR 0443", "docs") {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %q:\n%s", want, body)
				}
			}
			if b, _ := git.ParseBase(body); b != "bsha" {
				t.Errorf("base %q", b)
			}
			if tp, _ := git.ParseTip(body); tp != "tsha" {
				t.Errorf("tip %q", tp)
			}
			if v := nami.BodyVariant(body); v != "gate-failed" {
				t.Errorf("variant %q", v)
			}
		})
	}
}

// A nested Chart's Landing is gated by its context's gate key in the child repo's root, and
// the body's repro names the nested repo's root.
func TestNestedChartGateRunsInTheChildRootAndNamesItInTheRepro(t *testing.T) {
	child, g := nestedWS(t)
	g(string(child), "branch", "chart/ws-cp", "checkpoint/ws-cp")
	r := &jinbeSeamRec{rewritten: true}
	nestedSeams(t, r, "repo:child")
	r.rg.Mutate("ws-cp", func(b *bd.Bead) { b.Kind, b.Title = contract.KindChart, "a chart" })
	tip := g(string(child), "rev-parse", "chart/ws-cp")
	var ctxName, dir string
	contextGateSpec = func(_, name string) cfglayer.GateSpec {
		ctxName = name
		return cfglayer.GateSpec{Kind: cfglayer.GateCommand, Value: "go test ./..."}
	}
	gateSpec = func() cfglayer.GateSpec {
		t.Error("top-level gate read for a nested Chart")
		return cfglayer.GateSpec{}
	}
	old := gateCommand
	gateCommand = func(d, _ string) error { dir = d; return &looplock.BuilderError{Exit: 1, Log: "bad"} }
	t.Cleanup(func() { contextGateSpec = cfglayer.ResolveContextGate; gateCommand = old })
	if err := reconcileLanding(r.landing(tip)); err != nil {
		t.Fatal(err)
	}
	if ctxName != "child" || filepath.Base(dir) != "child" {
		t.Errorf("ctx %q dir %q", ctxName, dir)
	}
	if len(r.spawned()) != 1 || !strings.Contains(r.spawned()[0].Description, "at the root of the nested repo `child` (git -C child), in the loop's environment.") {
		t.Errorf("spawned %v", r.spawned())
	}
}
