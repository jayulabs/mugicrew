package main

import (
	"sort"
	"strings"
	"testing"
)

// scriptSiteSources returns the site-only list the publish script's guard reads: the
// site_sources=( ... ) entries plus site/** for its site/ prefix rule.
func scriptSiteSources(script string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(script, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case t == "site_sources=(":
			in = true
		case in && t == ")":
			in = false
		case in && t != "" && !strings.HasPrefix(t, "#"):
			out = append(out, t)
		}
	}
	if strings.Contains(script, "site/*)") {
		out = append(out, "site/**")
	}
	return out
}

// pagesSiteSources returns pages.yml's push paths: entries minus the code and workflow
// paths the guard deliberately does not count as site-only.
func pagesSiteSources(pages string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(pages, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case t == "paths:":
			in = true
		case in && strings.HasPrefix(t, "- "):
			p := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "- ")), `'"`)
			if p != "main.go" && p != ".github/workflows/pages.yml" {
				out = append(out, p)
			}
		case in && t != "" && !strings.HasPrefix(t, "#"):
			in = false
		}
	}
	return out
}

// siteSourceDrift names the paths present on only one side, "" when the sets are equal.
func siteSourceDrift(script, pages []string) string {
	set := func(s []string) map[string]bool {
		m := map[string]bool{}
		for _, p := range s {
			m[p] = true
		}
		return m
	}
	a, b := set(script), set(pages)
	var msgs []string
	for p := range a {
		if !b[p] {
			msgs = append(msgs, "in "+publishScript+" site-only list but not pages.yml paths: "+p)
		}
	}
	for p := range b {
		if !a[p] {
			msgs = append(msgs, "in pages.yml paths: but not "+publishScript+" site-only list: "+p)
		}
	}
	sort.Strings(msgs)
	return strings.Join(msgs, "\n")
}

func TestSiteOnlyListMatchesPagesPaths(t *testing.T) {
	script := readWorkflow(t, publishScript)
	pages := readWorkflow(t, ".github/workflows/pages.yml")
	s, p := scriptSiteSources(script), pagesSiteSources(pages)
	if len(s) == 0 || len(p) == 0 {
		t.Fatalf("empty list: script %v, pages.yml %v", s, p)
	}
	if d := siteSourceDrift(s, p); d != "" {
		t.Errorf("site-only list drifted from pages.yml:\n%s", d)
	}
}

func TestSiteSourceDriftNamesTheMismatch(t *testing.T) {
	script := "site_sources=(\n  docs/a.md\n  docs/b.md\n)\ncase \"$f\" in site/*) ok=1 ;; esac\n"
	pages := "    paths:\n      - 'site/**'\n      - 'docs/a.md'\n      - 'docs/c.md'\n      - 'main.go'\n      - '.github/workflows/pages.yml'\n  workflow_dispatch:\n"
	d := siteSourceDrift(scriptSiteSources(script), pagesSiteSources(pages))
	if !strings.Contains(d, "docs/b.md") || !strings.Contains(d, "docs/c.md") || strings.Contains(d, "main.go:") || strings.Contains(d, "pages.yml\n") {
		t.Errorf("drift = %q", d)
	}
	ok := "site_sources=(\n docs/a.md\n)\nsite/*) \n"
	if d := siteSourceDrift(scriptSiteSources(ok), pagesSiteSources("paths:\n  - 'docs/a.md'\n  - 'site/**'\n  - 'main.go'\n")); d != "" {
		t.Errorf("equal sets drifted: %q", d)
	}
}
