// Package cutsitetest drives a container cut site through the Device stamp's states
// (Spec mc-wuaek.10 D8). It sits apart from contextstest, which bd's own tests import.
package cutsitetest

import (
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts/contextstest"
)

// foreignStamper wraps the installed Core so every bead the site creates carries another
// Device's stamp: the site's target is "a target another Device stamped".
type foreignStamper struct{ bd.Core }

func (f foreignStamper) Create(s bd.CreateSpec) (string, error) {
	s.Labels = append(slices.Clone(s.Labels), "device:other")
	return f.Core.Create(s)
}

// Run drives one container cut site through Spec D8's three states, plus a fourth (a target
// another Device stamped, with its branch absent: the site refuses and never cuts): the Device stamp
// is on the container when the cut runs; a branch that already exists is stamped nothing;
// a Bead actor with no @<device> cuts unstamped. run installs its own fresh graph (bdtest
// ids are deterministic, so the second pass finds the first's branch name), calls pin once the graph is up (a bdtest install pins its own actor), drives the site
// with cut in place of its branch cut and returns the site's error. The cwd is a throwaway
// repo, so the real HasBranch the stamp reads sees only what Run made.
func Run(t *testing.T, run func(t *testing.T, pin func(), cut func(name, base string) (bool, error)) error) {
	t.Helper()
	type cutCall struct {
		name   string
		labels []string // the container's labels at the cut
	}
	drive := func(t *testing.T, actor string, pre string) ([]cutCall, []string) {
		t.Helper()
		root := t.TempDir()
		contextstest.Git(t, root, "init", "-q", "-b", "main")
		contextstest.Git(t, root, "commit", "-q", "--allow-empty", "-m", "root")
		t.Chdir(root)
		pin := func() { t.Cleanup(bd.PinActor(actor)) } // after the graph install, which pins its own actor
		if pre != "" {
			contextstest.Git(t, root, "branch", pre)
		}
		var cuts []cutCall
		err := run(t, pin, func(name, base string) (bool, error) {
			c := cutCall{name: name}
			if b, err := bd.Show(name[strings.Index(name, "/")+1:]); err == nil {
				c.labels = b.Labels
			}
			cuts = append(cuts, c)
			return true, nil
		})
		if err != nil {
			t.Fatalf("site: %v", err)
		}
		if len(cuts) == 0 {
			t.Fatal("the site never cut")
		}
		b, err := bd.Show(cuts[0].name[strings.Index(cuts[0].name, "/")+1:])
		if err != nil {
			t.Fatal(err)
		}
		return cuts, b.Labels
	}
	hasDevice := func(ls []string) int {
		n := 0
		for _, l := range ls {
			if strings.HasPrefix(l, "device:") {
				n++
			}
		}
		return n
	}
	t.Run("stamps before it cuts", func(t *testing.T) {
		cuts, final := drive(t, "me@laptop", "")
		if !slices.Contains(cuts[0].labels, "device:laptop") || hasDevice(final) != 1 {
			t.Errorf("labels at the cut %v, after %v; want device:laptop written once before the cut", cuts[0].labels, final)
		}
	})
	t.Run("writes nothing when the branch exists", func(t *testing.T) {
		var name string
		t.Run("probe", func(t *testing.T) {
			cuts, _ := drive(t, "me@laptop", "")
			name = cuts[0].name
		})
		cuts, final := drive(t, "me@laptop", name)
		if hasDevice(cuts[0].labels) != 0 || hasDevice(final) != 0 {
			t.Errorf("labels at the cut %v, after %v; want no stamp on an existing branch", cuts[0].labels, final)
		}
	})
	t.Run("cuts unstamped with no Device name", func(t *testing.T) {
		cuts, final := drive(t, "bare", "")
		if hasDevice(cuts[0].labels) != 0 || hasDevice(final) != 0 {
			t.Errorf("labels at the cut %v, after %v; want an unstamped cut", cuts[0].labels, final)
		}
	})
	t.Run("refuses a target another Device stamped", func(t *testing.T) {
		root := t.TempDir()
		contextstest.Git(t, root, "init", "-q", "-b", "main")
		contextstest.Git(t, root, "commit", "-q", "--allow-empty", "-m", "root")
		t.Chdir(root)
		cuts := 0
		err := run(t, func() {
			t.Cleanup(bd.PinActor("me@laptop"))
			t.Cleanup(bd.PinSyncRemote(true))
			t.Cleanup(bd.Use(foreignStamper{bd.CurrentCore()}))
		}, func(name, base string) (bool, error) { cuts++; return true, nil })
		if err == nil || !strings.Contains(err.Error(), bd.BranchOnLine("other")) {
			t.Errorf("site err = %v; want the refusal %q", err, bd.BranchOnLine("other"))
		}
		if cuts != 0 {
			t.Errorf("the site cut %d times over another Device's target; want none", cuts)
		}
	})
}
