package luffy

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts/cutsitetest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

func declare(t *testing.T, m map[string]string) {
	swap(t, &declaredContexts, func() map[string]string { return m })
}

func TestValidateContextRejectsUndeclared(t *testing.T) {
	declare(t, map[string]string{"api": "apps/api/"})
	if err := ValidateContext("web"); err == nil || !strings.Contains(err.Error(), "web") {
		t.Fatalf("ValidateContext(web) = %v, want an undeclared-context error", err)
	}
	if err := ValidateContext("api"); err != nil {
		t.Fatalf("ValidateContext(api): %v", err)
	}
	declare(t, nil)
	if err := ValidateContext("api"); err == nil {
		t.Fatal("ValidateContext with no declared contexts must refuse a name")
	}
}

func TestReconcileContextStampsChartAndFastLaneSpec(t *testing.T) {
	declare(t, map[string]string{"api": "apps/api/"})
	g := stubSignalSeams(t)
	if err := reconcileSignal(openSignal(), "api"); err != nil {
		t.Fatal(err)
	}
	if got := bd.ContextOf(g.spawnedOf(contract.KindChart)); got != "api" {
		t.Errorf("Chart context = %q, want api", got)
	}
	g = stubSignalSeams(t)
	if err := SeedSpec(openSignal(), "", "body", "api"); err != nil {
		t.Fatal(err)
	}
	if got := bd.ContextOf(g.spawnedOf(contract.KindSpec)); got != "api" {
		t.Errorf("Spec context = %q, want api", got)
	}
}

func TestTriagePromptContextQuestion(t *testing.T) {
	base := triagePrompt("ws-sig", "", "", "", nil, nil)
	if got := triagePrompt("ws-sig", "", "", "", map[string]string{}, nil); got != base {
		t.Error("empty contexts must leave the prompt byte-identical")
	}
	got := triagePrompt("ws-sig", "", "", "", map[string]string{"web": "apps/web/", "api": "apps/api"}, nil)
	rest, ok := strings.CutPrefix(got, base)
	if !ok {
		t.Fatal("the context question must be appended, not woven in")
	}
	for _, want := range []string{"api (apps/api/)", "web (apps/web/)", "--context <name>", "none"} {
		if !strings.Contains(rest, want) {
			t.Errorf("question missing %q:\n%s", want, rest)
		}
	}
	if strings.Index(rest, "api (") > strings.Index(rest, "web (") {
		t.Error("entries must be sorted")
	}
}

func TestSignalContextLabelPreBindsSuccessor(t *testing.T) {
	declare(t, map[string]string{"api": "apps/api/", "web": "apps/web/"})
	cases := []struct {
		name, label, flag, want string
		refuse                  bool
	}{
		{"loose, flag passes through", "", "api", "api", false},
		{"label alone", "api", "", "api", false},
		{"label matches flag", "api", "api", "api", false},
		{"label differs from flag", "api", "web", "", true},
		{"undeclared label", "typo", "", "", true},
	}
	paths := map[string]func(bd.Bead, string) (error, contract.Kind){
		"accept": func(s bd.Bead, f string) (error, contract.Kind) { return reconcileSignal(s, f), contract.KindChart },
		"fast":   func(s bd.Bead, f string) (error, contract.Kind) { return SeedSpec(s, "", "body", f), contract.KindSpec },
	}
	for path, run := range paths {
		for _, c := range cases {
			t.Run(path+"/"+c.name, func(t *testing.T) {
				g := stubSignalSeams(t)
				sig := openSignal()
				if c.label != "" {
					sig.Labels = []string{"context:" + c.label}
				}
				err, kind := run(sig, c.flag)
				if c.refuse {
					if err == nil || !strings.Contains(err.Error(), c.label) || len(g.spawned()) != 0 {
						t.Fatalf("err = %v, spawned %d; want a refusal naming the label, no spawn", err, len(g.spawned()))
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if got := bd.ContextOf(g.spawnedOf(kind)); got != c.want {
					t.Errorf("context = %q, want %q", got, c.want)
				}
			})
		}
	}
}

func TestTriagePromptRepoContextRules(t *testing.T) {
	ctxs := map[string]string{"api": "proj-a/", "docs": "docs/"}
	swap(t, &repoContexts, func() map[string]string { return map[string]string{"api": "proj-a"} })
	got := triagePrompt("ws-sig", "", "", "", ctxs, nil)
	for _, want := range []string{"Never none", "Cross-repo split", "api (proj-a/)", "[<context>]", "ADR 0085"} {
		if !strings.Contains(got, want) {
			t.Errorf("repo rules missing %q", want)
		}
	}
	if strings.Contains(got, "Repo contexts: api (proj-a/), docs") {
		t.Error("path = context listed as a repo context")
	}
	swap(t, &repoContexts, func() map[string]string { return nil })
	got = triagePrompt("ws-sig", "", "", "", ctxs, nil)
	if strings.Contains(got, "Never none") || strings.Contains(got, "Cross-repo split") {
		t.Error("path-only Workspace must get neither rule")
	}
}

func TestTriagePromptPreBoundOnlyWhenLabelled(t *testing.T) {
	ctxs := map[string]string{"api": "proj-a/"}
	if strings.Contains(triagePrompt("ws-sig", "", "", "", ctxs, nil), "Pre-bound member") {
		t.Error("loose Signal got the pre-bound paragraph")
	}
	got := triagePrompt("ws-sig", "", "api", "", ctxs, nil)
	if !strings.Contains(got, "Pre-bound member") || !strings.Contains(got, "context:api") {
		t.Error("labelled Signal missing the pre-bound paragraph")
	}
}

// Signal accept fetches before the Chart's branch is cut, and a refused fetch cuts none.
func TestReconcileSignalFetchesBeforeTheCut(t *testing.T) {
	stubSignalSeams(t)
	var order []string
	swap(t, &fetchBeforeCut, func(git.Repo) error { order = append(order, "fetch"); return nil })
	cut := cutBranch
	swap(t, &cutBranch, func(n, b string) (bool, error) { order = append(order, "cut"); return cut(n, b) })
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatal(err)
	}
	if want := []string{"fetch", "cut"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	order = nil
	g := stubSignalSeams(t)
	swap(t, &fetchBeforeCut, func(git.Repo) error { return errors.New("main is ahead") })
	if err := reconcileSignal(openSignal(), ""); err == nil || len(order) != 0 || len(g.spawned()) != 0 {
		t.Errorf("err = %v, order = %v, spawned = %v; want the fetch error, no cut and no Chart or Survey", err, order, g.spawned())
	}
	// The Forge answers again: the same graph's re-run completes the whole verb.
	swap(t, &fetchBeforeCut, func(git.Repo) error { order = append(order, "fetch"); return nil })
	if err := reconcileSignal(openSignal(), ""); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if _, ok := g.succ(contract.KindChart); !ok || len(g.cuts) != 1 || !slices.Equal(order, []string{"fetch"}) {
		t.Errorf("chart = %v, cuts = %v, order = %v; want one Chart and one cut after the re-run", ok, g.cuts, order)
	}
	if n := len(g.spawned()); n != 2 {
		t.Errorf("spawned = %v, want one Chart and one Survey", g.spawned())
	}
}

// The fetch is of the Chart's context's repo, and the cut lands in that same repo; a
// Workspace Signal fetches the Workspace ("").
func TestReconcileSignalFetchesTheNestedRepo(t *testing.T) {
	for name, tc := range map[string]struct {
		repo git.Repo
		ctx  string
	}{"nested": {"/ws/kid", "kid"}, "workspace": {"", ""}} {
		t.Run(name, func(t *testing.T) {
			g := stubSignalSeams(t)
			var fetched, cutIn []git.Repo
			swap(t, &repoOf, func(bd.Bead) git.Repo {
				return tc.repo
			})
			swap(t, &repoOfContext, func(string) git.Repo { return tc.repo })
			swap(t, &fetchBeforeCut, func(r git.Repo) error { fetched = append(fetched, r); return nil })
			swap(t, &stampCut, func(bd.Bead, string, git.Repo, string) error { return nil })
			swap(t, &repoCut, func(r git.Repo, _, _ string) (bool, error) { cutIn = append(cutIn, r); return true, nil })
			if err := reconcileSignal(openSignal(), tc.ctx); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(fetched, []git.Repo{tc.repo}) {
				t.Errorf("fetched %q, want %q", fetched, tc.repo)
			}
			if tc.repo != "" && (!slices.Equal(cutIn, fetched) || len(g.cuts) != 0) {
				t.Errorf("cut in %q (workspace cuts %v), want the fetched repo only", cutIn, g.cuts)
			}
			if tc.repo == "" && (len(cutIn) != 0 || len(g.cuts) != 1) {
				t.Errorf("child cuts %q, workspace cuts %v; want the Workspace cut only", cutIn, g.cuts)
			}
		})
	}
}

// Spec D8, the Signal accept site: the Chart it spawns is stamped before its cut.
func TestReconcileSignalCutStampsBeforeItCuts(t *testing.T) {
	cutsitetest.Run(t, func(t *testing.T, pin func(), cut func(string, string) (bool, error)) error {
		stubSignalSeams(t)
		pin()
		swap(t, &cutBranch, cut)
		return reconcileSignal(openSignal(), "")
	})
}
