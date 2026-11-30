// Package claudeenv scrubs the agent-session variables of a launching session
// out of an environment before a harness child inherits it. It is a leaf: it
// imports nothing from mugicrew, so the headless harness backend and the
// session package's env handoff can both use it.
package claudeenv

import "strings"

// keep is the fixed set of CLAUDE* names (exact, never a prefix) that reach a
// harness unchanged. Membership test: without the variable the harness signs in
// as someone else, talks to a different provider, fails TLS, or writes its
// transcript where mugicrew does not look. A setting that only tunes behaviour
// is not kept.
var keep = map[string]bool{
	// Where state lives.
	"CLAUDE_CONFIG_DIR":            true,
	"CLAUDE_CODE_PROJECT_DIR_NAME": true,
	// Provider.
	"CLAUDE_CODE_USE_BEDROCK":                true,
	"CLAUDE_CODE_USE_VERTEX":                 true,
	"CLAUDE_CODE_USE_FOUNDRY":                true,
	"CLAUDE_CODE_USE_MANTLE":                 true,
	"CLAUDE_CODE_USE_ANTHROPIC_AWS":          true,
	"CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD": true,
	// Sign-in.
	"CLAUDE_CODE_OAUTH_TOKEN":                      true,
	"CLAUDE_CODE_OAUTH_REFRESH_TOKEN":              true,
	"CLAUDE_CODE_OAUTH_SCOPES":                     true,
	"CLAUDE_CODE_API_KEY_HELPER_TTL_MS":            true,
	"CLAUDE_CODE_SKIP_BEDROCK_AUTH":                true,
	"CLAUDE_CODE_SKIP_VERTEX_AUTH":                 true,
	"CLAUDE_CODE_SKIP_FOUNDRY_AUTH":                true,
	"CLAUDE_CODE_SKIP_MANTLE_AUTH":                 true,
	"CLAUDE_CODE_SKIP_ANTHROPIC_AWS_AUTH":          true,
	"CLAUDE_CODE_SKIP_ANTHROPIC_GOOGLE_CLOUD_AUTH": true,
	// TLS.
	"CLAUDE_CODE_CLIENT_CERT":           true,
	"CLAUDE_CODE_CLIENT_KEY":            true,
	"CLAUDE_CODE_CLIENT_KEY_PASSPHRASE": true,
	"CLAUDE_CODE_CERT_STORE":            true,
}

func kept(name string) bool { return keep[name] }

// Scrub returns env without every entry whose key starts with CLAUDE (case
// sensitive) and is not on the keep-list. An entry with no "=" is judged by its
// whole text. Surviving order is kept; env is not modified.
func Scrub(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(key, "CLAUDE") && !kept(key) {
			continue
		}
		out = append(out, e)
	}
	return out
}
