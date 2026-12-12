package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/release"
)

func TestReportSearchPrintsMatchesOutsideAWorkspace(t *testing.T) {
	t.Chdir(t.TempDir()) // no git, no graph
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"items":[{"title":"Doctor lies","state":"closed","html_url":"https://github.com/jayulabs/mugicrew/issues/3"}]}`))
	}))
	defer srv.Close()
	old := reportAPIBase
	reportAPIBase = srv.URL
	defer func() { reportAPIBase = old }()

	var out bytes.Buffer
	if err := runReport([]string{"search", "doctor", "lies"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Doctor lies", "closed", "https://github.com/jayulabs/mugicrew/issues/3"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q lacks %q", out.String(), want)
		}
	}
}

func TestReportSearchZeroMatchesAndRefusal(t *testing.T) {
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code != 200 {
			http.Error(w, "limit", code)
			return
		}
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()
	old := reportAPIBase
	reportAPIBase = srv.URL
	defer func() { reportAPIBase = old }()

	var out bytes.Buffer
	if err := runReport([]string{"search", "x"}, &out); err != nil || !strings.Contains(out.String(), "no matches") {
		t.Errorf("zero matches: out %q err %v", out.String(), err)
	}
	code = 429
	out.Reset()
	err := runReport([]string{"search", "x"}, &out)
	if err == nil || strings.Contains(out.String(), "no matches") {
		t.Errorf("rate limit: out %q err %v; want an error and no 'no matches'", out.String(), err)
	}
}

func TestReportRejectsOtherSubcommandsWithUsage(t *testing.T) {
	for _, argv := range [][]string{nil, {"file"}, {"file", "d.md", "--bogus"}, {"search"}, {"bogus"}} {
		if err := runReport(argv, &bytes.Buffer{}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runReport(%v) = %v, want a usage error", argv, err)
		}
	}
}

func TestReportNeedsNoGraphAndIsInHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := requireGraph([]string{"report", "search", "x"}); err != nil {
		t.Errorf("requireGraph(report search) = %v", err)
	}
	if !strings.Contains(usage, "mugicrew report search") {
		t.Error("usage does not list report")
	}
}

const verbDraft = "kind: feature\ntitle: Dark mode\n\n## problem\nToo bright\n\n## proposal\nA theme key\n"

// A fake bd on PATH records every call, so a report that touched the Bead Graph shows.
func TestReportFileLeavesTheBeadGraphUntouched(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "bd.log")
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "bd"), []byte("#!/bin/sh\necho \"$@\" >> "+log+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stubFacts(t, func(string) string { return "" }, func() []result { return nil })
	draft := filepath.Join(dir, "draft.md")
	if err := os.WriteFile(draft, []byte(verbDraft), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var opened string
	old := reportOpen
	reportOpen = func(u string) error { opened = u; return nil }
	defer func() { reportOpen = old }()

	if err := runReport([]string{"file", draft}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(opened, "https://github.com/jayulabs/mugicrew/issues/new?template=feature.yml") {
		t.Errorf("opened %q", opened)
	}
	if b, err := os.ReadFile(log); err == nil {
		t.Errorf("bd was called: %s", b)
	}
	if b, _ := os.ReadFile(draft); string(b) != verbDraft {
		t.Errorf("the verb rewrote the draft: %q", b)
	}
	if err := requireGraph([]string{"report", "file", draft}); err != nil {
		t.Errorf("requireGraph(report file) = %v", err)
	}
}

func TestReportFileAllowFlagPassesOnlyTheNamedRule(t *testing.T) {
	stubFacts(t, func(string) string { return "" }, func() []result { return nil })
	dir := t.TempDir()
	draft := filepath.Join(dir, "d.md")
	os.WriteFile(draft, []byte("kind: feature\ntitle: t\n\n## problem\npassword=hunter22\n## proposal\np\n"), 0o644)
	old := reportOpen
	calls := 0
	reportOpen = func(string) error { calls++; return nil }
	defer func() { reportOpen = old }()

	if err := runReport([]string{"file", draft}, &bytes.Buffer{}); err == nil || calls != 0 {
		t.Errorf("without --allow: err %v, opener calls %d", err, calls)
	}
	if err := runReport([]string{"file", draft, "--allow", "secret-assignment"}, &bytes.Buffer{}); err != nil || calls != 1 {
		t.Errorf("with --allow: err %v, opener calls %d", err, calls)
	}
}

func stubFacts(t *testing.T, tool func(string) string, rows func() []result) {
	t.Helper()
	oc, ot, or, op := reportClassify, reportToolVersion, reportDoctorRows, reportBeadPrefix
	reportBeadPrefix = func(string) string { return "" }
	reportClassify = func() release.Install { return release.Install{Mode: release.NpmGlobal} }
	reportToolVersion, reportDoctorRows = tool, rows
	t.Cleanup(func() { reportClassify, reportToolVersion, reportDoctorRows, reportBeadPrefix = oc, ot, or, op })
}

func fileWithFacts(t *testing.T, draft string) (string, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "d.md")
	os.WriteFile(p, []byte(draft), 0o644)
	var opened string
	old := reportOpen
	reportOpen = func(u string) error { opened = u; return nil }
	defer func() { reportOpen = old }()
	err := runReport([]string{"file", p}, &bytes.Buffer{})
	u, _ := url.Parse(opened)
	return u.Query().Get("versions") + "|" + u.Query().Get("proposal"), err
}

func TestReportFileBugCarriesVersionsAndFailingDoctorRows(t *testing.T) {
	stubFacts(t, func(n string) string { return map[string]string{"bd": "1.4", "claude": "2.0.1"}[n] },
		func() []result {
			return []result{quiet(stOK, "tools", "fine"), {status: stWarn, name: "push", detail: "unset"}, {status: stFail, name: "bd store", detail: "gone"}}
		})
	oldV := version
	version = "9.9.9"
	defer func() { version = oldV }()
	got, err := fileWithFacts(t, "kind: bug\ntitle: t\n\n## what-happened\nw\n## expected\ne\n## steps\ns\n## versions\nmine\n")
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("mine\nmugicrew 9.9.9, %s/%s, install npm-global, bd 1.4, claude 2.0.1\nwarn push: unset\nFAIL bd store: gone|", runtime.GOOS, runtime.GOARCH)
	if got != want {
		t.Errorf("versions\n got %q\nwant %q", got, want)
	}
}

func TestReportFileFeatureGetsTheVersionLineOnly(t *testing.T) {
	stubFacts(t, func(string) string { return "1" },
		func() []result { return []result{{status: stFail, name: "x", detail: "y"}} })
	got, err := fileWithFacts(t, verbDraft)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "|A theme key\nmugicrew ") || strings.Contains(got, "FAIL") {
		t.Errorf("got %q", got)
	}
}

func TestReportFileUnreadableFactsAreUnknownAndStillSucceed(t *testing.T) {
	stubFacts(t, func(string) string { return "" },
		func() []result { panic("doctor blew up") })
	got, err := fileWithFacts(t, "kind: bug\ntitle: t\n\n## what-happened\nw\n## expected\ne\n## steps\ns\n## versions\nmine\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "bd unknown, claude unknown") || !strings.Contains(got, "doctor unknown") {
		t.Errorf("got %q", got)
	}
}

func TestWorkspacePrivateDerivesFromAFixtureWorkspacesGitConfig(t *testing.T) {
	dir := t.TempDir()
	for _, a := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "bob@corp.example"},
		{"remote", "add", "origin", "git@git.corp.example:team/r.git"},
		{"remote", "add", "mirror", "https://user@mirror.lan.example:8443/team/r.git"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	t.Chdir(dir)
	t.Setenv("BEADS_DIR", "")
	stubFacts(t, func(string) string { return "" }, func() []result { return nil })
	var prefixDir, remotesDir string
	og, or := reportGraphDir, reportDoltRemotes
	t.Cleanup(func() { reportGraphDir, reportDoltRemotes = og, or })
	reportGraphDir = func(string) string { return "/graph/.beads" }
	reportDoltRemotes = func(d string) ([]string, error) { remotesDir = d; return nil, nil }
	reportBeadPrefix = func(d string) string { prefixDir = d; return "mc" }
	d := workspacePrivate()
	if prefixDir != "/graph/.beads" || remotesDir != prefixDir {
		t.Errorf("prefix read from %q, remotes from %q; both must use the resolved graph dir", prefixDir, remotesDir)
	}
	if d.BeadPrefix != "mc" {
		t.Errorf("prefix = %q", d.BeadPrefix)
	}
	if d.Email != "bob@corp.example" {
		t.Errorf("email = %q", d.Email)
	}
	for _, h := range []string{"git.corp.example", "mirror.lan.example"} {
		if !slices.Contains(d.Hosts, h) {
			t.Errorf("hosts %v lack %s", d.Hosts, h)
		}
	}
	if home, _ := os.UserHomeDir(); d.Home != home {
		t.Errorf("home = %q", d.Home)
	}
}

func TestReportScansForTheDoltRemoteHostWithoutAmbientBeadsDir(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(dir)
	t.Setenv("BEADS_DIR", "")
	stubFacts(t, func(string) string { return "" }, func() []result { return nil })
	og, or := reportGraphDir, reportDoltRemotes
	t.Cleanup(func() { reportGraphDir, reportDoltRemotes = og, or })
	reportGraphDir = func(string) string { return "/graph/.beads" }
	reportDoltRemotes = func(d string) ([]string, error) {
		if d != "/graph/.beads" {
			t.Errorf("graph dir = %q", d)
		}
		return []string{"https://dolt.secret-lan.example/db", "file:///mnt/bk"}, nil
	}
	if d := workspacePrivate(); !slices.Contains(d.Hosts, "dolt.secret-lan.example") {
		t.Fatalf("hosts %v lack the Dolt host", d.Hosts)
	}
	reportGraphDir = func(string) string { return "" }
	if d := workspacePrivate(); slices.Contains(d.Hosts, "dolt.secret-lan.example") {
		t.Errorf("no graph must derive nothing, got %v", d.Hosts)
	}
	reportGraphDir = func(string) string { return "/graph/.beads" }
	p := filepath.Join(t.TempDir(), "d.md")
	os.WriteFile(p, []byte("kind: feature\ntitle: t\n\n## problem\npush to dolt.secret-lan.example failed\n## proposal\np\n"), 0o644)
	old := reportOpen
	reportOpen = func(string) error { t.Error("opened"); return nil }
	defer func() { reportOpen = old }()
	var out bytes.Buffer
	err := runReport([]string{"file", p}, &out)
	if err == nil || !strings.Contains(err.Error()+out.String(), "remote-host") {
		t.Errorf("want remote-host block, err %v out %q", err, out.String())
	}
}

func TestInstallMethodNamesEveryClassifiedMode(t *testing.T) {
	oc, os_ := reportClassify, sourceRoot
	t.Cleanup(func() { reportClassify, sourceRoot = oc, os_ })
	sourceRoot = ""
	for mode, want := range map[release.Mode]string{
		release.NpmGlobal: "npm-global", release.ProjectLocal: "project-local",
		release.PnpmGlobal: "pnpm-global", release.YarnGlobal: "yarn-global",
		release.NpxTemp: "npx", release.Unknown: "unknown",
	} {
		reportClassify = func() release.Install { return release.Install{Mode: mode} }
		if got := installMethod(); got != want {
			t.Errorf("mode %v: %q, want %q", mode, got, want)
		}
	}
}
