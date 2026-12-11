package session

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// Only the HITL agent pane keeps a failed exit, against a real private tmux server:
// a side pane closes when it exits non-zero, a failed agent pane stays listed as
// exited with its status, a resume keeps it again, and the preamble moves a server
// left at failed by an older mugicrew to off.
func TestAgentPaneKeepsFailureRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	t.Cleanup(func() { tmuxCmd(sock, "kill-server").Run() })
	tm := func(args ...string) string {
		t.Helper()
		b, err := tmuxCmd(sock, append([]string{"-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	// A server left at failed by an older mugicrew moves to off at the next preamble.
	tm("new-session", "-d", "-s", "keep", ";", "set-option", "-gw", "remain-on-exit", "failed")
	if got := tm("show-options", "-gwv", "remain-on-exit"); got != "failed" {
		t.Fatalf("setup remain-on-exit = %q, want failed", got)
	}
	tm(preamble()...)
	if got := tm("show-options", "-gwv", "remain-on-exit"); got != "off" {
		t.Errorf("global remain-on-exit after preamble = %q, want off", got)
	}

	b := bd.Bead{ID: "mc-p.1", Title: "Pane"}
	sess := tmuxName(b.ID)
	cwd := t.TempDir()
	// The stand-in agent lives until released, then fails with status 3.
	gate := filepath.Join(cwd, "go")
	agent := []string{"sh", "-c", "while [ ! -e " + gate + " ]; do sleep 0.1; done; exit 3"}
	tm(launchArgs(sess, cwd, agent, sessionTags{bead: b})...)

	// A side pane split in the window that exits non-zero closes; the agent stays.
	tm("split-window", "-d", "-t", exact(sess)+":", "exit 1")
	waitFor("the side pane to close", func() bool {
		return strings.Count(tm("list-panes", "-t", exact(sess)+":", "-F", "x"), "x") == 1
	})
	if got := tm("list-panes", "-t", exact(sess)+":", "-F", "#{pane_dead}"); got != "0" {
		t.Fatalf("agent pane dead = %q, want alive", got)
	}

	exited := func() Info {
		out, _ := tmuxCmd(sock, "list-sessions", "-F", listFormat).Output()
		return parseList(string(out))[b.ID]
	}
	// A failed agent pane is kept and reads as exited with its status.
	if err := exec.Command("touch", gate).Run(); err != nil {
		t.Fatal(err)
	}
	waitFor("the agent pane to be kept exited", func() bool { return exited().State == Exited })
	if i := exited(); i.RC != 3 {
		t.Errorf("exited RC = %d, want 3", i.RC)
	}

	// Respawn it through the Resume argv; failing again keeps it again.
	tm(respawnArgs(sess, cwd, []string{"sh", "-c", "sleep 0.3; exit 4"}, b)...)
	waitFor("the respawned pane to be kept exited again", func() bool {
		i := exited()
		return i.State == Exited && i.RC == 4
	})
}
