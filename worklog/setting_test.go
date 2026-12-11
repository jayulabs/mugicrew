package worklog

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func repoWith(t *testing.T, shared, local string) string {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	write := func(path, body string) {
		if body == "" {
			return
		}
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".mugicrew", "config.toml"), shared)
	write(filepath.Join(root, ".git", "mugicrew", "config.toml"), local)
	return root
}

// [worklog] enabled: machine-local wins over checked-in, which wins over the default off.
func TestEnabledSettingLayering(t *testing.T) {
	for _, tc := range []struct {
		name, shared, local string
		on                  bool
		source              string
	}{
		{"default off", "", "", false, "default"},
		{"checked-in on", "[worklog]\nenabled = true\n", "", true, "config.toml"},
		{"local on over checked-in off", "[worklog]\nenabled = false\n", "[worklog]\nenabled = true\n", true, "local"},
		{"local off over checked-in on", "[worklog]\nenabled = true\n", "[worklog]\nenabled = false\n", false, "local"},
		{"other keys fall through", "[worklog]\nenabled = true\n", "[tui]\nmouse = true\n", true, "config.toml"},
		{"mistyped local falls through", "[worklog]\nenabled = true\n", "[worklog]\nenabled = \"yes\"\n", true, "config.toml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := EnabledSetting(repoWith(t, tc.shared, tc.local))
			if s.On != tc.on || s.Source != tc.source {
				t.Errorf("EnabledSetting = %+v, want on=%v source=%s", s, tc.on, tc.source)
			}
		})
	}
}

// [worklog] idle_gap: machine-local wins over checked-in, which wins over the default 15m.
func TestIdleGapSettingLayering(t *testing.T) {
	for _, tc := range []struct {
		name, shared, local string
		want                time.Duration
	}{
		{"default 15m", "", "", 15 * time.Minute},
		{"checked-in", "[worklog]\nidle_gap = \"30m\"\n", "", 30 * time.Minute},
		{"local over checked-in", "[worklog]\nidle_gap = \"30m\"\n", "[worklog]\nidle_gap = \"5m\"\n", 5 * time.Minute},
		{"other keys fall through", "[worklog]\nidle_gap = \"30m\"\n", "[worklog]\nenabled = true\n", 30 * time.Minute},
		{"mistyped local falls through", "[worklog]\nidle_gap = \"30m\"\n", "[worklog]\nidle_gap = 5\n", 30 * time.Minute},
		{"unparsable falls through to default", "[worklog]\nidle_gap = \"soon\"\n", "", 15 * time.Minute},
		{"non-positive falls through", "[worklog]\nidle_gap = \"0s\"\n", "", 15 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IdleGapSetting(repoWith(t, tc.shared, tc.local)); got != tc.want {
				t.Errorf("IdleGapSetting = %v, want %v", got, tc.want)
			}
		})
	}
}
