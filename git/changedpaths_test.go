package git

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPinChangedPathsCoversAddModifyDeleteAndBothRenameSides(t *testing.T) {
	newRepo(t)
	writeAll(t, map[string]string{
		"mod.txt": "m\n", "del.txt": "d\n",
		"old.txt": "a long enough body to be recognised as the same file\nline two\nline three\n",
	})
	commitAll(t, "base")
	mustGit(t, "checkout", "-q", "-b", "pinned")
	edit(t, "mod.txt", replaceOnce("m\n", "mm\n"))
	if err := os.Remove("del.txt"); err != nil {
		t.Fatal(err)
	}
	mustGit(t, "mv", "old.txt", "new.txt")
	writeAll(t, map[string]string{"add.txt": "a\n"})
	pin := commitAll(t, "pinned work")
	mustGit(t, "checkout", "-q", "main")
	writeAll(t, map[string]string{"mainline-only.txt": "x\n"})
	commitAll(t, "mainline moves")

	got, err := PinChangedPaths("", pin)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"add.txt", "del.txt", "mod.txt", "new.txt", "old.txt"}
	if !slices.Equal(got, want) {
		t.Errorf("PinChangedPaths = %v, want %v (mainline-only work excluded)", got, want)
	}
}

func TestPinChangedPathsSecondLookupRunsNoGit(t *testing.T) {
	newRepo(t)
	writeAll(t, map[string]string{"a.txt": "a\n"})
	commitAll(t, "base")
	mustGit(t, "checkout", "-q", "-b", "pinned")
	writeAll(t, map[string]string{"b.txt": "b\n"})
	pin := commitAll(t, "work")
	root, _ := os.Getwd()
	first, err := PinChangedPaths(root, pin)
	if err != nil {
		t.Fatal(err)
	}
	// with the repo gone, only a cache hit can answer
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, ".git-gone")); err != nil {
		t.Fatal(err)
	}
	second, err := PinChangedPaths(root, pin)
	if err != nil || !slices.Equal(first, second) {
		t.Errorf("second lookup = %v, %v; want cached %v", second, err, first)
	}
}

func TestPinChangedPathsErrorIsNotCached(t *testing.T) {
	newRepo(t)
	writeAll(t, map[string]string{"a.txt": "a\n"})
	commitAll(t, "base")
	root, _ := os.Getwd()
	if _, err := PinChangedPaths(root, "later"); err == nil {
		t.Fatal("unknown pin: want an error")
	}
	mustGit(t, "checkout", "-q", "-b", "later")
	writeAll(t, map[string]string{"b.txt": "b\n"})
	commitAll(t, "work")
	got, err := PinChangedPaths(root, "later")
	if err != nil || !slices.Equal(got, []string{"b.txt"}) {
		t.Errorf("retry = %v, %v; want [b.txt] (the failure was cached)", got, err)
	}
}
