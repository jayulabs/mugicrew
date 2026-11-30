package jira

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contract"
)

// TestMain runs every test on the sealed floor behind the failing-bd fence: none reaches the
// live Bead Graph, and one that runs bd fails the binary with the leak verdict (ADR 0467).
func TestMain(m *testing.M) {
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("jira")
	restoreCore := bd.Use(bdtest.Floor())
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("jira", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}

const (
	siteCfg  = "[jira]\nsite = \"acme.atlassian.net\"\n"
	itemJSON = `{"key":"ABC-1","fields":{"summary":"Fix it","status":{"name":"Open","statusCategory":{"key":"new"}}}}`
)

// intakeWorkspace is a Workspace root whose shared config is cfg, with a fake acli on PATH
// printing out and a per-test bdtest fake as the graph; it returns the root, the acli argv log
// and the fake.
func intakeWorkspace(t *testing.T, cfg, out string, seed ...bd.Bead) (root, argvLog string, g *bdtest.Fake) {
	t.Helper()
	root = t.TempDir()
	if err := exec.Command("git", "init", "-q", root).Run(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(root, ".mugicrew", "config.toml"), []byte(cfg), 0o644)
	g = bdtest.New(t, seed...)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "out"), []byte(out), 0o644)
	os.WriteFile(filepath.Join(dir, "acli"), []byte("#!/bin/sh\necho \"$*\" >> "+dir+"/argv.log\ncat "+dir+"/out\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return root, filepath.Join(dir, "argv.log"), g
}

// filedOf is every Signal the run filed: title, body, ref.
func filedOf(g *bdtest.Fake) [][3]string {
	var out [][3]string
	for _, b := range g.CreatedByRun() {
		out = append(out, [3]string{b.Title, b.Description, b.ExternalRef})
	}
	return out
}

// liveCarrier is a seeded open Signal carrying jira-ABC-1.
var liveCarrier = bd.Bead{ID: "mc-old", Kind: contract.KindSignal, Status: "open", ExternalRef: "jira-ABC-1"}

func TestIntakeFilesARefCarryingSignal(t *testing.T) {
	root, log, g := intakeWorkspace(t, siteCfg, itemJSON)
	res, err := Intake(root, "ABC-1")
	if err != nil || res.Key != "ABC-1" || res.Carrier != "" || res.ID == "" {
		t.Fatalf("res %+v err %v", res, err)
	}
	filed := filedOf(g)
	if b := g.Bead(res.ID); b.Kind != contract.KindSignal || b.ExternalRef != "jira-ABC-1" {
		t.Errorf("filed %+v, want a kind:signal carrying jira-ABC-1", b)
	}
	wantBody := "Jira work item ABC-1: https://acme.atlassian.net/browse/ABC-1\n\nTriage reads this work item from Jira; this body only points at it:\n\n    acli jira workitem view ABC-1\n"
	if want := [][3]string{{"ABC-1: Fix it", wantBody, "jira-ABC-1"}}; !slices.Equal(filed, want) {
		t.Errorf("filed %q, want %q", filed, want)
	}
	if b, _ := os.ReadFile(log); string(b) != "jira workitem view ABC-1 --fields summary,status --json\n" {
		t.Errorf("acli argv log %q: want exactly one view call", b)
	}
}

func TestIntakeMovedKeyWins(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, `{"key":"NEW-9","fields":{"summary":"Moved","status":{"name":"Open","statusCategory":{"key":"new"}}}}`)
	res, err := Intake(root, "OLD-1")
	if err != nil || res.Key != "NEW-9" || res.ID == "" {
		t.Fatalf("res %+v err %v", res, err)
	}
	f := filedOf(g)[0]
	if f[0] != "NEW-9: Moved" || f[2] != "jira-NEW-9" || !strings.Contains(f[1], "https://acme.atlassian.net/browse/NEW-9") {
		t.Errorf("filed %q, want the returned key throughout", f)
	}
}

func TestIntakeReintakeSupersedesOntoCarrier(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, itemJSON, liveCarrier)
	res, err := Intake(root, "ABC-1")
	if err != nil || res.Carrier != "mc-old" || res.Key != "ABC-1" || res.ID == "" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if n := len(filedOf(g)); n != 1 {
		t.Errorf("filed %d, want 1", n)
	}
	if b := g.Bead(res.ID); b.Status != "closed" || b.CloseReason != "duplicate: mc-old" {
		t.Errorf("new Signal = %+v, want closed duplicate: mc-old", b)
	}
	if got, _ := g.Edges(res.ID, bd.Down, "supersedes"); len(got) != 1 || got[0].Bead.ID != "mc-old" {
		t.Errorf("supersedes edges = %+v, want one onto mc-old", got)
	}
	if b := g.Bead("mc-old"); b.Status != "open" {
		t.Errorf("carrier = %+v, want untouched", b)
	}
}

func TestIntakeTwiceFilesTwoVisibleDuplicates(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, itemJSON)
	first, err := Intake(root, "ABC-1")
	if err != nil || first.Carrier != "" {
		t.Fatalf("first %+v err %v", first, err)
	}
	second, err := Intake(root, "ABC-1")
	if err != nil || second.Carrier != first.ID {
		t.Fatalf("second %+v err %v, want it onto the first", second, err)
	}
	if n := len(filedOf(g)); n != 2 {
		t.Errorf("filed %d, want both", n)
	}
}

func TestIntakeAfterCarrierClosedStaysLive(t *testing.T) {
	closed := liveCarrier
	closed.Status = "closed"
	root, _, g := intakeWorkspace(t, siteCfg, itemJSON, closed)
	res, err := Intake(root, "ABC-1")
	if err != nil || res.Carrier != "" {
		t.Errorf("res %+v err %v", res, err)
	}
	if b := g.Bead(res.ID); b.Status != "open" {
		t.Errorf("new Signal = %+v, want it live", b)
	}
}

func TestIntakeRefusesABadSiteBeforeAcliRuns(t *testing.T) {
	for name, cfg := range map[string]string{
		"no jira table": "gate = \"x\"\n",
		"no site":       "[jira]\n",
		"site with /":   "[jira]\nsite = \"acme.atlassian.net/x\"\n",
	} {
		root, log, g := intakeWorkspace(t, cfg, itemJSON)
		res, err := Intake(root, "ABC-1")
		if err == nil || !strings.Contains(err.Error(), "site") || !strings.Contains(err.Error(), "config.toml") {
			t.Errorf("%s: err = %v, want a refusal naming the key and the config file", name, err)
		}
		if _, statErr := os.Stat(log); statErr == nil || len(g.CreatedByRun()) != 0 || res != (IntakeResult{}) {
			t.Errorf("%s: acli ran, a Signal was filed, or res = %+v", name, res)
		}
	}
}

func TestIntakeBadSiteNamesTheLayerThatSuppliedIt(t *testing.T) {
	root, _, _ := intakeWorkspace(t, siteCfg, "")
	local := cfglayer.LocalPath(root)
	os.MkdirAll(filepath.Dir(local), 0o755)
	os.WriteFile(local, []byte("[jira]\n"), 0o644)
	if _, err := Intake(root, "ABC-1"); err == nil || !strings.Contains(err.Error(), local) {
		t.Errorf("err = %v, want it to name %s", err, local)
	}
}

func TestIntakeUnparseableOutputFilesNothing(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, "usage: acli")
	res, err := Intake(root, "ABC-1")
	if want := "intake jira ABC-1: acli gave unexpected output for ABC-1; it may be too old (check 'acli --version' and update)"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	if len(g.CreatedByRun()) != 0 || res != (IntakeResult{}) {
		t.Errorf("filed %v, res %+v, want nothing", filedOf(g), res)
	}
}

func TestIntakeUnknownKeyFilesNothing(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, "")
	dir := strings.SplitN(os.Getenv("PATH"), ":", 2)[0]
	os.WriteFile(filepath.Join(dir, "acli"), []byte("#!/bin/sh\nif [ \"$2\" = view ]; then echo 'no such item' >&2; exit 1; fi\nexit 1\n"), 0o755)
	res, err := Intake(root, "NOPE-1")
	if err == nil || !strings.HasPrefix(err.Error(), "intake jira NOPE-1: ") || len(g.CreatedByRun()) != 0 || res != (IntakeResult{}) {
		t.Errorf("res %+v err %v filed %v", res, err, filedOf(g))
	}
}

func TestIntakeWrapsLookupAndFilingErrors(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, itemJSON)
	boom := errors.New("boom")
	g.FailOn("List", "*", boom)
	if res, err := Intake(root, "ABC-1"); err == nil || err.Error() != "intake jira ABC-1: boom" || res != (IntakeResult{Key: "ABC-1"}) {
		t.Errorf("CarrierOf res %+v err = %v", res, err)
	}
	g.Heal("List", "*")
	g.FailOn("Create", "*", boom)
	if res, err := Intake(root, "ABC-1"); err == nil || err.Error() != "intake jira ABC-1: boom" || res != (IntakeResult{Key: "ABC-1"}) {
		t.Errorf("NewSignalWithRef res %+v err = %v", res, err)
	}
}

func TestIntakePartialSupersedeFailureKeepsTheID(t *testing.T) {
	root, _, g := intakeWorkspace(t, siteCfg, itemJSON, liveCarrier)
	g.FailOn("Supersede", "*", errors.New("boom"))
	res, err := Intake(root, "ABC-1")
	if res.ID == "" {
		t.Fatalf("res %+v err %v, want the filed ID", res, err)
	}
	if want := "intake jira ABC-1: filed " + res.ID + " but could not supersede it onto mc-old: boom"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	if res.Carrier != "" {
		t.Errorf("res %+v, want no carrier", res)
	}
}
