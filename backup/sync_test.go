package backup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/location"
)

func TestSyncVariantsAllRefuseANonOwnedGraph(t *testing.T) {
	orig := CheckLocation
	t.Cleanup(func() { CheckLocation = orig })
	CheckLocation = func(string) (location.Verdict, error) {
		return location.Verdict{Kind: location.Foreign, RecordedDevice: "laptop"}, nil
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(repo)
	seen := stub(t, map[string]string{"dolt_remotes": "url\nfile:///mnt/bk\n"}, nil)
	for name, run := range map[string]func() (Outcome, error){
		"Sync":      func() (Outcome, error) { return Sync("b", "cli") },
		"SyncForce": func() (Outcome, error) { o, _, _, err := SyncForce("b", "cli", ""); return o, err },
		"SyncHolding": func() (Outcome, error) {
			lock, err := TakeLock()
			if err != nil {
				return Failed, err
			}
			defer lock.Close()
			return SyncHolding(lock, "b", "cli")
		},
	} {
		*seen = nil
		out, err := run()
		if out != Refused || !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v %v", name, out, err)
		}
		if len(*seen) != 1 {
			t.Errorf("%s: only the remote read may run, got %v", name, *seen)
		}
	}
}

// A cp -r'd graph carries the original's record, so the real Check refuses it while
// the original passes the gate (the gate is the only thing under test: SQL is stubbed).
func TestCopiedGraphRefusesWhileTheOriginalPasses(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(repo)
	t.Cleanup(bd.PinActor("me@devA"))
	orig := filepath.Join(repo, "ws", ".beads")
	if err := os.MkdirAll(filepath.Join(orig, "dolt", "db", ".dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orig, "metadata.json"), []byte(`{"dolt_database":"db"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := location.Own(orig); err != nil {
		t.Fatal(err)
	}
	cpy := filepath.Join(repo, "copy", ".beads")
	if err := os.MkdirAll(filepath.Dir(cpy), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-r", orig, cpy).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	stub(t, map[string]string{"dolt_remotes": "url\nfile:///mnt/bk\n", "dolt_log": "count(*),min(date)\n0,\n", "dolt_remote_branches": "count(*)\n1\n"}, nil)

	if out, err := Sync(cpy, "cli"); out != Refused || !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "moved from") {
		t.Errorf("copy: %v %v", out, err)
	}
	if out, err := Sync(orig, "cli"); out == Refused {
		t.Errorf("original refused: %v %v", out, err)
	}
}
