package history

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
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

// [history] window_days: machine-local wins over checked-in, which wins over the default 30.
func TestWindowSettingLayering(t *testing.T) {
	for _, tc := range []struct {
		name, shared, local string
		days                int
		source, unusable    string
	}{
		{"default 30", "", "", 30, "default", ""},
		{"checked-in", "[history]\nwindow_days = 14\n", "", 14, "config.toml", ""},
		{"local over checked-in", "[history]\nwindow_days = 14\n", "[history]\nwindow_days = 7\n", 7, "local", ""},
		{"other keys fall through", "[history]\nwindow_days = 14\n", "[tui]\nmouse = true\n", 14, "config.toml", ""},
		{"mistyped local falls through", "[history]\nwindow_days = 14\n", "[history]\nwindow_days = \"7\"\n", 14, "config.toml", "local"},
		{"non-positive falls through to default", "[history]\nwindow_days = 0\n", "", 30, "default", "config.toml"},
		{"malformed local falls through", "[history]\nwindow_days = 14\n", "[history\nwindow_days = 7", 14, "config.toml", "local"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := WindowSetting(repoWith(t, tc.shared, tc.local))
			if s.Days != tc.days || s.Source != tc.source || s.Unusable != tc.unusable {
				t.Errorf("WindowSetting = %+v, want %d days from %s, unusable %q", s, tc.days, tc.source, tc.unusable)
			}
		})
	}
}
