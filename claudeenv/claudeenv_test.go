package claudeenv

import (
	"slices"
	"testing"
)

var keepNames = []string{
	"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_PROJECT_DIR_NAME",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	"CLAUDE_CODE_USE_MANTLE", "CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD",
	"CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_OAUTH_REFRESH_TOKEN", "CLAUDE_CODE_OAUTH_SCOPES",
	"CLAUDE_CODE_API_KEY_HELPER_TTL_MS", "CLAUDE_CODE_SKIP_BEDROCK_AUTH", "CLAUDE_CODE_SKIP_VERTEX_AUTH",
	"CLAUDE_CODE_SKIP_FOUNDRY_AUTH", "CLAUDE_CODE_SKIP_MANTLE_AUTH",
	"CLAUDE_CODE_SKIP_ANTHROPIC_AWS_AUTH", "CLAUDE_CODE_SKIP_ANTHROPIC_GOOGLE_CLOUD_AUTH",
	"CLAUDE_CODE_CLIENT_CERT", "CLAUDE_CODE_CLIENT_KEY", "CLAUDE_CODE_CLIENT_KEY_PASSPHRASE",
	"CLAUDE_CODE_CERT_STORE",
}

var sessionNames = []string{
	"CLAUDECODE", "CLAUDE_CODE_AUTO_CONNECT_IDE", "CLAUDE_CODE_CHILD_NOTES_DIR",
	"CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_EXECPATH",
	"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_SESSION_ID", "CLAUDE_EFFORT", "CLAUDE_PID",
}

func TestKeepListHasTwentyTwoNames(t *testing.T) {
	if len(keepNames) != 22 || len(keep) != 22 {
		t.Errorf("keep-list sizes: test %d, package %d, want 22", len(keepNames), len(keep))
	}
}

func TestScrubKeepsEachKeepListName(t *testing.T) {
	for _, n := range keepNames {
		if got := Scrub([]string{n + "=v"}); !slices.Equal(got, []string{n + "=v"}) {
			t.Errorf("%s was dropped", n)
		}
	}
}

func TestScrubDrops(t *testing.T) {
	names := append(slices.Clone(sessionNames), "CLAUDE_FUTURE_NAME", "CLAUDE_CONFIG_DIR_X")
	for _, n := range names {
		if got := Scrub([]string{n + "=v"}); len(got) != 0 {
			t.Errorf("%s survived", n)
		}
	}
	if got := Scrub([]string{"CLAUDE_PID", "CLAUDE_CONFIG_DIR"}); !slices.Equal(got, []string{"CLAUDE_CONFIG_DIR"}) {
		t.Errorf("entry without = not judged by its text: %v", got)
	}
}

func TestScrubPassesOthersInOrder(t *testing.T) {
	in := []string{"PATH=/bin", "CLAUDE_PID=1", "ANTHROPIC_API_KEY=k", "claude_x=1", "MUGICREW_EFFORT=e", "CLAUDE_CONFIG_DIR=/c"}
	want := []string{"PATH=/bin", "ANTHROPIC_API_KEY=k", "claude_x=1", "MUGICREW_EFFORT=e", "CLAUDE_CONFIG_DIR=/c"}
	if got := Scrub(in); !slices.Equal(got, want) {
		t.Errorf("Scrub = %v, want %v", got, want)
	}
}

func TestScrubEmpty(t *testing.T) {
	if got := Scrub(nil); len(got) != 0 {
		t.Errorf("Scrub(nil) = %v", got)
	}
}
