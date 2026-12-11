package main

import (
	"errors"
	"os"
	"testing"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/location"
)

// stubProbe scripts the SQL seam and the repo root; it returns the directories queried.
func stubProbe(t *testing.T, root string, rootErr error, reply string) *[]string {
	t.Helper()
	oSQL, oRoot := backup.SQL, git.RepoRoot
	syncRemoteErrMu.Lock()
	oErr := syncRemoteErr
	syncRemoteErrMu.Unlock()
	t.Cleanup(func() {
		backup.SQL, git.RepoRoot = oSQL, oRoot
		syncRemoteErrMu.Lock()
		syncRemoteErr = oErr
		syncRemoteErrMu.Unlock()
	})
	var dirs []string
	backup.SQL = func(dir, _ string) (string, error) { dirs = append(dirs, dir); return reply, nil }
	git.RepoRoot = func() (string, error) { return root, rootErr }
	oLoc := checkLocation
	t.Cleanup(func() { checkLocation = oLoc })
	checkLocation = func(string) (location.Verdict, error) {
		return location.Verdict{Kind: location.Owned}, nil
	}
	return &dirs
}

func TestProbeSyncRemoteUsesBeadsDirWhenSet(t *testing.T) {
	dirs := stubProbe(t, "", errors.New("no repo"), "url\nfile:///x\n")
	t.Setenv("BEADS_DIR", "/env/graph")
	if !probeSyncRemote() {
		t.Fatal("want remote")
	}
	if len(*dirs) != 1 || (*dirs)[0] != "/env/graph" {
		t.Errorf("dirs %v", *dirs)
	}
}

func TestProbeSyncRemoteResolvesInTreeGraph(t *testing.T) {
	root := "/repo"
	useGraph(t, nil, func(r string) (string, error) { return r + "/.beads", nil })
	dirs := stubProbe(t, root, nil, "url\nfile:///x\n")
	t.Setenv("BEADS_DIR", "")
	if !probeSyncRemote() {
		t.Fatalf("want remote; err %v", doctorSyncRemoteErr())
	}
	if len(*dirs) != 1 || (*dirs)[0] != root+"/.beads" {
		t.Errorf("dirs %v", *dirs)
	}
	if got := os.Getenv("BEADS_DIR"); got != "" {
		t.Errorf("BEADS_DIR exported: %q", got)
	}
}

func TestProbeSyncRemoteUnresolvableIsAnError(t *testing.T) {
	stubProbe(t, "", errors.New("no repo"), "url\nfile:///x\n")
	t.Setenv("BEADS_DIR", "")
	if probeSyncRemote() || doctorSyncRemoteErr() == nil {
		t.Errorf("no root: want false and an error, err %v", doctorSyncRemoteErr())
	}
	stubProbe(t, "/repo", nil, "url\nfile:///x\n")
	useGraph(t, nil, func(string) (string, error) { return "", errors.New("no graph") })
	if probeSyncRemote() || doctorSyncRemoteErr() == nil {
		t.Errorf("no graph: want false and an error, err %v", doctorSyncRemoteErr())
	}
}

func TestProbeSyncRemoteRefusedGraphReadsAsNone(t *testing.T) {
	stubProbe(t, "", nil, "url\nfile:///x\n")
	t.Setenv("BEADS_DIR", "/env/graph")
	for _, k := range []location.Kind{location.Unowned, location.Moved, location.Foreign} {
		checkLocation = func(string) (location.Verdict, error) { return location.Verdict{Kind: k}, nil }
		if probeSyncRemote() {
			t.Errorf("%s: refused graph must read as no sync remote", k)
		}
	}
	checkLocation = func(string) (location.Verdict, error) { return location.Verdict{}, errors.New("no db") }
	if probeSyncRemote() || doctorSyncRemoteErr() == nil {
		t.Error("location error: want false and an error")
	}
	checkLocation = func(string) (location.Verdict, error) { return location.Verdict{Kind: location.Owned}, nil }
	if !probeSyncRemote() {
		t.Error("owned graph must read as having the sync remote")
	}
}
