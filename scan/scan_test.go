package scan

import (
	"strings"
	"testing"
)

func TestEachRuleHasAPositiveAndANearMiss(t *testing.T) {
	cases := []struct {
		rule, hit, miss string
	}{
		{"github-token", "ghp_" + strings.Repeat("a1", 18), "ghp_short"},
		{"github-pat", "github_pat_" + strings.Repeat("A1_", 10), "github_pat_x"},
		{"gitlab-token", "glpat-" + strings.Repeat("x9", 10), "glpat-"},
		{"api-key", "sk-" + strings.Repeat("Ab3", 10), "task-list-of-items-to-do-today"},
		{"aws-access-key", "AKIAIOSFODNN7EXAMPLE", "AKIAIOSFODNN7EXAMPL"},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTYifQ.SflKxwRJSMeKKF2QT4f", "eyJhbGciOiJIUzI1NiJ9.payload"},
		{"private-key", "-----BEGIN RSA PRIVATE KEY-----", "-----BEGIN PUBLIC KEY-----"},
		{"secret-assignment", "password=hunter22", "password= (empty) and the token was rotated"},
	}
	for _, c := range cases {
		hits := Scan("before\nsee " + c.hit + " here")
		if len(hits) != 1 || hits[0].Rule != c.rule || hits[0].Line != 2 {
			t.Errorf("%s positive: hits %+v", c.rule, hits)
			continue
		}
		if strings.Contains(hits[0].Masked, c.hit) {
			t.Errorf("%s: masked %q still shows the whole match", c.rule, hits[0].Masked)
		}
		if got := Scan(c.miss); len(got) != 0 {
			t.Errorf("%s near-miss %q hit: %+v", c.rule, c.miss, got)
		}
	}
}

func TestSecretAssignmentCoversEnvStyleSpacedAndColonForms(t *testing.T) {
	for _, hit := range []string{
		"DOLT_REMOTE_PASSWORD=hunter22",
		"GITHUB_TOKEN=abc123xyz",
		"export API_SECRET='abcdef'",
		"TOKEN_VALUE=abc123",
		"password = hunter22",
		"password: hunter22",
		"token: abc123xyz",
	} {
		if got := Scan("see " + hit); len(got) != 1 || got[0].Rule != "secret-assignment" {
			t.Errorf("%q: hits %+v", hit, got)
		}
	}
	for _, miss := range []string{
		"the token was rotated",
		"password= (empty)",
		"GITHUB_TOKEN=ab",
		"password: (redacted)",
	} {
		if got := Scan(miss); len(got) != 0 {
			t.Errorf("%q hit: %+v", miss, got)
		}
	}
}

func TestRulesListsEveryRuleName(t *testing.T) {
	if got := Rules(); len(got) != 12 {
		t.Errorf("Rules() = %v", got)
	}
}

func TestEachDerivedRuleHasAPositiveAndANearMiss(t *testing.T) {
	d := Derived{
		Home:       "/home/bob",
		Email:      "bob@corp.example",
		Hosts:      []string{"git.corp.example", "dolt.lan.example", "github.com"},
		BeadPrefix: "mc",
	}
	cases := []struct{ rule, hit, miss string }{
		{RuleHomePath, "see /home/bob/src/x", "see /home/bobby/src/x"},
		{RuleGitEmail, "mail Bob@Corp.example now", "mail alice@corp.example"},
		{RuleRemoteHost, "pushed to git@git.corp.example:team/r.git", "pushed to notgit.corp.example"},
		{RuleRemoteHost, "https://dolt.lan.example/graph", "dolt.lan"},
		{RuleBeadID, "fixes mc-ng8wf.5 today", "the mc-x and amc-ng8wf ids"},
	}
	for _, c := range cases {
		hits := ScanWith("a\n"+c.hit, d)
		if len(hits) != 1 || hits[0].Rule != c.rule || hits[0].Line != 2 {
			t.Errorf("%s positive %q: %+v", c.rule, c.hit, hits)
		}
		if got := ScanWith(c.miss, d); len(got) != 0 {
			t.Errorf("%s near-miss %q hit: %+v", c.rule, c.miss, got)
		}
	}
	if got := ScanWith("see github.com/jayulabs/mugicrew", d); len(got) != 0 {
		t.Errorf("the public destination host hit: %+v", got)
	}
	if got := Scan("/home/bob mc-ng8wf.5 bob@corp.example"); len(got) != 0 {
		t.Errorf("no Derived must derive no rule: %+v", got)
	}
}

// The secret-assignment rule has no leading boundary (FR17: a false positive costs one
// --allow), so an English word that contains a keyword and is followed by a colon hits.
// This pins the trade-off as deliberate.
func TestSecretAssignmentOverMatchesProseOnPurpose(t *testing.T) {
	for _, prose := range []string{"secretary: Alice", "tokens: many more"} {
		if hits := Scan(prose); len(hits) != 1 || hits[0].Rule != "secret-assignment" {
			t.Errorf("%q: hits %+v, want one secret-assignment hit", prose, hits)
		}
	}
	if hits := Scan("the secretary signed it"); len(hits) != 0 {
		t.Errorf("prose without an assignment hit: %+v", hits)
	}
}
