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
		out, _ := listOn(sock, listFormat)
		return parseList(out)[b.ID]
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
	tm(respawnArgs(sess, tm("list-panes", "-t", exact(sess)+":", "-F", "#{pane_id}"), cwd, []string{"sh", "-c", "sleep 0.3; exit 4"}, b)...)
	waitFor("the respawned pane to be kept exited again", func() bool {
		i := exited()
		return i.State == Exited && i.RC == 4
	})
}

// Sessions reports the agent pane (the window's top-left) even when a pane split to its
// right is the active one, against a real private tmux server.
func TestSessionsAgentPaneNotActiveRealTmux(t *testing.T) {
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
	b := bd.Bead{ID: "mc-q.1", Title: "Active"}
	sess := tmuxName(b.ID)
	tm(launchArgs(sess, t.TempDir(), []string{"sleep", "60"}, sessionTags{bead: b})...)
	agent := tm("list-panes", "-t", exact(sess)+":", "-F", "#{pane_id}")
	tm("split-window", "-h", "-t", exact(sess)+":", "sleep 60") // the new pane becomes active
	if active := tm("display-message", "-p", "-t", exact(sess)+":", "#{pane_id}"); active == agent {
		t.Fatalf("setup: the split pane %s should be active", active)
	}
	out, err := tmuxCmd(sock, "list-sessions", "-F", listFormat).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := parseList(string(out))[b.ID].Pane; got != agent {
		t.Errorf("Pane = %q, want the agent pane %q", got, agent)
	}
}

// Liveness reads the agent pane, not the active pane, against a real private tmux
// server: with a live sibling split to the right and active, a failed agent reads
// Exited with its status, a running one Alive, and a killed one Exited, RC 0.
func TestSessionsReadAgentPaneRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	for _, tc := range []struct {
		name  string
		act   func(t *testing.T, tm func(...string) string, sess, gate, agentPane string)
		state State
		rc    int
	}{
		{"agent failed", func(t *testing.T, tm func(...string) string, sess, gate, _ string) {
			if err := exec.Command("touch", gate).Run(); err != nil {
				t.Fatal(err)
			}
		}, Exited, 3},
		{"agent alive", func(*testing.T, func(...string) string, string, string, string) {}, Alive, 0},
		{"agent killed", func(t *testing.T, tm func(...string) string, _, _, pane string) {
			tm("kill-pane", "-t", pane)
		}, Exited, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			b := bd.Bead{ID: "mc-q.1", Title: "Pane"}
			sess := tmuxName(b.ID)
			cwd := t.TempDir()
			gate := filepath.Join(cwd, "go")
			agent := []string{"sh", "-c", "while [ ! -e " + gate + " ]; do sleep 0.1; done; exit 3"}
			tm(launchArgs(sess, cwd, agent, sessionTags{bead: b})...)
			agentPane := tm("list-panes", "-t", exact(sess)+":", "-F", "#{pane_id}")
			// The sibling is split to the right and becomes the active pane.
			tm("split-window", "-h", "-t", exact(sess)+":", "sleep 60")
			tc.act(t, tm, sess, gate, agentPane)
			read := func() Info {
				out, _ := listOn(sock, listFormat)
				return parseList(out)[b.ID]
			}
			for deadline := time.Now().Add(10 * time.Second); read().State != tc.state; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("State = %v, want %v", read().State, tc.state)
				}
			}
			if i := read(); i.RC != tc.rc || i.Signal != "" {
				t.Errorf("RC, Signal = %d, %q, want %d, none", i.RC, i.Signal, tc.rc)
			}
		})
	}
}

// Resume respawns the agent pane while a sibling is active, leaving the sibling
// untouched and the marker on exactly one pane; a session with no marked pane is
// refused with no tmux write.
func TestResumeTargetsAgentPaneRealTmux(t *testing.T) {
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
	b := bd.Bead{ID: "mc-r.1", Title: "Pane"}
	sess := tmuxName(b.ID)
	cwd := t.TempDir()
	tm(launchArgs(sess, cwd, []string{"sh", "-c", "exit 3"}, sessionTags{bead: b})...)
	agentPane := tm("list-panes", "-t", exact(sess)+":", "-F", "#{pane_id}")
	tm("split-window", "-h", "-t", exact(sess)+":", "sleep 60")
	sibling := tm("display-message", "-p", "-t", exact(sess)+":", "#{pane_id}")
	if sibling == agentPane {
		t.Fatalf("sibling %s is the agent pane", sibling)
	}
	read := func() Info {
		out, _ := listOn(sock, listFormat)
		return parseList(out)[b.ID]
	}
	for deadline := time.Now().Add(10 * time.Second); read().State != Exited; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("agent pane never listed exited")
		}
	}
	siblingCmd := tm("display-message", "-p", "-t", sibling, "#{pane_start_command}")

	got, err := agentPaneID(sock, sess)
	if err != nil || got != agentPane {
		t.Fatalf("agentPaneID = %q, %v; want %q", got, err, agentPane)
	}
	tm(respawnArgs(sess, got, cwd, []string{"sh", "-c", "sleep 60"}, b)...)
	if got := tm("display-message", "-p", "-t", agentPane, "#{pane_dead}"); got != "0" {
		t.Errorf("agent pane dead = %q after resume, want 0", got)
	}
	if got := tm("display-message", "-p", "-t", sibling, "#{pane_dead}#{pane_start_command}"); got != "0"+siblingCmd {
		t.Errorf("sibling changed: %q", got)
	}
	if got := tm("display-message", "-p", "-t", sibling, "#{remain-on-exit}"); got == "failed" {
		t.Error("sibling carries remain-on-exit failed")
	}
	if got := tm("list-panes", "-t", exact(sess)+":", "-F", "#{remain-on-exit}"); strings.Count(got, "failed") != 1 {
		t.Errorf("panes marked failed: %q, want exactly one", got)
	}

	// No marked pane: refused, naming the session.
	tm("kill-pane", "-t", agentPane)
	if _, err := agentPaneID(sock, sess); err == nil || !strings.Contains(err.Error(), sess) {
		t.Errorf("agentPaneID with no marked pane err = %v, want one naming %s", err, sess)
	}
}
