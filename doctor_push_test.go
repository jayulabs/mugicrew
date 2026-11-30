package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/git"
)

func pgit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// pushWS is a doctorWS on land_strategy=push whose origin is a scratch bare remote holding main.
func pushWS(t *testing.T) (dir, bare string) {
	t.Helper()
	dir = doctorWS(t)
	oS, oR, oL := git.LandStrategyName, git.DeclaredRepos, doctorPushOpenLandings
	t.Cleanup(func() { git.LandStrategyName, git.DeclaredRepos, doctorPushOpenLandings = oS, oR, oL })
	git.LandStrategyName = func() (string, error) { return git.LandStrategyPush, nil }
	doctorPushOpenLandings = func(string) (string, error) { return "[]", nil }
	pgit(t, dir, "branch", "-M", "main")
	bare = filepath.Join(t.TempDir(), "r.git")
	pgit(t, t.TempDir(), "init", "-q", "--bare", bare)
	pgit(t, dir, "remote", "add", "origin", bare)
	pgit(t, dir, "push", "-q", "origin", "main")
	return dir, bare
}

func TestDoctorPushGroupGate(t *testing.T) {
	for _, s := range []string{git.LandStrategyLocal, git.LandStrategyGitlab} {
		pushWS(t)
		git.LandStrategyName = func() (string, error) { return s, nil }
		stubGitlab(t, nil, nil, nil)
		if out, _ := doctorRun(t); strings.Contains(out, "push ") || strings.Contains(out, "landing waiting") {
			t.Errorf("%s: push group shown: %q", s, out)
		}
	}
	pushWS(t)
	stubGitlab(t, nil, nil, nil)
	if out, _ := doctorRun(t); strings.Contains(out, "glab user") || strings.Contains(out, "squash settings") {
		t.Errorf("gitlab group under push: %q", out)
	}
}

func TestDoctorPushOKProbesOnce(t *testing.T) {
	dir, bare := pushWS(t)
	child := t.TempDir()
	pgit(t, child, "init", "-q", "-b", "main")
	pgit(t, child, "commit", "-q", "--allow-empty", "-m", "c")
	pgit(t, child, "remote", "add", "origin", bare)
	git.DeclaredRepos = func() map[string]string {
		rel, _ := filepath.Rel(dir, child)
		return map[string]string{"c": rel}
	}
	before := pgit(t, dir, "rev-parse", "main")
	out, _ := doctorRun(t)
	if !strings.Contains(out, "write permission is not probed") || strings.Count(out, "push credential") != 1 {
		t.Errorf("out %q", out)
	}
	// the child's main differs from the remote's: diverged, named by repo.
	if !strings.Contains(out, "FAIL  push main repo c") {
		t.Errorf("want child diverged FAIL: %q", out)
	}
	if after := pgit(t, dir, "rev-parse", "main"); after != before {
		t.Errorf("main moved %s -> %s", before, after)
	}
}

func TestDoctorPushNoRemote(t *testing.T) {
	dir, _ := pushWS(t)
	pgit(t, dir, "remote", "remove", "origin")
	child := t.TempDir()
	pgit(t, child, "init", "-q", "-b", "main")
	git.DeclaredRepos = func() map[string]string {
		rel, _ := filepath.Rel(dir, child)
		return map[string]string{"c": rel}
	}
	out, _ := doctorRun(t)
	for _, w := range []string{"FAIL  push remote Workspace", "FAIL  push remote repo c"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

func TestDoctorPushCredentialFail(t *testing.T) {
	dir, bare := pushWS(t)
	missing := bare + ".gone"
	pgit(t, dir, "remote", "set-url", "origin", missing)
	out, _ := doctorRun(t)
	if !strings.Contains(out, "FAIL  push credential") || !strings.Contains(out, "fatal:") || !strings.Contains(out, ".gone") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorPushDeadline(t *testing.T) {
	dir, _ := pushWS(t)
	hang := filepath.Join(t.TempDir(), "hang.sh")
	if err := exec.Command("sh", "-c", "printf '#!/bin/sh\\nexec sleep 30\\n' > "+hang+" && chmod +x "+hang).Run(); err != nil {
		t.Fatal(err)
	}
	pgit(t, dir, "config", "core.sshCommand", hang)
	pgit(t, dir, "remote", "set-url", "origin", "ssh://nowhere.invalid/x.git")
	old := doctorPushDeadline
	t.Cleanup(func() { doctorPushDeadline = old })
	doctorPushDeadline = 200 * time.Millisecond
	start := time.Now()
	out, _ := doctorRun(t)
	if !strings.Contains(out, "FAIL  push credential") || !strings.Contains(out, "no answer within") || time.Since(start) > 10*time.Second {
		t.Errorf("out %q after %s", out, time.Since(start))
	}
}

func TestDoctorPushAheadAndDiverged(t *testing.T) {
	dir, bare := pushWS(t)
	pgit(t, dir, "commit", "-q", "--allow-empty", "-m", "local")
	before := pgit(t, dir, "rev-parse", "main")
	out, _ := doctorRun(t)
	if !strings.Contains(out, "FAIL  push main Workspace") || !strings.Contains(out, "ahead") || !strings.Contains(out, "git push origin main") {
		t.Errorf("ahead: %q", out)
	}
	other := t.TempDir()
	pgit(t, other, "clone", "-q", "-b", "main", bare, ".")
	pgit(t, other, "commit", "-q", "--allow-empty", "-m", "remote")
	pgit(t, other, "push", "-q", "origin", "HEAD:main")
	out, _ = doctorRun(t)
	if !strings.Contains(out, "diverged") {
		t.Errorf("diverged: %q", out)
	}
	if after := pgit(t, dir, "rev-parse", "main"); after != before {
		t.Errorf("main moved")
	}
}

func TestDoctorPushLandingWaiting(t *testing.T) {
	pushWS(t)
	doctorPushOpenLandings = func(string) (string, error) {
		return `[{"title":"Landing A","description":"x\nNo answer: logged\n"},{"title":"Landing B","description":"x"}]`, nil
	}
	out, _ := doctorRun(t)
	if strings.Count(out, "warn  landing waiting") != 1 || !strings.Contains(out, "landing waiting Landing A") {
		t.Errorf("out %q", out)
	}
}
