package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/eventlog"
)

// handoffEnv reads a handoff file back as key → value.
func handoffEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, kv := range strings.Split(string(b), "\x00") {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

// setLauncherEnv sets the test's environment to an AFK launcher's: both effort
// variables, an unrelated variable and a private XDG_RUNTIME_DIR.
func setLauncherEnv(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv(eventlog.EffortEnv, "abcd1234")
	t.Setenv(eventlog.PublishEnv, "/tmp/intent")
	t.Setenv("UNRELATED_VAR", "kept")
}

// A launcher's effort variables never reach the handoff, on the base form or the
// TUI pane's form (which also drops its nested flag); everything else does.
func TestHandoffDropsLauncherOnlyEnv(t *testing.T) {
	setLauncherEnv(t)
	t.Setenv(NestedEnv, "1")
	for _, tc := range []struct {
		name   string
		write  func() (string, error)
		absent []string // names the handoff must not carry, beyond the effort variables
	}{
		{"base", func() (string, error) { return writeEnvFile(map[string]string{"PROFILE_VAR": "p"}) }, nil},
		{"tui", func() (string, error) { return writeEnvFileWithout(map[string]string{"PROFILE_VAR": "p"}, NestedEnv) }, []string{NestedEnv}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, err := tc.write()
			if err != nil {
				t.Fatal(err)
			}
			m := handoffEnv(t, path)
			for _, k := range append([]string{eventlog.EffortEnv, eventlog.PublishEnv}, tc.absent...) {
				if _, ok := m[k]; ok {
					t.Errorf("handoff carries %s", k)
				}
			}
			if m["UNRELATED_VAR"] != "kept" {
				t.Error("handoff lost UNRELATED_VAR")
			}
			if m["PROFILE_VAR"] != "p" {
				t.Error("handoff lost PROFILE_VAR")
			}
		})
	}
}

// A profile that supplies one of the names keeps it: only inherited entries drop.
func TestHandoffKeepsProfileSuppliedLauncherOnlyEnv(t *testing.T) {
	setLauncherEnv(t)
	path, err := writeEnvFile(map[string]string{eventlog.EffortEnv: "fromprofile", eventlog.PublishEnv: "/p"})
	if err != nil {
		t.Fatal(err)
	}
	m := handoffEnv(t, path)
	if m[eventlog.EffortEnv] != "fromprofile" || m[eventlog.PublishEnv] != "/p" {
		t.Error("profile-supplied variable missing from handoff")
	}
}

// Every tmux client command drops the effort variables too, so a server it starts
// never captures them.
func TestTmuxCmdDropsLauncherOnlyEnv(t *testing.T) {
	setLauncherEnv(t)
	t.Setenv("TMUX", "/s,1,0")
	t.Setenv("TMUX_PANE", "%1")
	cmd := tmuxCmd("/sock", "list-sessions")
	for _, kv := range cmd.Env {
		k, _, _ := strings.Cut(kv, "=")
		if slices.Contains([]string{eventlog.EffortEnv, eventlog.PublishEnv, "TMUX", "TMUX_PANE"}, k) {
			t.Errorf("tmux command env carries %s", k)
		}
	}
	if !slices.Contains(cmd.Env, "UNRELATED_VAR=kept") {
		t.Error("tmux command env lost an unrelated variable")
	}
}

// A tmux server first started with the effort variables in the launcher's
// environment holds neither in its global environment, and neither reaches a pane.
func TestRealTmuxServerDropsLauncherOnlyEnv(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	setLauncherEnv(t)
	names := []string{eventlog.EffortEnv, eventlog.PublishEnv}
	sock := filepath.Join(t.TempDir(), "s.sock")
	t.Cleanup(func() { tmuxCmd(sock, "kill-server").Run() })
	// The pane records, by name only, which of the variables it sees set.
	seen := filepath.Join(t.TempDir(), "seen")
	script := ""
	for _, n := range names {
		script += `[ -z "${` + n + `+x}" ] || echo ` + n + ` >> ` + seen + `; `
	}
	// Stay alive after finishing so the server outlives the show-environment read.
	script += "touch " + seen + ".done; sleep 60"
	if out, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-env", "sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, out)
	}
	showEnv := tmuxCmd(sock, "show-environment", "-g")
	var stderr strings.Builder
	showEnv.Stderr = &stderr // tmux's own error text, not the environment
	out, err := showEnv.Output()
	if err != nil {
		t.Fatalf("tmux show-environment: %v: %s", err, stderr.String())
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, _, _ := strings.Cut(line, "=")
		if slices.Contains(names, k) {
			t.Errorf("tmux server environment carries %s", k)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(seen + ".done"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pane command did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b, err := os.ReadFile(seen); err == nil {
		t.Errorf("pane environment carries: %s", strings.Fields(string(b)))
	}
}
