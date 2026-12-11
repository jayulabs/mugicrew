package graphsync

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// trunk is a repo whose main holds one commit; later makes a second commit on a side
// branch, a sha main lacks until merged.
func trunk(t *testing.T) (dir, later string) {
	t.Helper()
	dir = t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "one")
	gitIn(t, dir, "checkout", "-q", "-b", "side")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "land")
	later = gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-q", "main")
	return dir, later
}

func landRig(t *testing.T, repo string) string {
	t.Helper()
	common := t.TempDir()
	oTTL := landHoldTTL
	landHoldTTL = 0
	t.Cleanup(func() { landHoldTTL = oTTL })
	oC, oS, oR, oN := commonDir, showBead, repoOf, strategyName
	t.Cleanup(func() { commonDir, showBead, repoOf, strategyName = oC, oS, oR, oN })
	commonDir = func() (string, error) { return common, nil }
	strategyName = func() (string, error) { return git.LandStrategyLocal, nil }
	showBead = func(id string) (bd.Bead, error) {
		if id == "land-1" {
			return bd.Bead{ID: id, Kind: contract.KindLanding, Parent: "cp-1"}, nil
		}
		return bd.Bead{ID: id, Kind: contract.KindCheckpoint}, nil
	}
	repoOf = func(bd.Bead) git.Repo { return git.Repo(repo) }
	return common
}

func TestLandHoldLocalNamesGitPullAndLiftsWhenMainHoldsTheSha(t *testing.T) {
	dir, later := trunk(t)
	landRig(t, dir)
	r := newRig(t)
	r.out["to_close_reason"] = "to_id,to_close_reason\nland-1,landed: " + later + "\n"
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if got := LandHold(); !strings.Contains(got, "git pull") || !strings.Contains(got, later[:8]) {
		t.Fatalf("reason = %q, want git pull and the sha", got)
	}
	gitIn(t, dir, "merge", "-q", "--ff-only", "side")
	if got := LandHold(); got != "" {
		t.Fatalf("main now holds the sha, reason = %q", got)
	}
	if got := LandHold(); got != "" {
		t.Fatalf("the set is dropped, reason = %q", got)
	}
}

func TestSyncThatPulledNothingRecordsNoLands(t *testing.T) {
	dir, _ := trunk(t)
	common := landRig(t, dir)
	r := newRig(t)
	r.out["to_close_reason"] = "to_id,to_close_reason\nland-1,landed: deadbeef\n"
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(common, "mugicrew", "land-pending.json")); err == nil {
		t.Error("nothing pulled, nothing pending")
	}
	if LandHold() != "" {
		t.Error("no hold")
	}
}

func TestLandsKeyToTheirOwnRepoNotTheWorkspaces(t *testing.T) {
	ws, _ := trunk(t)
	nested, later := trunk(t)
	landRig(t, ws)
	repoOf = func(b bd.Bead) git.Repo {
		if b.ID == "cp-1" {
			return git.Repo(nested)
		}
		return git.Repo(ws)
	}
	r := newRig(t)
	r.out["to_close_reason"] = "to_id,to_close_reason\nland-1,landed: " + later + "\n"
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	if _, _, err := Sync("b", "cli"); err != nil {
		t.Fatal(err)
	}
	if LandHold() == "" {
		t.Fatal("the sha is in neither trunk's main: held")
	}
	gitIn(t, nested, "merge", "-q", "--ff-only", "side")
	if got := LandHold(); got != "" {
		t.Fatalf("the nested trunk holds it: %q", got)
	}
}

func TestFailedDiffReadIsRetriedByTheNextSync(t *testing.T) {
	dir, later := trunk(t)
	landRig(t, dir)
	r := newRig(t)
	r.out["..remotes/sync_relay"] = "count(*)\n1\n"
	r.errs["to_close_reason"] = []error{os.ErrDeadlineExceeded}
	r.out["to_close_reason"] = "to_id,to_close_reason\nland-1,landed: " + later + "\n"
	if out, _, _ := Sync("b", "cli"); out != Failed {
		t.Fatalf("a failed diff read fails the sync: %v", out)
	}
	r.out["..remotes/sync_relay"] = "count(*)\n0\n"
	if out, _, err := Sync("b", "cli"); out != Synced || err != nil {
		t.Fatalf("%v %v", out, err)
	}
	if LandHold() == "" {
		t.Error("the retried diff recorded the land")
	}
}

func TestFailedContainsReadKeepsTheShaAndIsNotNotInMain(t *testing.T) {
	common := landRig(t, filepath.Join(t.TempDir(), "gone"))
	raw := `{"pending":{"` + filepath.Join(common, "gone") + `":["abc12345def"]}}`
	_ = os.MkdirAll(filepath.Join(common, "mugicrew"), 0o755)
	_ = os.WriteFile(filepath.Join(common, "mugicrew", "land-pending.json"), []byte(raw), 0o644)
	got := LandHold()
	if !strings.Contains(got, "could not read") || strings.Contains(got, "git pull") {
		t.Fatalf("reason = %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(common, "mugicrew", "land-pending.json")); !strings.Contains(string(b), "abc12345def") {
		t.Error("a failed read keeps the sha pending")
	}
}

func TestLandHoldUnderPushShowsOnlyWhenTheFetchGotNoAnswer(t *testing.T) {
	dir, later := trunk(t)
	common := landRig(t, dir)
	strategyName = func() (string, error) { return git.LandStrategyPush, nil }
	_ = os.MkdirAll(filepath.Join(common, "mugicrew"), 0o755)
	raw := `{"pending":{"` + dir + `":["` + later + `"]}}`
	_ = os.WriteFile(filepath.Join(common, "mugicrew", "land-pending.json"), []byte(raw), 0o644)
	if got := LandHold(); got != "" {
		t.Fatalf("no fetch failed: the fetch sites cure it, reason = %q", got)
	}
	git.NoteNoAnswerForTest(git.Repo(dir), &git.RemoteNoAnswer{Remote: "origin", Stage: git.StageFetch, Stderr: "boom\n"})
	t.Cleanup(func() { git.NoteNoAnswerForTest(git.Repo(dir), nil) })
	want := "main is behind the graph and origin did not answer: boom; retrying"
	if got := LandHold(); got != want {
		t.Fatalf("reason = %q, want %q", got, want)
	}
	git.NoteNoAnswerForTest(git.Repo(dir), nil) // the first fetch that succeeds
	if got := LandHold(); got != "" {
		t.Fatalf("lifted, reason = %q", got)
	}
}

func TestUnreadableLandStrategyIsNamedNotTreatedAsLocal(t *testing.T) {
	dir, later := trunk(t)
	common := landRig(t, dir)
	strategyName = func() (string, error) { return "", errors.New("bad land_strategy") }
	_ = os.MkdirAll(filepath.Join(common, "mugicrew"), 0o755)
	raw := `{"pending":{"` + dir + `":["` + later + `"]}}`
	_ = os.WriteFile(filepath.Join(common, "mugicrew", "land-pending.json"), []byte(raw), 0o644)
	got := LandHold()
	if !strings.Contains(got, "bad land_strategy") || strings.Contains(got, "git pull") {
		t.Fatalf("reason = %q", got)
	}
}

func TestConcurrentLandSetWritesLeaveOneValidFileAndNoTemps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mugicrew", "land-pending.json")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = writeLandSet(path, landSet{Pending: map[string][]string{"": {"abc"}}})
		}()
	}
	wg.Wait()
	if got := readLandSet(path); len(got.Pending[""]) != 1 {
		t.Fatalf("pending = %v", got.Pending)
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Fatalf("leftover files: %v", ents)
	}
}
