package approvalmode

import (
	"errors"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
)

func TestResolve(t *testing.T) {
	marked := bd.Bead{ID: "a", Labels: []string{registry.AutoApproveFailedLabel}}
	plain := bd.Bead{ID: "a"}
	cases := []struct {
		name string
		b    bd.Bead
		on   bool
		want Decision
	}{
		{"failed marker beats the bool", marked, true, Decision{Mode: registry.HITL, Reason: Failed}},
		{"bool on falls through AFK with its source", plain, true, Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "local"}},
		{"bool off falls through HITL", plain, false, Decision{Mode: registry.HITL, Reason: Fallthrough, Source: "local"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(tc.b, bd.Bead{}, nil, Rules{}, AutoApprove{On: tc.on, Source: "local"})
			if got != tc.want {
				t.Errorf("Resolve = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func rule(mode registry.Mode, f func(*ApprovalRule)) ApprovalRule {
	r := ApprovalRule{Mode: mode}
	f(&r)
	return r
}

func TestResolveRules(t *testing.T) {
	approval := bd.Bead{ID: "a", Parent: "c"}
	cont := bd.Bead{ID: "c", Kind: contract.KindCheckpoint, Priority: 1, Labels: []string{"context:mugicrew"}}
	rust := func() ([]string, error) { return []string{"docs/x.md", "src/a.rs"}, nil }
	md := func() ([]string, error) { return []string{"docs/x.md"}, nil }
	boom := func() ([]string, error) { return nil, errors.New("git boom") }
	never := func() ([]string, error) { panic("paths must not be read") }
	rs := func(f func(*ApprovalRule)) ApprovalRule { return rule(registry.HITL, f) }
	goPaths := rs(func(r *ApprovalRule) { r.Paths = []string{"**/*.rs"} })
	ctxAFK := rule(registry.AFK, func(r *ApprovalRule) { r.Context = []string{"mugicrew"}; r.Priority = []string{"P0", "P1"} })
	auto := AutoApprove{On: true, Source: "config.toml"}
	cases := []struct {
		name  string
		a     bd.Bead
		c     bd.Bead
		paths func() ([]string, error)
		rules Rules
		want  Decision
	}{
		{"failed beats every rule", bd.Bead{ID: "a", Labels: []string{registry.AutoApproveFailedLabel}}, cont, never,
			Rules{Local: []ApprovalRule{ctxAFK}}, Decision{Mode: registry.HITL, Reason: Failed}},
		{"unusable beats every rule", approval, cont, never,
			Rules{Local: []ApprovalRule{ctxAFK}, Unusable: "f: bad"}, Decision{Mode: registry.HITL, Reason: Unusable, Err: "f: bad"}},
		{"local rule before shared", approval, cont, never,
			Rules{Local: []ApprovalRule{ctxAFK}, Shared: []ApprovalRule{rs(func(r *ApprovalRule) { r.Context = []string{"mugicrew"} })}},
			Decision{Mode: registry.AFK, Reason: Rule, Index: 1, Layer: "local", Label: "context mugicrew · priority P0,P1"}},
		{"shared index is within its layer", approval, cont, rust,
			Rules{Local: []ApprovalRule{rs(func(r *ApprovalRule) { r.Context = []string{"other"} })}, Shared: []ApprovalRule{
				rs(func(r *ApprovalRule) { r.Priority = []string{"P3"} }), goPaths}},
			Decision{Mode: registry.HITL, Reason: Rule, Index: 2, Layer: "config.toml", Label: "**/*.rs"}},
		{"AND within a rule", approval, cont, never,
			Rules{Local: []ApprovalRule{rule(registry.HITL, func(r *ApprovalRule) { r.Context = []string{"mugicrew"}; r.Priority = []string{"P2"} })}},
			Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "config.toml"}},
		{"any element of a list", approval, cont, never,
			Rules{Local: []ApprovalRule{rule(registry.HITL, func(r *ApprovalRule) { r.Container = []string{"chart", "checkpoint"} })}},
			Decision{Mode: registry.HITL, Reason: Rule, Index: 1, Layer: "local", Label: "container chart,checkpoint"}},
		{"unlabelled container matches no context rule", approval, bd.Bead{ID: "c", Kind: contract.KindCheckpoint}, never,
			Rules{Local: []ApprovalRule{rs(func(r *ApprovalRule) { r.Context = []string{"mugicrew"} })}},
			Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "config.toml"}},
		{"no match falls through to the bool off", approval, cont, md,
			Rules{Shared: []ApprovalRule{goPaths}}, Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "config.toml"}},
		{"paths hit", approval, cont, rust, Rules{Shared: []ApprovalRule{goPaths}},
			Decision{Mode: registry.HITL, Reason: Rule, Index: 1, Layer: "config.toml", Label: "**/*.rs"}},
		{"non-path field fails before paths read", approval, cont, never,
			Rules{Local: []ApprovalRule{rs(func(r *ApprovalRule) { r.Paths = []string{"**/*.rs"}; r.Priority = []string{"P4"} })}},
			Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "config.toml"}},
		{"non-path rule matched first skips paths", approval, cont, never,
			Rules{Local: []ApprovalRule{ctxAFK}, Shared: []ApprovalRule{goPaths}},
			Decision{Mode: registry.AFK, Reason: Rule, Index: 1, Layer: "local", Label: "context mugicrew · priority P0,P1"}},
		{"paths error reached", approval, cont, boom, Rules{Shared: []ApprovalRule{goPaths}},
			Decision{Mode: registry.HITL, Reason: PathsUnreadable, Err: "git boom"}},
		{"paths error unreached is ignored", approval, cont, boom, Rules{Local: []ApprovalRule{ctxAFK}, Shared: []ApprovalRule{goPaths}},
			Decision{Mode: registry.AFK, Reason: Rule, Index: 1, Layer: "local", Label: "context mugicrew · priority P0,P1"}},
		{"missing container is unreadable", approval, bd.Bead{}, never, Rules{Local: []ApprovalRule{ctxAFK}},
			Decision{Mode: registry.HITL, Reason: PathsUnreadable, Err: "container c not found"}},
		{"missing container does not hurt a paths-only rule", approval, bd.Bead{}, md, Rules{Local: []ApprovalRule{goPaths}},
			Decision{Mode: registry.AFK, Reason: Fallthrough, Source: "config.toml"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Resolve(tc.a, tc.c, tc.paths, tc.rules, auto); got != tc.want {
				t.Errorf("Resolve = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestResolveReadsPathsOnce(t *testing.T) {
	n := 0
	paths := func() ([]string, error) { n++; return []string{"a.md"}, nil }
	g := ApprovalRule{Paths: []string{"**/*.rs"}}
	Resolve(bd.Bead{ID: "a"}, bd.Bead{ID: "c"}, paths, Rules{Local: []ApprovalRule{g, g}}, AutoApprove{})
	if n != 1 {
		t.Errorf("paths read %d times, want 1", n)
	}
}

func TestRuleLabel(t *testing.T) {
	for _, tc := range []struct {
		r    ApprovalRule
		want string
	}{
		{ApprovalRule{Paths: []string{"**/*.rs", "*.go"}}, "**/*.rs,*.go"},
		{ApprovalRule{Context: []string{"mugicrew"}, Priority: []string{"P0", "P1"}}, "context mugicrew · priority P0,P1"},
		{ApprovalRule{Container: []string{"chart"}, Paths: []string{"*.md"}, Priority: []string{"P2"}, Context: []string{"a", "b"}},
			"paths *.md · context a,b · priority P2 · container chart"},
	} {
		if got := tc.r.Label(); got != tc.want {
			t.Errorf("Label = %q, want %q", got, tc.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	for _, tc := range []struct {
		in   string
		n    int
		want string
	}{{"**/*.rs", 20, "**/*.rs"}, {"context mugicrew", 8, "context…"}, {"abc", 3, "abc"}} {
		if got := Truncate(tc.in, tc.n); got != tc.want {
			t.Errorf("Truncate(%q,%d) = %q, want %q", tc.in, tc.n, got, tc.want)
		}
	}
}

func TestQualifierAndModeByWording(t *testing.T) {
	rule := Decision{Mode: registry.HITL, Reason: Rule, Index: 2, Layer: LayerLocal, Label: "**/*.rs,**/*.toml"}
	if got, warn := rule.Qualifier(0); got != "HITL · rule 2 local (**/*.rs,**/*.toml)" || warn {
		t.Errorf("Qualifier(0) = %q, %v", got, warn)
	}
	if got, _ := rule.Qualifier(6); got != "HITL · rule 2 local (**/*.…)" {
		t.Errorf("Qualifier(6) = %q", got)
	}
	if got, warn := (Decision{Reason: Unusable}).Qualifier(0); got != "HITL · rules unusable" || !warn {
		t.Errorf("unusable = %q, %v", got, warn)
	}
	for _, d := range []Decision{{Reason: Fallthrough}, {Reason: Failed}} {
		if got, _ := d.Qualifier(0); got != "" {
			t.Errorf("reason %d qualifier = %q, want none", d.Reason, got)
		}
	}
	for d, want := range map[Decision]string{
		{Mode: registry.AFK, Reason: Fallthrough, Source: "local"}:      "auto-approve on (local)",
		{Mode: registry.HITL, Reason: Fallthrough, Source: LayerShared}: "auto-approve off (config.toml)",
		{Reason: PathsUnreadable, Err: "boom"}:                          "paths unreadable (boom)",
		{Reason: Failed}:                                                "auto-approve failed",
		{Reason: Unusable}:                                              "rules unusable",
	} {
		if got := d.ModeBy(); got != want {
			t.Errorf("ModeBy = %q, want %q", got, want)
		}
	}
}
