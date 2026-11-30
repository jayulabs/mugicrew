package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pushFixture is a Workspace with a bare origin, and a branch "feat" one commit
// ahead of main whose tip is the composed squash (it is a descendant of base).
func pushFixture(t *testing.T) (forge string, push func() string, composed, base string) {
	t.Helper()
	forge, push = forgeFixture(t)
	base = mustGit(t, "rev-parse", "main")
	mustGit(t, "checkout", "-q", "-b", "feat")
	commitFile(t, "feat.txt", "feat\n")
	composed = mustGit(t, "rev-parse", "HEAD")
	mustGit(t, "checkout", "-q", "main")
	return
}

func remoteMain(t *testing.T, forge string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", forge, "rev-parse", "refs/heads/main").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func addHook(t *testing.T, forge, name, body string) {
	t.Helper()
	p := filepath.Join(forge, "hooks", name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestLandPushLanded(t *testing.T) {
	forge, _, composed, base := pushFixture(t)
	got, err := LandPush(composed, base, composed)("feat", "")
	if err != nil || got != composed {
		t.Fatalf("LandPush = %q, %v; want %q", got, err, composed)
	}
	if r := remoteMain(t, forge); r != composed {
		t.Errorf("remote main = %s, want %s", r, composed)
	}
	if m := mustGit(t, "rev-parse", "main"); m != composed {
		t.Errorf("local main = %s, want %s", m, composed)
	}
	// the same commit again (flag "="): local main rewound, still landed
	mustGit(t, "reset", "-q", "--hard", base)
	if got, err := LandPush(composed, base, composed)("feat", ""); err != nil || got != composed {
		t.Fatalf("repeat LandPush = %q, %v; want landed", got, err)
	}
}

func TestLandPushMovedBase(t *testing.T) {
	forge, push, composed, base := pushFixture(t)
	other := push()
	_, err := LandPush(composed, base, composed)("feat", "")
	var bm *BaseMoved
	if !errors.As(err, &bm) || bm.Base != base || bm.Now != other {
		t.Fatalf("err = %v, want *BaseMoved{%s, %s}", err, base, other)
	}
	if r := remoteMain(t, forge); r != other {
		t.Errorf("remote main moved to %s", r)
	}
	if m := mustGit(t, "rev-parse", "main"); m != base {
		t.Error("local main moved")
	}
}

func TestLandPushRefused(t *testing.T) {
	for _, hook := range []string{"pre-receive", "update"} {
		t.Run(hook, func(t *testing.T) {
			forge, _, composed, base := pushFixture(t)
			addHook(t, forge, hook, "echo 'no thanks, said the hook' >&2; exit 1")
			_, err := LandPush(composed, base, composed)("feat", "")
			var pr *PushRefused
			if !errors.As(err, &pr) || pr.Remote != "origin" {
				t.Fatalf("err = %v, want *PushRefused", err)
			}
			if !strings.Contains(pr.Stderr, "no thanks, said the hook") || !strings.Contains(pr.Reason, "hook declined") {
				t.Errorf("reason %q / stderr %q lack the remote's words", pr.Reason, pr.Stderr)
			}
			if m := mustGit(t, "rev-parse", "main"); m != base {
				t.Error("local main moved")
			}
		})
	}
}

func TestLandPushNoAnswer(t *testing.T) {
	_, _, composed, base := pushFixture(t)
	missing := filepath.Join(t.TempDir(), "gone.git")
	mustGit(t, "remote", "set-url", "origin", missing)
	_, err := LandPush(composed, base, composed)("feat", "")
	var n *RemoteNoAnswer
	if !errors.As(err, &n) || n.Stage != "push" || !strings.Contains(n.Stderr, missing) {
		t.Fatalf("err = %v, want *RemoteNoAnswer{push, stderr naming %s}", err, missing)
	}
	if m := mustGit(t, "rev-parse", "main"); m != base {
		t.Error("local main moved")
	}
}

func TestLandPushUnknownKillsChildren(t *testing.T) {
	forge, _, composed, base := pushFixture(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	addHook(t, forge, "pre-receive", "echo $$ > "+pidFile+"\nsleep 60 &\nwait")
	old := pushDeadline
	pushDeadline = 500 * time.Millisecond
	t.Cleanup(func() { pushDeadline = old })
	start := time.Now()
	_, err := LandPush(composed, base, composed)("feat", "")
	var u *PushUnknown
	if !errors.As(err, &u) {
		t.Fatalf("err = %v, want *PushUnknown", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %s", d)
	}
	if m := mustGit(t, "rev-parse", "main"); m != base {
		t.Error("local main moved")
	}
	b, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	for i := 0; i < 50; i++ {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("hook process %d outlived the kill", pid)
}

// A remote main moved elsewhere is never rewritten to a non-descendant; a rewound
// one that composed descends from takes the push as a plain fast-forward.
func TestLandPushNeverForces(t *testing.T) {
	forge, push, composed, base := pushFixture(t)
	push() // remote main: base + forge's commit, which composed does not carry
	// a commit off base that the remote's main does not descend from
	diverge := mustGit(t, "commit-tree", "-p", base, "-m", "diverge", base+"^{tree}")
	gitDir, _ := filepath.Abs(mustGit(t, "rev-parse", "--git-dir"))
	for _, a := range [][]string{{"fetch", "-q", gitDir, diverge}, {"update-ref", "refs/heads/main", diverge}} {
		if out, err := exec.Command("git", append([]string{"-C", forge}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	_, err := LandPush(composed, base, composed)("feat", "")
	var bm *BaseMoved
	if !errors.As(err, &bm) || bm.Now != diverge {
		t.Fatalf("err = %v, want *BaseMoved naming %s", err, diverge)
	}
	if r := remoteMain(t, forge); r != diverge {
		t.Errorf("remote main = %s, want untouched %s", r, diverge)
	}
	// rewound to base: composed descends from it, so the plain push lands
	if out, err := exec.Command("git", "-C", forge, "update-ref", "refs/heads/main", base).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := LandPush(composed, base, composed)("feat", ""); err != nil {
		t.Fatalf("descendant push: %v", err)
	}
	if r := remoteMain(t, forge); r != composed {
		t.Errorf("remote main = %s, want %s", r, composed)
	}
}

// On a nested Repo the push goes to that repo's own remote.
func TestLandPushOnNestedRepo(t *testing.T) {
	newRepo(t)
	ws, _ := os.Getwd()
	childForge := filepath.Join(t.TempDir(), "child.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", "-b", "main", childForge).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	child := filepath.Join(ws, "child")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	r := Repo(child)
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"}, {"commit", "-q", "--allow-empty", "-m", "root"}, {"remote", "add", "origin", childForge}, {"push", "-q", "origin", "main"}, {"checkout", "-q", "-b", "feat"}, {"commit", "-q", "--allow-empty", "-m", "feat"}, {"checkout", "-q", "main"}} {
		if _, err := r.run(a...); err != nil {
			t.Fatalf("%v: %v", a, err)
		}
	}
	base, _ := r.run("rev-parse", "main")
	composed, _ := r.run("rev-parse", "feat")
	if _, err := r.LandPush(composed, base, composed)("feat", ""); err != nil {
		t.Fatal(err)
	}
	if got := remoteMain(t, childForge); got != composed {
		t.Errorf("child remote main = %s, want %s", got, composed)
	}
	if m, _ := r.run("rev-parse", "main"); m != composed {
		t.Errorf("child main = %s", m)
	}
}

// A Land under the push strategy by name lands the squash on the remote's main with the
// container's trailer, and local main equals the remote's.
func TestLandStrategyForPushLandsOnRemote(t *testing.T) {
	forge, push, _, _ := pushFixture(t)
	mustGit(t, "branch", "-D", "feat")
	other := push() // the remote moved first: the strategy fetches before it composes
	mustGit(t, "checkout", "-q", "-b", "checkpoint/x", "main")
	commitFile(t, "x.txt", "x\n")
	mustGit(t, "checkout", "-q", "main")
	st, err := LandStrategyFor(LandStrategyPush, "", "feat: x", "")
	if err != nil {
		t.Fatal(err)
	}
	sha, err := Land("checkpoint/x", "Checkpoint: x", st)
	if err != nil {
		t.Fatalf("Land: %v", err)
	}
	if r := remoteMain(t, forge); r != sha {
		t.Errorf("remote main = %s, want %s", r, sha)
	}
	if m := mustGit(t, "rev-parse", "main"); m != sha {
		t.Errorf("local main = %s, want %s", m, sha)
	}
	if p := mustGit(t, "rev-parse", sha+"^"); p != other {
		t.Errorf("squash parent = %s, want the fetched tip %s", p, other)
	}
	if body := mustGit(t, "log", "-1", "--format=%B", sha); !strings.Contains(body, "Checkpoint: x") {
		t.Errorf("squash lacks the trailer: %q", body)
	}
}

// lineagePush is a push Workspace with a bare origin and a lineage branch "lin" of
// one commit on main's tip; it returns the origin, the commit and its base.
func lineagePush(t *testing.T) (forge string, push func() string, sha, base string) {
	t.Helper()
	forge, push = forgeFixture(t)
	t.Cleanup(func(f func() (string, error)) func() { return func() { LandStrategyName = f } }(LandStrategyName))
	LandStrategyName = func() (string, error) { return LandStrategyPush, nil }
	base = mustGit(t, "rev-parse", "main")
	return forge, push, lineageCommit(t, "lin", "Lineage: stock/x "+base, base), base
}

func TestLandLineagePushLanded(t *testing.T) {
	forge, _, sha, _ := lineagePush(t)
	got, err := LandLineage("lin")
	if err != nil || got != sha {
		t.Fatalf("LandLineage = %q, %v; want %q", got, err, sha)
	}
	if r := remoteMain(t, forge); r != sha {
		t.Errorf("remote main = %s, want %s", r, sha)
	}
	if m := mustGit(t, "rev-parse", "main"); m != sha {
		t.Errorf("local main = %s, want %s", m, sha)
	}
	if branchExists("lin") {
		t.Error("branch kept after landing")
	}
}

// A failed push leaves local main alone and keeps the branch; the error carries
// the remote's own words.
func TestLandLineagePushFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		scene func(t *testing.T, forge string)
		want  func(err error) bool
	}{
		"remote missing": {
			func(t *testing.T, forge string) {
				mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
			},
			func(err error) bool { var e *RemoteNoAnswer; return errors.As(err, &e) && strings.Contains(err.Error(), "gone.git") },
		},
		"hook exits 1": {
			func(t *testing.T, forge string) {
				addHook(t, forge, "pre-receive", "echo 'no thanks, said the hook' >&2; exit 1")
			},
			func(err error) bool {
				var e *PushRefused
				return errors.As(err, &e) && strings.Contains(e.Stderr, "no thanks, said the hook") && strings.Contains(e.Reason, "hook declined")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			forge, _, _, base := lineagePush(t)
			tc.scene(t, forge)
			if _, err := LandLineage("lin"); !tc.want(err) {
				t.Fatalf("LandLineage err = %v (%T)", err, err)
			}
			if m := mustGit(t, "rev-parse", "main"); m != base {
				t.Error("local main moved")
			}
			if !branchExists("lin") {
				t.Error("branch deleted")
			}
		})
	}
}

// Local main ahead of or diverged from the remote's main is refused before any push.
func TestLandLineagePushRefusesAheadOrDiverged(t *testing.T) {
	t.Run("ahead", func(t *testing.T) {
		forge, _, _, base := lineagePush(t)
		commitFile(t, "ahead.txt", "x\n")
		var e *MainAhead
		if _, err := LandLineage("lin"); !errors.As(err, &e) {
			t.Fatalf("err = %v, want *MainAhead", err)
		}
		if remoteMain(t, forge) != base {
			t.Error("pushed despite the refusal")
		}
	})
	t.Run("diverged", func(t *testing.T) {
		forge, push, _, base := lineagePush(t)
		other := push()
		commitFile(t, "local.txt", "x\n")
		var e *MainDiverged
		if _, err := LandLineage("lin"); !errors.As(err, &e) {
			t.Fatalf("err = %v, want *MainDiverged", err)
		}
		if remoteMain(t, forge) != other || !branchExists("lin") {
			t.Errorf("pushed or deleted despite the refusal (base %s)", base)
		}
	})
}

// A remote that moved past the branch's base ff's local main and refuses MainMoved.
func TestLandLineagePushMainMovedOnRemote(t *testing.T) {
	forge, push, _, _ := lineagePush(t)
	other := push()
	var e *MainMoved
	if _, err := LandLineage("lin"); !errors.As(err, &e) || e.Main != other {
		t.Fatalf("err = %v, want *MainMoved against %s", err, other)
	}
	if remoteMain(t, forge) != other || !branchExists("lin") {
		t.Error("pushed or deleted despite the refusal")
	}
}

// Under local the verb fetches nothing and pushes nothing.
func TestLandLineageLocalTouchesNoRemote(t *testing.T) {
	forge, _ := forgeFixture(t)
	base := mustGit(t, "rev-parse", "main")
	t.Cleanup(func(f func() (string, error)) func() { return func() { LandStrategyName = f } }(LandStrategyName))
	LandStrategyName = func() (string, error) { return LandStrategyLocal, nil }
	sha := lineageCommit(t, "lin", "Lineage: stock/x "+base, base)
	mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	if got, err := LandLineage("lin"); err != nil || got != sha {
		t.Fatalf("LandLineage = %q, %v; want %q", got, err, sha)
	}
	if remoteMain(t, forge) != base {
		t.Error("pushed under local")
	}
}

// A fetch that outlives fetchDeadline is killed and reads as no answer at the fetch stage.
func TestFetchDeadlineIsNoAnswer(t *testing.T) {
	pushFixture(t)
	script := filepath.Join(t.TempDir(), "slow-upload-pack")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, "config", "remote.origin.uploadpack", script)
	old := fetchDeadline
	fetchDeadline = 500 * time.Millisecond
	t.Cleanup(func() { fetchDeadline = old })
	start := time.Now()
	_, err := Repo("").fetchFFFor("origin", LandStrategyPush)
	var n *RemoteNoAnswer
	if !errors.As(err, &n) || n.Stage != "fetch" {
		t.Fatalf("err = %v, want *RemoteNoAnswer{fetch}", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %s", d)
	}
}

// Under gitlab the fetch carries no deadline: one that outlasts fetchDeadline still succeeds.
func TestGitlabFetchIgnoresFetchDeadline(t *testing.T) {
	pushFixture(t)
	script := filepath.Join(t.TempDir(), "slow-upload-pack")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 2\nexec git-upload-pack \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, "config", "remote.origin.uploadpack", script)
	old := fetchDeadline
	fetchDeadline = 500 * time.Millisecond
	t.Cleanup(func() { fetchDeadline = old })
	if _, err := Repo("").fetchTracking("origin", LandStrategyGitlab); err != nil {
		t.Fatalf("gitlab fetch past fetchDeadline: %v", err)
	}
	if _, err := Repo("").runForge("origin", "ls-remote", "origin"); err != nil {
		t.Fatalf("runForge past fetchDeadline: %v", err)
	}
}

// The name-to-leg value for push refuses to land: it has no Packet body to compose.
func TestLandStrategyByNamePushRefuses(t *testing.T) {
	s, err := LandStrategyByName(LandStrategyPush)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s("feat", ""); err == nil {
		t.Fatal("push leg from LandStrategyByName landed; want a refusal")
	}
}
