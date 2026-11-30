package git

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureWarns(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	ResetFetchFailedWarning()
	t.Cleanup(ResetFetchFailedWarning)
	return &buf
}

func TestFetchMainlineAtPushFastForwards(t *testing.T) {
	_, push := forgeFixture(t)
	want := push()
	got, err := Repo("").FetchMainlineAt(LandStrategyPush)
	if err != nil || got != want {
		t.Fatalf("FetchMainlineAt = %q, %v; want %q", got, err, want)
	}
	if h := mustGit(t, "rev-parse", "main"); h != want {
		t.Errorf("main = %s, want %s", h, want)
	}
}

// No answer proceeds on local main; the warning is logged once across sites.
func TestFetchMainlineAtPushNoAnswerWarnsOnce(t *testing.T) {
	forgeFixture(t)
	buf := captureWarns(t)
	mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	local := mustGit(t, "rev-parse", "main")
	for range 3 {
		got, err := Repo("").FetchMainlineAt(LandStrategyPush)
		if err != nil || got != local {
			t.Fatalf("FetchMainlineAt = %q, %v; want local %q", got, err, local)
		}
	}
	if n := strings.Count(buf.String(), "mainline.fetch_failed"); n != 1 {
		t.Errorf("mainline.fetch_failed logged %d times, want 1:\n%s", n, buf)
	}
}

func TestFetchMainlineAtPushAheadDivergedAreErrors(t *testing.T) {
	_, push := forgeFixture(t)
	mustGit(t, "commit", "--allow-empty", "-q", "-m", "unpushed")
	var a *MainAhead
	if _, err := Repo("").FetchMainlineAt(LandStrategyPush); !errors.As(err, &a) {
		t.Fatalf("err = %v, want *MainAhead", err)
	}
	push()
	var d *MainDiverged
	if _, err := Repo("").FetchMainlineAt(LandStrategyPush); !errors.As(err, &d) {
		t.Fatalf("err = %v, want *MainDiverged", err)
	}
}

// local fetches nothing: no git fetch is run.
func TestFetchMainlineAtLocalFetchesNothing(t *testing.T) {
	_, push := forgeFixture(t)
	push()
	spy := envSpy(t)
	local := mustGit(t, "rev-parse", "main")
	got, err := Repo("").FetchMainlineAt(LandStrategyLocal)
	if err != nil || got != local {
		t.Fatalf("= %q, %v; want %q", got, err, local)
	}
	b, _ := os.ReadFile(spy)
	if strings.Contains(string(b), "fetch ") {
		t.Errorf("local fetched:\n%s", b)
	}
}

func pushPreflightFixture(t *testing.T) (forge string, push func() string) {
	t.Helper()
	forge, push = forgeFixture(t)
	defer SetGraphID("g00")()
	t.Cleanup(func(f func() (string, error)) func() { return func() { readIssuePrefix = f } }(readIssuePrefix))
	readIssuePrefix = func() (string, error) { return "mc", nil }
	t.Cleanup(func(f func() (string, error)) func() { return func() { LandStrategyName = f } }(LandStrategyName))
	LandStrategyName = func() (string, error) { return LandStrategyPush, nil }
	return forge, push
}

func TestPreflightPush(t *testing.T) {
	_, push := pushPreflightFixture(t)
	want := push()
	if err := PreflightGitlab(); err != nil {
		t.Fatalf("PreflightGitlab under push = %v", err)
	}
	if h := mustGit(t, "rev-parse", "main"); h != want {
		t.Errorf("loop start left main %s, want remote's %s", h, want)
	}
}

func TestPreflightPushAheadNamesGitPush(t *testing.T) {
	pushPreflightFixture(t)
	mustGit(t, "commit", "--allow-empty", "-q", "-m", "unpushed")
	err := PreflightGitlab()
	var a *MainAhead
	if !errors.As(err, &a) || !strings.Contains(err.Error(), "git push origin main") {
		t.Fatalf("err = %v, want *MainAhead naming `git push origin main`", err)
	}
}

func TestPreflightPushForeignScan(t *testing.T) {
	forge, _ := pushPreflightFixture(t)
	mustGit(t, "commit", "--allow-empty", "-m", "land\n\nChart: mc-abc\nGraph: g99")
	mustGit(t, "push", forge, "main")
	var foreign *ForeignLanding
	if err := PreflightGitlab(); !errors.As(err, &foreign) || foreign.Theirs != "g99" {
		t.Errorf("err = %v, want ForeignLanding g99", err)
	}
}

func TestPreflightPushNoAnswerProceeds(t *testing.T) {
	pushPreflightFixture(t)
	buf := captureWarns(t)
	mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	if err := PreflightGitlab(); err != nil {
		t.Fatalf("err = %v, want proceed on local main", err)
	}
	if !strings.Contains(buf.String(), "mainline.fetch_failed") {
		t.Error("no mainline.fetch_failed warning")
	}
}

func TestPreflightPushNestedWithoutRemoteRefused(t *testing.T) {
	pushPreflightFixture(t)
	top := mustGit(t, "rev-parse", "--show-toplevel")
	child := filepath.Join(top, "kid")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGit(t, "-C", child, "init", "-q", "-b", "main")
	defer func(f func() map[string]string) { DeclaredRepos = f }(DeclaredRepos)
	DeclaredRepos = func() map[string]string { return map[string]string{"kidctx": "kid"} }
	err := PreflightGitlab()
	if err == nil || !strings.Contains(err.Error(), "context kidctx") {
		t.Fatalf("err = %v, want a refusal naming context kidctx", err)
	}
}

// The three branch cuts (Signal accept, pivot escalate, Surgery) fetch under push and gitlab.
func TestFetchMainlineBeforeCut(t *testing.T) {
	setStrategy := func(name string) {
		t.Cleanup(func(f func() (string, error)) func() { return func() { LandStrategyName = f } }(LandStrategyName))
		LandStrategyName = func() (string, error) { return name, nil }
	}
	t.Run("push fast-forwards main", func(t *testing.T) {
		_, push := forgeFixture(t)
		want := push()
		setStrategy(LandStrategyPush)
		if err := Repo("").FetchMainlineBeforeCut(); err != nil {
			t.Fatal(err)
		}
		if h := mustGit(t, "rev-parse", "main"); h != want {
			t.Errorf("main = %s, want %s", h, want)
		}
	})
	t.Run("push no answer proceeds with one warning", func(t *testing.T) {
		forgeFixture(t)
		buf := captureWarns(t)
		setStrategy(LandStrategyPush)
		mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
		for range 2 {
			if err := Repo("").FetchMainlineBeforeCut(); err != nil {
				t.Fatal(err)
			}
		}
		if n := strings.Count(buf.String(), "mainline.fetch_failed"); n != 1 {
			t.Errorf("logged %d times, want 1", n)
		}
	})
	t.Run("push ahead is an error", func(t *testing.T) {
		forgeFixture(t)
		setStrategy(LandStrategyPush)
		mustGit(t, "commit", "--allow-empty", "-q", "-m", "unpushed")
		var a *MainAhead
		if err := Repo("").FetchMainlineBeforeCut(); !errors.As(err, &a) {
			t.Fatalf("err = %v, want *MainAhead", err)
		}
	})
	t.Run("local fetches nothing", func(t *testing.T) {
		_, push := forgeFixture(t)
		push()
		setStrategy(LandStrategyLocal)
		spy := envSpy(t)
		if err := Repo("").FetchMainlineBeforeCut(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(spy); strings.Contains(string(b), "fetch ") {
			t.Errorf("local fetched:\n%s", b)
		}
	})
	t.Run("gitlab fast-forwards main", func(t *testing.T) {
		_, push := forgeFixture(t)
		want := push()
		setStrategy(LandStrategyGitlab)
		if err := Repo("").FetchMainlineBeforeCut(); err != nil {
			t.Fatal(err)
		}
		if h := mustGit(t, "rev-parse", "main"); h != want {
			t.Errorf("main = %s, want %s", h, want)
		}
	})
	t.Run("gitlab no answer is an error", func(t *testing.T) {
		forgeFixture(t)
		setStrategy(LandStrategyGitlab)
		mustGit(t, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
		before := mustGit(t, "rev-parse", "main")
		if err := Repo("").FetchMainlineBeforeCut(); err == nil {
			t.Fatal("no error for an unreachable Forge")
		}
		if h := mustGit(t, "rev-parse", "main"); h != before {
			t.Errorf("main = %s after a failed fetch, want %s", h, before)
		}
	})
	t.Run("gitlab ahead is an error", func(t *testing.T) {
		forgeFixture(t)
		setStrategy(LandStrategyGitlab)
		mustGit(t, "commit", "--allow-empty", "-q", "-m", "unpushed")
		var a *MainAhead
		if err := Repo("").FetchMainlineBeforeCut(); !errors.As(err, &a) {
			t.Fatalf("err = %v, want *MainAhead", err)
		}
	})
	t.Run("gitlab diverged is an error", func(t *testing.T) {
		_, push := forgeFixture(t)
		push()
		setStrategy(LandStrategyGitlab)
		mustGit(t, "commit", "--allow-empty", "-q", "-m", "local")
		var d *MainDiverged
		if err := Repo("").FetchMainlineBeforeCut(); !errors.As(err, &d) {
			t.Fatalf("err = %v, want *MainDiverged", err)
		}
	})
}
