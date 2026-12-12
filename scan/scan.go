// Package scan is mugicrew's in-house secret scan: content in, hits out. It
// guards mugicrew report file so a token never reaches a browser URL (ADR 0476).
package scan

import (
	"regexp"
	"slices"
	"strings"
)

// Hit is one match: the rule that fired, its 1-based line, and the match masked.
type Hit struct {
	Rule   string
	Line   int
	Masked string
}

type rule struct {
	name string
	re   *regexp.Regexp
}

var rules = []rule{
	{"github-token", regexp.MustCompile(`\bgh[pos]_[A-Za-z0-9]{36,}`)},
	{"github-pat", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}`)},
	{"gitlab-token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"api-key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)},
	{"aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)},
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"secret-assignment", regexp.MustCompile(`(?i)[a-z0-9_]*(?:password|token|secret)[a-z0-9_]*[ \t]*[=:][ \t]*["']?[^\s"'(]{3,}`)},
}

// The Workspace-derived rule names. Each is its own rule, passable only by name.
const (
	RuleHomePath   = "home-path"
	RuleGitEmail   = "git-email"
	RuleRemoteHost = "remote-host"
	RuleBeadID     = "bead-id"
)

// Derived is what the Workspace says is private: the home directory, git
// user.email, the host of every git remote and of the Dolt remote, and the
// bead-ID prefix. Empty fields derive no rule.
type Derived struct {
	Home       string
	Email      string
	Hosts      []string
	BeadPrefix string
}

// publicHosts are the destination itself: naming them leaks nothing.
var publicHosts = map[string]bool{"github.com": true}

func (d Derived) rules() []rule {
	var out []rule
	add := func(name, pattern string) {
		out = append(out, rule{name, regexp.MustCompile(pattern)})
	}
	if h := strings.TrimRight(d.Home, "/"); h != "" {
		add(RuleHomePath, regexp.QuoteMeta(h)+`(?:/|\b|$)`)
	}
	if e := strings.TrimSpace(d.Email); e != "" {
		add(RuleGitEmail, `(?i)`+regexp.QuoteMeta(e))
	}
	var hosts []string
	for _, h := range d.Hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" && !publicHosts[h] {
			hosts = append(hosts, regexp.QuoteMeta(h))
		}
	}
	if len(hosts) > 0 {
		add(RuleRemoteHost, `(?i)(?:^|[^A-Za-z0-9.-])(?:`+strings.Join(hosts, "|")+`)(?:[^A-Za-z0-9-]|$)`)
	}
	if p := strings.TrimSpace(d.BeadPrefix); p != "" {
		add(RuleBeadID, `\b`+regexp.QuoteMeta(p)+`-[a-z0-9]{3,}(?:\.[0-9]+)*\b`)
	}
	return out
}

// Rules lists every rule name, the vocabulary of report file's --allow.
func Rules() []string {
	out := make([]string, 0, len(rules)+4)
	for _, r := range rules {
		out = append(out, r.name)
	}
	return append(out, RuleHomePath, RuleGitEmail, RuleRemoteHost, RuleBeadID)
}

// Scan returns every in-house-rule hit in content, in line then rule order.
func Scan(content string) []Hit { return ScanWith(content, Derived{}) }

// ScanWith adds the Workspace-derived rules to the in-house set.
func ScanWith(content string, d Derived) []Hit {
	var hits []Hit
	all := append(slices.Clone(rules), d.rules()...)
	for i, line := range strings.Split(content, "\n") {
		for _, r := range all {
			for _, m := range r.re.FindAllString(line, -1) {
				hits = append(hits, Hit{r.name, i + 1, mask(m)})
			}
		}
	}
	return hits
}

// mask keeps a short prefix so the human can find the match, never the whole of it.
func mask(m string) string {
	n := min(4, len(m)/4)
	return m[:n] + "****"
}
