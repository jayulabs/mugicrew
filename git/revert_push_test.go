package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const revertTrailer = "Reverts-Checkpoint: a"

// landedFeat lands pushFixture's feat on the remote and local main: the squash a Rollback undoes.
func landedFeat(t *testing.T) (forge string, push func() string, squash string) {
	t.Helper()
	forge, push, composed, base := pushFixture(t)
	if _, err := LandPush(composed, base, composed)("feat", ""); err != nil {
		t.Fatal(err)
	}
	return forge, push, composed
}

// A revert under push lands on the remote's main first, then local main equals it.
func TestRevertPushLands(t *testing.T) {
	defer SetGraphID("g00")()
	forge, _, squash := landedFeat(t)
	sha, err := RevertPush(squash, revertTrailer)
	if err != nil {
		t.Fatal(err)
	}
	if r := remoteMain(t, forge); r != sha {
		t.Errorf("remote main = %s, want %s", r, sha)
	}
	if m := mustGit(t, "rev-parse", "main"); m != sha {
		t.Errorf("local main = %s, want %s", m, sha)
	}
	if p := mustGit(t, "rev-parse", sha+"^"); p != squash {
		t.Errorf("revert parent = %s, want the squash %s", p, squash)
	}
	if again, err := RevertPush(squash, revertTrailer); err != nil || again != sha {
		t.Errorf("repeat = %q, %v; want the same revert, none written", again, err)
	}
}

// A land by a second clone before the tick is seen: the revert is built on the fetched tip.
func TestRevertPushBuildsOnFetchedTip(t *testing.T) {
	defer SetGraphID("g00")()
	forge, _, squash := landedFeat(t)
	clone := t.TempDir()
	var other string
	for _, a := range [][]string{{"clone", "-q", forge, clone}, {"-C", clone, "config", "user.email", "o@e.com"}, {"-C", clone, "config", "user.name", "o"}, {"-C", clone, "commit", "--allow-empty", "-q", "-m", "second clone"}, {"-C", clone, "push", "-q", "origin", "main"}} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	out, _ := exec.Command("git", "-C", clone, "rev-parse", "HEAD").Output()
	other = strings.TrimSpace(string(out))
	sha, err := RevertPush(squash, revertTrailer)
	if err != nil {
		t.Fatal(err)
	}
	if p := mustGit(t, "rev-parse", sha+"^"); p != other {
		t.Errorf("revert parent = %s, want the fetched tip %s", p, other)
	}
	if r := remoteMain(t, forge); r != sha {
		t.Errorf("remote main = %s, want %s", r, sha)
	}
}

// A remote that gives no answer leaves local main alone; a push the remote refuses is
// *PushRefused with the remote's reason, local main unmoved.
func TestRevertPushNoAnswerAndRefused(t *testing.T) {
	defer SetGraphID("g00")()
	forge, _, squash := landedFeat(t)
	addHook(t, forge, "pre-receive", "echo 'no thanks' >&2; exit 1")
	_, err := RevertPush(squash, revertTrailer)
	var pr *PushRefused
	if !errors.As(err, &pr) || !strings.Contains(pr.Stderr, "no thanks") {
		t.Fatalf("err = %v, want *PushRefused", err)
	}
	if m := mustGit(t, "rev-parse", "main"); m != squash {
		t.Error("local main moved on a refused push")
	}
	mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	_, err = RevertPush(squash, revertTrailer)
	var na *RemoteNoAnswer
	if !errors.As(err, &na) {
		t.Fatalf("err = %v, want *RemoteNoAnswer", err)
	}
	if m := mustGit(t, "rev-parse", "main"); m != squash {
		t.Error("local main moved with no answer")
	}
}

// A nested repo's revert is not refused under push and pushes to the child's own remote.
func TestRevertPushOnNestedRepo(t *testing.T) {
	defer SetGraphID("g00")()
	oName := LandStrategyName
	LandStrategyName = func() (string, error) { return LandStrategyPush, nil }
	t.Cleanup(func() { LandStrategyName = oName })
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
	sha, err := r.RevertPush(composed, revertTrailer)
	if err != nil {
		t.Fatalf("nested RevertPush: %v", err)
	}
	if got := remoteMain(t, childForge); got != sha {
		t.Errorf("child remote main = %s, want %s", got, sha)
	}
	if m, _ := r.run("rev-parse", "main"); m != sha {
		t.Errorf("child main = %s", m)
	}
}
