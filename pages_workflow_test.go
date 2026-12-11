package main

import (
	"os"
	"strings"
	"testing"
)

func readWorkflow(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip("no " + path + " in this tree")
	}
	return string(b)
}

// block returns the lines of the top-level-indented YAML block that starts at the first line
// equal to header, up to the next line indented no deeper than it.
func block(t *testing.T, doc, header string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	for i, l := range lines {
		if l != header {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		var out []string
		for _, n := range lines[i+1:] {
			if strings.TrimSpace(n) != "" && len(n)-len(strings.TrimLeft(n, " ")) <= indent {
				break
			}
			out = append(out, n)
		}
		return strings.Join(out, "\n")
	}
	t.Fatalf("no %q block", header)
	return ""
}

func TestPublishWorkflowRunsEveryCandidateAndMainPush(t *testing.T) {
	doc := readWorkflow(t, ".github/workflows/publish.yml")
	push := block(t, doc, "  push:")
	if strings.Contains(push, "paths-ignore:") || strings.Contains(push, "paths:") {
		t.Errorf("publish.yml push trigger filters paths, so a site-only push gets no checks:\n%s", push)
	}
	if !strings.Contains(push, "branches: [main, candidate]") {
		t.Errorf("publish.yml push trigger lacks branches: [main, candidate]:\n%s", push)
	}
	if !strings.Contains(block(t, doc, "on:"), "workflow_dispatch:") {
		t.Error("publish.yml lost workflow_dispatch")
	}
}

// ADR 0474: a main push runs build and publish only; the ruleset vouched for the SHA on the
// candidate's checks. Candidate pushes and dispatches run every job.
func TestPublishWorkflowGatesMainPushOnBuildAlone(t *testing.T) {
	doc := readWorkflow(t, ".github/workflows/publish.yml")
	suite := []string{"test", "smoke-platform", "smoke-pm", "smoke-repo"}
	skip := "github.event_name != 'push' || github.ref != 'refs/heads/main'"
	for _, job := range suite {
		b := block(t, doc, "  "+job+":")
		if !strings.Contains(squash(b), "if: "+skip) {
			t.Errorf("job %s lacks the main-push skip `if: %s`:\n%s", job, skip, b)
		}
	}
	if strings.Contains(squash(block(t, doc, "  build:")), "\n    if:") {
		t.Error("build must run on every event, but carries an if:")
	}

	pub := block(t, doc, "  publish:")
	needs := ""
	cond := ""
	lines := strings.Split(pub, "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "    needs:"):
			needs = l
		case strings.HasPrefix(l, "    if:"):
			cond = l
			for _, n := range lines[i+1:] {
				if strings.HasPrefix(n, "      ") {
					cond += " " + strings.TrimSpace(n)
				} else {
					break
				}
			}
		}
	}
	for _, job := range append([]string{"build"}, suite...) {
		if !strings.Contains(needs, job) {
			t.Errorf("publish needs lacks %s: %q", job, needs)
		}
	}
	if !strings.Contains(cond, "!cancelled()") {
		t.Errorf("publish if: lacks !cancelled(), so a skipped suite job skips publish: %q", cond)
	}
	for _, want := range []string{"github.ref == 'refs/heads/main'", "needs.build.result == 'success'", "github.event_name == 'push'"} {
		if !strings.Contains(cond, want) {
			t.Errorf("publish if: lacks %q: %q", want, cond)
		}
	}
	for _, job := range suite {
		if !strings.Contains(cond, "needs."+job+".result == 'success'") {
			t.Errorf("publish if: does not require %s success on a non-push event: %q", job, cond)
		}
	}
	if strings.Index(cond, "!cancelled()") > strings.Index(cond, "github.ref") {
		t.Errorf("publish if: must start with !cancelled(): %q", cond)
	}
}

// squash puts a block's lines under a leading newline so a job-level key is findable as "\n    key:".
func squash(b string) string { return "\n" + b }

func TestPagesWorkflowShape(t *testing.T) {
	doc := readWorkflow(t, ".github/workflows/pages.yml")
	push := block(t, doc, "  push:")
	if !strings.Contains(push, "paths:") || !strings.Contains(push, "'site/**'") {
		t.Errorf("pages.yml push trigger lacks paths with site/**:\n%s", push)
	}
	for _, want := range []string{"'site/**'", "'docs/install.md'", "'docs/configuration.md'", "'docs/gitlab.md'", "'docs/jira.md'", "'GLOSSARY.md'", "'main.go'", "'.github/workflows/pages.yml'"} {
		if !strings.Contains(push, want) {
			t.Errorf("pages.yml push paths lack %s:\n%s", want, push)
		}
	}
	perms := block(t, doc, "permissions:")
	for _, want := range []string{"pages: write", "id-token: write", "contents: read"} {
		if !strings.Contains(perms, want) {
			t.Errorf("pages.yml permissions lack %q", want)
		}
	}
	for _, want := range []string{"workflow_dispatch:", "github-pages", "concurrency:", "npm ci", "npm test", "actions/upload-pages-artifact@v5", "actions/deploy-pages@v5"} {
		if !strings.Contains(doc, want) {
			t.Errorf("pages.yml lacks %q", want)
		}
	}
}
