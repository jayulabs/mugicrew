package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/browser"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/release"
	"jayulabs.org/mugicrew/report"
	"jayulabs.org/mugicrew/scan"
)

// reportAPIBase is the seam tests point at a local server standing in for api.github.com.
var reportAPIBase = report.APIBase

// reportOpen launches the prefilled form's URL; a var so tests stub the browser.
var reportOpen = browser.Open

const reportUsage = "usage: mugicrew report search <terms> | mugicrew report file <draft.md> [--allow <rule>]..."

// runReport is `mugicrew report` (ADR 0476): search the public jayulabs/mugicrew
// issues for a duplicate, or file a draft as a scanned, prefilled issue form the human
// submits. It takes no claim, writes no bead and never writes the draft.
func runReport(argv []string, w io.Writer) error {
	if len(argv) >= 2 && argv[0] == "file" {
		return runReportFile(argv[1:], w)
	}
	if len(argv) < 2 || argv[0] != "search" {
		return errors.New(reportUsage)
	}
	hits, err := report.Search(reportAPIBase, strings.Join(argv[1:], " "))
	if err != nil {
		return err
	}
	if len(hits) == 0 {
		fmt.Fprintln(w, "no matches in jayulabs/mugicrew issues")
		return nil
	}
	for _, h := range hits {
		fmt.Fprintf(w, "[%s] %s\n  %s\n", h.State, h.Title, h.URL)
	}
	return nil
}

// runReportFile is `report file <draft.md> [--allow <rule>]...`.
func runReportFile(argv []string, w io.Writer) error {
	var path string
	var allow []string
	for i := 0; i < len(argv); i++ {
		switch {
		case argv[i] == "--allow" && i+1 < len(argv):
			i++
			allow = append(allow, argv[i])
		case path == "" && !strings.HasPrefix(argv[i], "--"):
			path = argv[i]
		default:
			return errors.New(reportUsage)
		}
	}
	if path == "" {
		return errors.New(reportUsage)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return report.File(string(src), allow, gatherReportFacts, reportPrivate, reportOpen, w)
}

// The facts source's seams; tests stub them, as upgrade_verb_test.go stubs release.Classify.
var (
	reportClassify    = release.Classify
	reportToolVersion = toolVersion
	reportDoctorRows  = doctorRows
)

// toolVersion is the first line of `<name> --version`, "" when it can't be read.
func toolVersion(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, "--version").Output()
	if err != nil {
		return ""
	}
	return firstLine(string(out))
}

func orUnknown(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "unknown"
	}
	return s
}

// installMethod names how this mugicrew was installed, from the release classifier.
func installMethod() string {
	if sourceRoot != "" {
		return "from-source"
	}
	in := reportClassify()
	switch {
	case strings.HasPrefix(in.Exe, "/nix/store/"):
		return "nix"
	case in.Mode == release.NpmGlobal:
		return "npm-global"
	case in.Mode == release.ProjectLocal:
		return "project-local"
	case in.Mode == release.PnpmGlobal:
		return "pnpm-global"
	case in.Mode == release.YarnGlobal:
		return "yarn-global"
	case in.Mode == release.NpxTemp:
		return "npx"
	}
	return "unknown"
}

// gatherReportFacts reads the version line and doctor's warn/FAIL rows, read-only
// (doctorRows fixes nothing and writes no bead). An unreadable fact is "unknown".
func gatherReportFacts() report.Facts {
	f := report.Facts{Line: fmt.Sprintf("mugicrew %s, %s/%s, install %s, bd %s, claude %s",
		versionString(), runtime.GOOS, runtime.GOARCH, installMethod(),
		orUnknown(reportToolVersion("bd")), orUnknown(reportToolVersion("claude")))}
	f.Doctor = doctorFacts()
	return f
}

func doctorFacts() (lines []string) {
	defer func() {
		if recover() != nil {
			lines = []string{"doctor unknown"}
		}
	}()
	for _, r := range reportDoctorRows() {
		if needsFix(r) {
			lines = append(lines, fmt.Sprintf("%s %s: %s", r.status, r.name, r.detail))
		}
	}
	return lines
}

// reportBeadPrefix is the issue prefix of the Bead Graph in beadsDir (the same dir
// the Dolt remotes come from), "" when unreadable; a var so tests stub it (root
// tests must not run bd).
var reportBeadPrefix = func(beadsDir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bd", "config", "get", "issue_prefix")
	cmd.Env = append(os.Environ(), "BEADS_DIR="+beadsDir)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// reportGraphDir is the Bead Graph's dir: an ambient BEADS_DIR, else resolved from
// the git root as inheritGraph does; "" when none resolves (not fatal: D7). A var
// so tests stub it.
var reportGraphDir = func(root string) string {
	if dir := os.Getenv("BEADS_DIR"); dir != "" {
		return dir
	}
	dir, err := bd.GraphDir(root)
	if err != nil {
		return ""
	}
	return dir
}

// reportDoltRemotes lists every Dolt remote url of the graph; a var so tests stub it.
var reportDoltRemotes = backup.RemoteURLs

// reportPrivate reads the Workspace's private identifiers for the scan; a var so
// tests stub it with a fixture Workspace.
var reportPrivate = workspacePrivate

// workspacePrivate reads the home directory, git user.email, every git remote's host,
// the Dolt remote host and the bead-ID prefix. Whatever can't be read derives no rule:
// outside a git Workspace the scan keeps the in-house set plus the home path.
func workspacePrivate() scan.Derived {
	d := scan.Derived{}
	d.Home, _ = os.UserHomeDir()
	root, err := git.RepoRoot()
	if err != nil {
		return d
	}
	gitOut := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	d.Email = gitOut("config", "user.email")
	for _, name := range strings.Fields(gitOut("remote")) {
		for _, u := range strings.Fields(gitOut("remote", "get-url", "--all", name)) {
			d.Hosts = append(d.Hosts, urlHost(u))
		}
	}
	if beadsDir := reportGraphDir(root); beadsDir != "" {
		d.BeadPrefix = reportBeadPrefix(beadsDir)
		if urls, err := reportDoltRemotes(beadsDir); err == nil {
			for _, u := range urls {
				d.Hosts = append(d.Hosts, urlHost(u))
			}
		}
	}
	return d
}

// urlHost is the host of a remote URL, either scheme://[user@]host[:port]/path or
// scp-style [user@]host:path; "" when none can be read.
func urlHost(raw string) string {
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil {
			return u.Hostname()
		}
		return ""
	}
	host, _, ok := strings.Cut(raw, ":")
	if !ok {
		return ""
	}
	if _, h, found := strings.Cut(host, "@"); found {
		host = h
	}
	return host
}
