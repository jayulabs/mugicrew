package git

import (
	"slices"
	"testing"
)

func TestStrandedWorkReadsTrailersAndPathsPastTheTip(t *testing.T) {
	newRepo(t)
	writeAll(t, map[string]string{"a.txt": "a\n"})
	tip := commitAll(t, "landed\n\nBuild: old1")
	writeAll(t, map[string]string{"b.txt": "b\n"})
	commitAll(t, "feat: stranded\n\nBuild: b1")
	writeAll(t, map[string]string{"c.txt": "c\n"})
	head := commitAll(t, "docs: more\n\nResearch: r1\nNote: ignored")
	w, err := Repo("").StrandedWork(tip, head, "main", []string{"build", "research"})
	if err != nil || !w.Known {
		t.Fatalf("%+v %v", w, err)
	}
	if want := []StrandedBead{{"research", "r1"}, {"build", "b1"}}; !slices.Equal(w.Beads, want) {
		t.Errorf("beads %v want %v", w.Beads, want)
	}
	if want := []string{"b.txt", "c.txt"}; !slices.Equal(w.Paths, want) {
		t.Errorf("paths %v want %v", w.Paths, want)
	}
}

func TestStrandedWorkOnARewrittenBranchIsTheTrailerSetDifference(t *testing.T) {
	newRepo(t)
	base := mustGit(t, "rev-parse", "HEAD")
	writeAll(t, map[string]string{"a.txt": "a\n"})
	tip := commitAll(t, "landed\n\nBuild: kept1")
	mustGit(t, "checkout", "-q", "-b", "rewritten", base)
	writeAll(t, map[string]string{"a2.txt": "a\n"})
	commitAll(t, "again\n\nBuild: kept1")
	writeAll(t, map[string]string{"b.txt": "b\n"})
	head := commitAll(t, "stranded\n\nBuild: b1")
	w, err := Repo("").StrandedWork(tip, head, "main", []string{"build"})
	if err != nil || !w.Known {
		t.Fatalf("%+v %v", w, err)
	}
	if want := []StrandedBead{{"build", "b1"}}; !slices.Equal(w.Beads, want) {
		t.Errorf("beads %v want %v", w.Beads, want)
	}
}

// rebasedBranch cuts branch "chart" from main with one trailered commit, takes it as the Tip,
// then lets main move (landing, when land is set, a squash of the Tip's work first) and
// rebases the branch onto it with one more trailered commit. It returns the Tip and head.
func rebasedBranch(t *testing.T, land bool) (tip, head string) {
	t.Helper()
	newRepo(t)
	base := mustGit(t, "rev-parse", "HEAD")
	mustGit(t, "checkout", "-q", "-b", "chart", base)
	writeAll(t, map[string]string{"a.txt": "a\n"})
	tip = commitAll(t, "landed\n\nBuild: kept1")
	mustGit(t, "checkout", "-q", "main")
	if land {
		writeAll(t, map[string]string{"a.txt": "a\n"})
		commitAll(t, "Checkpoint: x\n\nBuild: kept1")
	}
	writeAll(t, map[string]string{"m1.txt": "m\n"})
	commitAll(t, "feat: m1\n\nBuild: m1")
	writeAll(t, map[string]string{"m2.txt": "m\n"})
	commitAll(t, "feat: m2\n\nBuild: m2")
	mustGit(t, "checkout", "-q", "chart")
	mustGit(t, "rebase", "main")
	writeAll(t, map[string]string{"b.txt": "b\n"})
	head = commitAll(t, "stranded\n\nBuild: b1")
	return tip, head
}

func TestStrandedWorkOnABranchRebasedOntoNewerMainlineNamesOnlyItsOwnWork(t *testing.T) {
	for name, land := range map[string]bool{"before the land": false, "after the land": true} {
		t.Run(name, func(t *testing.T) {
			tip, head := rebasedBranch(t, land)
			w, err := Repo("").StrandedWork(tip, head, "main", []string{"build"})
			if err != nil || !w.Known {
				t.Fatalf("%+v %v", w, err)
			}
			if want := []StrandedBead{{"build", "b1"}}; !slices.Equal(w.Beads, want) {
				t.Errorf("beads %v want %v", w.Beads, want)
			}
			if want := []string{"b.txt"}; !slices.Equal(w.Paths, want) {
				t.Errorf("paths %v want %v", w.Paths, want)
			}
		})
	}
}

func TestStrandedWorkWithTheTipGoneIsUnknown(t *testing.T) {
	newRepo(t)
	head := mustGit(t, "rev-parse", "HEAD")
	w, err := Repo("").StrandedWork("0123456789012345678901234567890123456789", head, "main", []string{"build"})
	if err != nil || w.Known || len(w.Beads)+len(w.Paths) != 0 {
		t.Errorf("%+v %v", w, err)
	}
}

func TestCopyRefIfAbsentIsCreateOnly(t *testing.T) {
	dir := t.TempDir()
	mustGit(t, "-C", dir, "init", "-q", "-b", "main")
	mustGit(t, "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "a")
	a := mustGit(t, "-C", dir, "rev-parse", "HEAD")
	mustGit(t, "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "b")
	r := Repo(dir)
	src, dst := PrototypeRef("old"), PrototypeRef("new")
	if err := r.CopyRefIfAbsent(src, dst); err != nil { // no source: nothing to copy
		t.Fatal(err)
	}
	mustGit(t, "-C", dir, "update-ref", src, a)
	if err := r.CopyRefIfAbsent(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := mustGit(t, "-C", dir, "rev-parse", dst); got != a {
		t.Fatalf("copied %q want %q", got, a)
	}
	mustGit(t, "-C", dir, "update-ref", src, "HEAD")
	if err := r.CopyRefIfAbsent(src, dst); err != nil {
		t.Fatal(err)
	}
	if got := mustGit(t, "-C", dir, "rev-parse", dst); got != a {
		t.Fatalf("overwrote: %q", got)
	}
}
