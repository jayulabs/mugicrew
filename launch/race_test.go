package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

// scratchGraph is a throwaway git repo with its own Bead Graph, made the cwd. The
// graph is named by BEADS_DIR explicitly, so no bd call reaches the Workspace's own.
func scratchGraph(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	run := func(name string, args ...string) string {
		t.Helper()
		c := exec.Command(name, args...)
		c.Dir = repo
		c.Env = append(os.Environ(), "BEADS_DIR=", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
		return string(out)
	}
	run("git", "init", "-q", ".")
	run("git", "commit", "-q", "--allow-empty", "-m", "init")
	run("bd", "init", "--prefix", "mc", "--quiet", "--skip-hooks", "--skip-agents")
	t.Setenv("BEADS_DIR", filepath.Join(repo, ".beads"))
	t.Chdir(repo)
	return repo
}

// Two real launches of one in_progress non-claiming bead at once end with one
// session, the loser reattaching, and a Draft the winner's bead filed surviving
// (ADR 0440 §1): without the launch lock the loser deleted it before tmux refused
// the duplicate name. Real tmux, lock, bd and gate; only Start is the tmux
// new-session itself, since the session package's Start would exec the test binary.
func TestTwoLaunchesOfOneBeadStartOneSession(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("bd not on PATH")
	}
	t.Setenv("SHELL", "/bin/sh")
	repo := scratchGraph(t)
	create := func(args ...string) string {
		t.Helper()
		c := exec.Command("bd", append([]string{"create", "--silent", "--type", "task"}, args...)...)
		c.Dir = repo
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("bd create %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := create("--title", "Idle talk", "-l", "kind:discussion")
	if out, err := exec.Command("bd", "update", id, "--status", "in_progress").CombinedOutput(); err != nil {
		t.Fatalf("bd update: %v\n%s", err, out)
	}

	sock := filepath.Join(t.TempDir(), "s.sock")
	tmux := func(args ...string) ([]byte, error) {
		return exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
	}
	t.Cleanup(func() { tmux("kill-server") })

	io := Real()
	io.Legacy = func() error { return nil }
	var starts atomic.Int32
	io.Start = func(b bd.Bead, _ contract.AgentCommand) error {
		if starts.Add(1) > 1 { // a loser that got here would be slow enough to meet the winner's Draft
			time.Sleep(4 * time.Second)
		}
		if err := session.DropDrafts(b, bd.UnderClaim(b.ID)); err != nil { // what Start does before tmux sees the name
			return err
		}
		out, err := tmux("new-session", "-d", "-s", b.ID, "sleep", "60")
		if err != nil {
			return &execErr{err, string(out)}
		}
		// The session's agent files a Draft as soon as it runs; a second launcher's
		// Start would delete it.
		create("--title", "a draft", "-s", "deferred", "-l", "kind:errand,drafted-by:"+b.ID, "--no-inherit-labels")
		return nil
	}
	// Both launchers read the session list before either starts, as a real race does:
	// each waits (bounded) for the other to arrive. Under the lock the second never
	// arrives until the first is done, so the first just times out and goes on.
	var arrived atomic.Int32
	bothRead := make(chan struct{})
	io.Sessions = func() (map[string]session.Info, error) {
		if arrived.Add(1) == 2 {
			close(bothRead)
		}
		if arrived.Load() <= 2 {
			select {
			case <-bothRead:
			case <-time.After(3 * time.Second):
			}
		}
		out, err := tmux("list-sessions", "-F", "#{session_name}")
		if err != nil { // no server yet: no session
			return nil, nil
		}
		m := map[string]session.Info{}
		for _, n := range strings.Fields(string(out)) {
			m[n] = session.Info{State: session.Alive, Session: n}
		}
		return m, nil
	}

	var wg sync.WaitGroup
	results := make([]Result, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = Run(io, plainCtx{}, crewFor(t, contract.KindDiscussion), id, Inputs{})
		}()
	}
	wg.Wait()

	var started, reattached int
	for _, r := range results {
		switch {
		case r.Outcome.Err != nil || r.Refusal != 0 || r.Hold != nil:
			t.Errorf("a launch failed: %+v", r)
		case r.Action == Reattach:
			reattached++
		case r.Action == Start:
			started++
		}
	}
	if started != 1 || reattached != 1 {
		t.Errorf("started %d, reattached %d; want one each", started, reattached)
	}
	out, _ := tmux("list-sessions", "-F", "#{session_name}")
	if got := strings.Fields(string(out)); len(got) != 1 {
		t.Errorf("sessions = %v, want one", got)
	}
	left, err := bd.Drafts(id)
	if err != nil || len(left) != 1 {
		t.Errorf("the winner's Draft did not survive: %v %v", left, err)
	}
}

type execErr struct {
	err error
	out string
}

func (e *execErr) Error() string { return e.err.Error() + ": " + e.out }
