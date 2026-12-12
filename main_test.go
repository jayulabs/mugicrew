package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"jayulabs.org/mugicrew/hitlclaim"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/brook"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contexts/contextstest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/jinbe"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/luffy"
	"jayulabs.org/mugicrew/nami"
	"jayulabs.org/mugicrew/peerliveness"
	"jayulabs.org/mugicrew/rebase"
	"jayulabs.org/mugicrew/session"
	"jayulabs.org/mugicrew/withdraw"
)

// The reconcile verb resolves a kind's owner through the registry + crew table
// and dispatches via Crewmate.Run. research must reach Nami (whose Run takes the
// agentic runResearch path) instead of erroring as the old hardcoded
// nami.Reconcile did on a kind with no reconcile handler (FR4).
func TestCrewForRoutesKindToOwner(t *testing.T) {
	c, err := crewFor(contract.KindResearch)
	if err != nil {
		t.Fatalf("crewFor(research): %v", err)
	}
	if _, ok := c.(nami.Nami); !ok {
		t.Errorf("research owner = %T, want nami.Nami", c)
	}
	// ADR 0129: a Signal's owner is Luffy, so `reconcile <signal>` and `signal
	// triage` reach the triager the TUI launches.
	if sig, err := crewFor(contract.KindSignal); err != nil {
		t.Fatalf("crewFor(signal): %v", err)
	} else if _, ok := sig.(luffy.Luffy); !ok {
		t.Errorf("signal owner = %T, want luffy.Luffy", sig)
	}
	// The Checkpoint container resolves to Jinbe's crew() entry: the
	// registry row jinbe→checkpoint now has a wired crewmate, so the loop dispatches it.
	cp, err := crewFor(contract.KindCheckpoint)
	if err != nil {
		t.Fatalf("crewFor(checkpoint): %v", err)
	}
	if _, ok := cp.(jinbe.Jinbe); !ok {
		t.Errorf("checkpoint owner = %T, want jinbe.Jinbe", cp)
	}
	// An Errand resolves to Brook's crew() entry (Spec D2), so l launches it.
	tk, err := crewFor(contract.KindErrand)
	if err != nil {
		t.Fatalf("crewFor(errand): %v", err)
	}
	if _, ok := tk.(brook.Brook); !ok {
		t.Errorf("errand owner = %T, want brook.Brook", tk)
	}
	// An unregistered kind is a loud error, not a nil crewmate.
	if _, err := crewFor(contract.Kind("nonesuch")); err == nil {
		t.Error("unknown kind must error")
	}
}

// A leading -C <dir> (Spec FR2) is stripped before verb dispatch, bare TUI
// included, and makes the Workspace root this process's cwd, so every child it
// spawns (detached loop, pinned/restart exec, tmux panes, reconcile) starts there.
// Without -C the argv and cwd are untouched (self-hosting parity).
func TestWorkspaceArgsResolvesDashC(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "root"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()

	for _, tc := range []struct {
		argv, want []string
	}{
		{[]string{"-C", sub, "loop", "status"}, []string{"loop", "status"}},
		{[]string{"-C", root}, []string{}}, // the bare TUI path
	} {
		t.Chdir(elsewhere)
		got, err := workspaceArgs(tc.argv)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("workspaceArgs(%v) = %v, %v; want %v", tc.argv, got, err, tc.want)
		}
		pwd, err := exec.Command("pwd").Output()
		if err != nil || strings.TrimSpace(string(pwd)) != root {
			t.Errorf("after %v a spawned child's cwd = %q, %v; want the Workspace root %q", tc.argv, pwd, err, root)
		}
	}

	t.Chdir(elsewhere)
	if got, err := workspaceArgs([]string{"ps"}); err != nil || !slices.Equal(got, []string{"ps"}) {
		t.Errorf("no -C: workspaceArgs = %v, %v; want argv untouched", got, err)
	}
	if cwd, _ := os.Getwd(); cwd != elsewhere {
		t.Errorf("no -C: cwd = %q, want it untouched %q", cwd, elsewhere)
	}
	for _, argv := range [][]string{{"-C"}, {"-C", elsewhere, "ps"}} {
		if _, err := workspaceArgs(argv); err == nil {
			t.Errorf("workspaceArgs(%v): want an error (no dir / not a git repo)", argv)
		}
	}
}

// Every user verb (Spec FR6) resolves the Bead Graph first and refuses
// when none resolves; internal verbs (reconcile, pivot, abort, ps) only inherit.
// A resolved graph is exported as BEADS_DIR, so every child mugicrew spawns
// carries it (FR8, FR9).
func TestRequireGraphRefusesUserVerbsAndExportsBeadsDir(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("BEADS_DIR", "")
	t.Setenv("BEADS_ACTOR", "kept") // the shell's own, so the gate probes nothing
	origRoot := git.RepoRoot
	t.Cleanup(func() { git.RepoRoot = origRoot })
	git.RepoRoot = func() (string, error) { return ws, nil }
	var asked []string
	useGraph(t, &asked, func(dir string) (string, error) { return "", &bd.NoGraphError{Dir: dir} })

	for _, argv := range [][]string{{}, {"signal", "new"}, {"signal", "triage", "mc-1"}, {"signal", "offshoot"}, {"errand", "new"}, {"intake", "jira", "ABC-1"}, {"latch", "jira", "ABC-1"}, {"surgery", "new"}, {"surgery", "end", "mc-1"}, {"session", "launch", "mc-1"}, {"loop"}, {"loop", "--watch"}, {"loop", "start"}, {"loop", "start", "--watch"}, {"loop", "status"}, {"loop", "stop"}, {"loop", "--rev=abc", "--lock-fd=3"}, {"chart", "append", "mc-1", "Notes", "- x"}} {
		err := requireGraph(argv)
		if err == nil || !strings.Contains(err.Error(), "mugicrew init") {
			t.Errorf("requireGraph(%v) = %v, want the no-graph refusal", argv, err)
		}
	}
	for _, argv := range [][]string{{"reconcile", "mc-1"}, {"pivot", "confirm", "mc-1"}, {"abort", "mc-1"}, {"ps"}} {
		asked = nil
		if err := requireGraph(argv); err != nil || asked != nil {
			t.Errorf("requireGraph(%v) = %v, asked %v; want an internal verb to only inherit", argv, err, asked)
		}
	}
	// The loop image inherits its launcher's BEADS_DIR; one with none was exec'd by
	// a pre-ADR-0089 loop's restart and resolves the graph itself.
	t.Setenv("BEADS_DIR", "/g/.beads")
	asked = nil
	if err := requireGraph([]string{"loop", "--detached", "--rev=abc"}); err != nil || asked != nil {
		t.Errorf("loop image with BEADS_DIR: requireGraph = %v, asked %v; want it to only inherit", err, asked)
	}
	t.Setenv("BEADS_DIR", "")

	useGraph(t, &asked, func(string) (string, error) { return "/g/.beads", nil })
	asked = nil
	if err := requireGraph([]string{"loop", "start"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked, []string{ws}) {
		t.Errorf("graph resolved from %v, want the Workspace root %q", asked, ws)
	}
	out, err := exec.Command("sh", "-c", "echo $BEADS_DIR").Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != "/g/.beads" {
		t.Errorf("a spawned child's BEADS_DIR = %q, %v; want /g/.beads", got, err)
	}
}

// A user verb pins its bd actor as BEADS_ACTOR once the graph is exported, so
// every child claims and closes as one actor; a shell's own BEADS_ACTOR wins and
// an internal verb sets nothing. A degraded read's bare-name fallback is exported
// the same way (bd.Actor() returns it as the name).
func TestRequireGraphPinsBeadsActor(t *testing.T) {
	t.Setenv("BEADS_DIR", "")
	origRoot := git.RepoRoot
	t.Cleanup(func() { git.RepoRoot = origRoot })
	git.RepoRoot = func() (string, error) { return t.TempDir(), nil }
	useGraph(t, nil, func(string) (string, error) { return "/g/.beads", nil })
	defer bd.PinActor("me@box")()

	t.Setenv("BEADS_ACTOR", "")
	if err := requireGraph([]string{"reconcile", "mc-1"}); err != nil || os.Getenv("BEADS_ACTOR") != "" {
		t.Errorf("internal verb: err %v, BEADS_ACTOR %q; want nothing set", err, os.Getenv("BEADS_ACTOR"))
	}
	if err := requireGraph([]string{"loop", "start"}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", "echo $BEADS_ACTOR").Output()
	if got := strings.TrimSpace(string(out)); err != nil || got != "me@box" {
		t.Errorf("a spawned child's BEADS_ACTOR = %q, %v; want me@box", got, err)
	}

	restore := bd.PinActor("bare")
	defer restore()
	t.Setenv("BEADS_ACTOR", "")
	if err := requireGraph([]string{"checkup"}); err != nil || os.Getenv("BEADS_ACTOR") != "bare" {
		t.Errorf("fallback actor: err %v, BEADS_ACTOR %q; want bare", err, os.Getenv("BEADS_ACTOR"))
	}

	t.Setenv("BEADS_ACTOR", "zed@dev")
	if err := requireGraph([]string{"loop", "start"}); err != nil || os.Getenv("BEADS_ACTOR") != "zed@dev" {
		t.Errorf("preset: err %v, BEADS_ACTOR %q; want zed@dev kept", err, os.Getenv("BEADS_ACTOR"))
	}
}

// runInteractive runs the composed triage command in the cwd its bead routed to:
// it sets the exec'd command's Dir to that cwd (repo root for a leaf
// Signal) and hands it the terminal. Asserted via the argv + cwd seam
// (interactiveExec) with no real process.
func TestRunInteractiveSetsCwdAndArgv(t *testing.T) {
	stubCommonDir(t)
	orig := interactiveExec
	defer func() { interactiveExec = orig }()
	noDrafts(t)

	var got *exec.Cmd
	interactiveExec = func(cmd *exec.Cmd) error { got = cmd; return nil }

	ac := contract.AgentCommand{Argv: []string{"mugicrew", "signal", "triage", "sig1"}}
	if err := runInteractive(ac, cwdAt("/repo/root"), bd.Bead{ID: "sig1"}, ""); err != nil {
		t.Fatalf("runInteractive: %v", err)
	}
	if got == nil {
		t.Fatal("interactiveExec must receive the composed command")
	}
	if got.Dir != "/repo/root" {
		t.Errorf("triage cwd = %q, want the repo root", got.Dir)
	}
	if strings.Join(got.Args, " ") != "mugicrew signal triage sig1" {
		t.Errorf("triage argv = %v, want the triage verb", got.Args)
	}

	// An empty argv is a loud error, not a spawn.
	if err := runInteractive(contract.AgentCommand{}, cwdAt("/repo/root"), bd.Bead{}, ""); err == nil {
		t.Error("empty argv must error")
	}
}

// The triage verb hands a claude session to the TTY just like the TUI, so it
// records hitl.launched with the pre-assigned session id and hitl.exited with the
// session's exit (Spec FR29).
func TestRunInteractiveEmitsHitlEvents(t *testing.T) {
	stubCommonDir(t)
	origExec := interactiveExec
	defer func() { interactiveExec = origExec }()
	noDrafts(t)

	// The session writes its transcript's cost-state, which hitl.exited carries
	// top-level like hitl-run's (Spec FR11).
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	interactiveExec = func(*exec.Cmd) error {
		os.MkdirAll(cfg+"/projects/-repo", 0o755)
		os.WriteFile(cfg+"/projects/-repo/sess-1.jsonl", []byte(`{"type":"cost-state","totalCostUSD":0.75,"totalAPIDuration":900,"modelUsage":{},"hasUnknownModelCost":false}`+"\n"), 0o644)
		return exec.Command("sh", "-c", "exit 3").Run()
	}
	capt := eventlogtest.Capture(t)

	ac := contract.AgentCommand{Argv: []string{"claude", "--session-id", "sess-1"}, SessionID: "sess-1"}
	if err := runInteractive(ac, cwdAt("/repo"), bd.Bead{ID: "sig1", Kind: contract.KindSignal}, ""); err == nil {
		t.Fatal("a non-zero session exit must surface as an error")
	}
	evs := hitlEvents(*capt)
	if len(evs) != 2 || evs[0].Name != "hitl.launched" || evs[1].Name != "hitl.exited" {
		t.Fatalf("events = %+v, want hitl.launched then hitl.exited", evs)
	}
	if a := evs[0].Attrs; a["session"] != "sess-1" || a["bead"] != "sig1" || a["crewmate"] != "luffy" {
		t.Errorf("hitl.launched attrs = %v, want session sess-1, bead sig1, crewmate luffy", a)
	}
	if a := evs[1].Attrs; a["session"] != "sess-1" || a["exit"] != 3 {
		t.Errorf("hitl.exited attrs = %v, want session sess-1, exit 3", a)
	}
	if a := evs[1].Attrs; a["cost_usd"] != 0.75 || a["api_ms"] != 900 {
		t.Errorf("hitl.exited attrs = %v, want the transcript's cost", a)
	}
}

// A triage session whose transcript ends in a continued-in record puts
// continued_in on hitl.exited and spawns the follower before it (Spec mc-11b8 FR21).
func TestRunInteractiveSpawnsFollowerOnHandoff(t *testing.T) {
	stubCommonDir(t)
	origExec, origSpawn := interactiveExec, spawnFollower
	defer func() { interactiveExec, spawnFollower = origExec, origSpawn }()
	noDrafts(t)
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	cs := `{"type":"cost-state","totalCostUSD":1.5,"totalAPIDuration":3000}` + "\n"
	ci := `{"type":"continued-in","sessionId":"sess-1","continuedInSessionId":"dest-9"}` + "\n"
	interactiveExec = func(*exec.Cmd) error {
		os.MkdirAll(cfg+"/projects/-repo", 0o755)
		return os.WriteFile(cfg+"/projects/-repo/sess-1.jsonl", []byte(cs+cs+ci), 0o644)
	}
	capt := eventlogtest.Capture(t)
	var dest string
	var exitedBefore bool
	spawnFollower = func(_ []any, m contract.Metered, _ string) error {
		dest = m.ContinuedIn
		for _, e := range *capt {
			exitedBefore = exitedBefore || e.Name == "hitl.exited"
		}
		return nil
	}
	ac := contract.AgentCommand{Argv: []string{"claude", "--session-id", "sess-1"}, SessionID: "sess-1"}
	if err := runInteractive(ac, cwdAt("/repo"), bd.Bead{ID: "sig1", Kind: contract.KindSignal}, ""); err != nil {
		t.Fatal(err)
	}
	if dest != "dest-9" || exitedBefore {
		t.Errorf("spawn dest=%q, hitl.exited already written=%v; want dest-9, false", dest, exitedBefore)
	}
	evs := hitlEvents(*capt)
	if a := evs[len(evs)-1].Attrs; a["continued_in"] != "dest-9" || a["cost_usd"] != 1.5 {
		t.Errorf("hitl.exited attrs = %v, want continued_in dest-9 and the source's own 1.5", a)
	}
}

// hitlEvents drops the claim.* events, leaving the session's own.
func hitlEvents(evs []eventlogtest.Event) []eventlogtest.Event {
	return slices.DeleteFunc(slices.Clone(evs), func(e eventlogtest.Event) bool { return strings.HasPrefix(e.Name, "claim.") })
}

// cwdAt is a resolveCwd result for a fixed cwd with a no-op teardown.
func cwdAt(dir string) func() (string, func(), error) {
	return func() (string, func(), error) { return dir, func() {}, nil }
}

// noDrafts stubs the triage verb's Draft delete/publish to no-ops and installs a
// bdtest graph seeded with an open sig1 (runInteractive claims its Signal before
// launching, so the claim needs one), so a test of its exec seam touches no live bd.
func noDrafts(t *testing.T) {
	t.Helper()
	bdtest.New(t, bd.Bead{ID: "sig1", Kind: contract.KindSignal, Status: "open"})
	origDrop, origPub, origSync := dropDrafts, publishDrafts, syncPublished
	t.Cleanup(func() { dropDrafts, publishDrafts, syncPublished = origDrop, origPub, origSync })
	syncPublished = func() {}
	dropDrafts = func(bd.Bead, bd.Serializer) error { return nil }
	publishDrafts = func(string, []any) error { return nil }
}

// fakeBd puts a stub `bd` first on PATH for the loop end-to-end tests, whose re-exec'd
// child keeps the CLI Core and runs it: `show`
// prints showJSON, `dep list` prints depsJSON, the kind:task list is empty, anything else fails. Every argv is
// appended to the returned log, so a test can assert what was (not) written.
func fakeBd(t *testing.T, showJSON, depsJSON string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "bd.log")
	script := `#!/bin/sh
echo "$*" >> "$FAKE_BD_LOG"
[ -n "$FAKE_BD_PATH" ] && echo "$PATH" >> "$FAKE_BD_PATH"
case "$1" in
show) printf '%s' "$FAKE_BD_SHOW" ;;
dep) printf '%s' "$FAKE_BD_DEPS" ;;
list) case "$*" in *kind:task*) printf '[]' ;; *) exit 1 ;; esac ;; # the loop's start check finds no legacy bead
*) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "bd"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_BD_LOG", logPath)
	t.Setenv("FAKE_BD_SHOW", showJSON)
	t.Setenv("FAKE_BD_DEPS", depsJSON)
	return logPath
}

// rootSignal and rootChart seed the beads the reconcile refusals read.
var (
	rootSignal = bd.Bead{ID: "mc-s", Title: "sig", Status: "open", Kind: contract.KindSignal, Labels: []string{"kind:signal"}}
	rootChart  = bd.Bead{ID: "mc-c", Title: "ch", Status: "open", Kind: contract.KindChart, Labels: []string{"kind:chart"}}
)

// graphWrites is every logged Core call of f that is not a read.
func graphWrites(f *bdtest.Fake) []string {
	var w []string
	for _, c := range f.Calls() {
		switch strings.Fields(c)[0] {
		case "Show", "List", "Ready", "Edges", "Comments", "Skeleton", "SearchClosed":
		default:
			w = append(w, c)
		}
	}
	return w
}

// The fast-lane flags of `mugicrew reconcile` (ADR 0035 §10): a bad
// flag set is a usage error before bd is touched, and every refusal — a non-Signal
// kind, a missing or empty body file, a Signal already charted — errors with no
// `bd create` (nothing spawned).
func TestRunReconcileFastLaneRefusals(t *testing.T) {
	signal, chart := rootSignal, rootChart
	body := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(body, []byte("the spec body"), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(empty, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, argv := range [][]string{
		{},
		{"mc-s", "--title", "t"},          // --title without --spec
		{"mc-s", "--spec"},                // --spec missing its value
		{"mc-s", "--spec", body, "extra"}, // stray positional
		{"mc-s", "--bogus"},
		{"mc-s", "--ref", "PROJ-1"}, // --ref without --initiative
	} {
		f := bdtest.New(t, signal)
		if err := runReconcile(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runReconcile(%q) = %v, want a usage error", argv, err)
		}
		if c := f.Calls(); len(c) != 0 {
			t.Errorf("runReconcile(%q) touched the graph before rejecting its flags: %q", argv, c)
		}
	}

	// A non-Signal kind is a usage error (D2), checked before the body file
	// is read — so even a missing file reports the kind, not the read failure.
	bdtest.New(t, chart)
	if err := runReconcile([]string{"mc-c", "--spec", filepath.Join(t.TempDir(), "nope.md")}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("--spec on a Chart = %v, want a usage error", err)
	}

	chartedBy := bd.Bead{ID: "mc-c", Status: "open", Kind: contract.KindChart, Labels: []string{"kind:chart"}, CausedBy: "mc-s"}
	for name, tc := range map[string]struct {
		show bd.Bead
		deps *bd.Bead
		file string
	}{
		"non-signal kind": {chart, nil, body},
		"missing body":    {signal, nil, filepath.Join(t.TempDir(), "nope.md")},
		"empty body":      {signal, nil, empty},
		"charted signal":  {signal, &chartedBy, body},
	} {
		beads := []bd.Bead{tc.show}
		if tc.deps != nil {
			beads = append(beads, *tc.deps)
		}
		f := bdtest.New(t, beads...)
		id := tc.show.ID
		if err := runReconcile([]string{id, "--spec", tc.file}); err == nil {
			t.Errorf("%s: runReconcile must error", name)
		}
		if w := graphWrites(f); len(w) != 0 {
			t.Errorf("%s: wrote despite refusing: %q", name, w)
		}
	}
}

// The reroute flags of `mugicrew reconcile` (Spec decision 3, ADR 0322): a bad flag
// set is a usage error before bd is touched; a non-Signal, a missing body file or an
// unpaired pivot errors with nothing created.
func TestRunReconcileRerouteFlagRefusals(t *testing.T) {
	signal, chart := rootSignal, rootChart
	body := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(body, []byte("a body"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"mc-s", "--pivot", body},                        // --checkpoint is required
		{"mc-s", "--critique", body},                     // likewise
		{"mc-s", "--merge-into", "mc-p", body},           // likewise
		{"mc-s", "--checkpoint", "mc-a", "--spec", body}, // not beside the other legs
		{"mc-s", "--checkpoint", "mc-a", "--initiative", body},
		{"mc-s", "--checkpoint", "mc-a", "--critique", body, "--context", "x"},
		{"mc-s", "--checkpoint", "mc-a", "--critique", body, "--title", "t"},
		{"mc-s", "--checkpoint", "mc-a", "--critique", body, "--ref", "R-1"},
		{"mc-s", "--checkpoint"},                                 // missing its value
		{"mc-s", "--checkpoint", "mc-a", "--pivot"},              // missing its value
		{"mc-s", "--checkpoint", "mc-a", "--merge-into", "mc-p"}, // missing the evidence file
		{"mc-s", "--checkpoint", "mc-a", "--critique", body, "extra"},
	} {
		f := bdtest.New(t, signal)
		if err := runReconcile(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runReconcile(%q) = %v, want a usage error", argv, err)
		}
		if c := f.Calls(); len(c) != 0 {
			t.Errorf("runReconcile(%q) touched the graph before rejecting its flags: %q", argv, c)
		}
	}

	f := bdtest.New(t, signal)
	if err := runReconcile([]string{"mc-s", "--checkpoint", "mc-a", "--checkpoint", "mc-b", "--pivot", body}); err == nil || !strings.Contains(err.Error(), "second --checkpoint") {
		t.Errorf("a second --checkpoint = %v, want it refused by name", err)
	}
	if c := f.Calls(); len(c) != 0 {
		t.Errorf("a second --checkpoint touched the graph: %q", c)
	}

	bdtest.New(t, chart)
	if err := runReconcile([]string{"mc-c", "--checkpoint", "mc-a", "--critique", body}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("reroute flags on a Chart = %v, want a usage error", err)
	}

	for name, argv := range map[string][]string{
		"missing body":  {"mc-s", "--checkpoint", "mc-a", "--critique", filepath.Join(t.TempDir(), "nope.md")},
		"missing merge": {"mc-s", "--checkpoint", "mc-a", "--merge-into", "mc-p", filepath.Join(t.TempDir(), "nope.md")},
		"unpaired":      {"mc-s", "--checkpoint", "mc-a", "--pivot", body},
	} {
		f := bdtest.New(t, signal)
		if err := runReconcile(argv); err == nil {
			t.Errorf("%s: runReconcile must error", name)
		}
		if w := graphWrites(f); len(w) != 0 {
			t.Errorf("%s: wrote despite refusing: %q", name, w)
		}
	}
}

// Spec D3: `mugicrew reconcile --initiative` shares the fast lane's flag rules —
// one body flag at a time, a usage error before bd is touched — and a refusal (a
// non-Signal, a Signal already charted) spawns nothing.
func TestRunReconcileInitiativeRefusals(t *testing.T) {
	signal, chart := rootSignal, rootChart
	body := filepath.Join(t.TempDir(), "initiative.md")
	if err := os.WriteFile(body, []byte("## Done when\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"mc-s", "--initiative"},
		{"mc-s", "--initiative", body, "--spec", body},
	} {
		f := bdtest.New(t, signal)
		if err := runReconcile(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runReconcile(%q) = %v, want a usage error", argv, err)
		}
		if c := f.Calls(); len(c) != 0 {
			t.Errorf("runReconcile(%q) touched the graph before rejecting its flags: %q", argv, c)
		}
	}
	bdtest.New(t, chart)
	if err := runReconcile([]string{"mc-c", "--initiative", body}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("--initiative on a Chart = %v, want a usage error", err)
	}
	f := bdtest.New(t, signal, bd.Bead{ID: "mc-c", Status: "open", Kind: contract.KindChart, Labels: []string{"kind:chart"}, CausedBy: "mc-s"})
	if err := runReconcile([]string{"mc-s", "--initiative", body, "--title", "effort"}); err == nil || !strings.Contains(err.Error(), "already has chart mc-c") {
		t.Errorf("--initiative on a charted Signal = %v, want the Chart refusal", err)
	}
	if w := graphWrites(f); len(w) != 0 {
		t.Errorf("wrote despite refusing: %q", w)
	}
}

// `mugicrew pivot confirm` rejects a bad flag set as a usage error before bd is
// touched (the sweep itself is tested in zoro).
func TestRunPivotConfirmUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{"ws-pv"},                        // --spec is required
		{"ws-pv", "--title", "t"},        // still no --spec
		{"ws-pv", "--spec", "f", "more"}, // stray positional
	} {
		f := bdtest.New(t)
		if err := runPivotConfirm(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotConfirm(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runPivotConfirm(%q) touched bd: %q", argv, l)
		}
	}
}

// `mugicrew pivot dismiss` rejects each malformed call as a usage error, and a missing
// --critique file as a read error, before bd is touched.
func TestRunPivotDismissUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{"--gist", "g", "--drafted-by", "ws-pv"}, // no pivot id
		{"ws-pv", "--drafted-by", "ws-pv"},       // no --gist
		{"ws-pv", "--gist", " ", "--drafted-by", "ws-pv"},                                         // empty --gist
		{"ws-pv", "--gist", "g"},                                                                  // no --drafted-by
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "more"},                                 // stray positional
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--nope"},                               // unknown flag
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--rewrite", "ws-ask"},                  // no =<file>
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--rewrite", "=f.md"},                   // no ask
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--rewrite", "ws-ask="},                 // no file
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--rewrite", "a=f", "--rewrite", "a=g"}, // repeated ask
	} {
		f := bdtest.New(t)
		if err := runPivotDismiss(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotDismiss(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runPivotDismiss(%q) touched bd: %q", argv, l)
		}
	}
	f := bdtest.New(t)
	missing := filepath.Join(t.TempDir(), "absent.md")
	if err := runPivotDismiss([]string{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--critique", missing}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing --critique file = %v, want a not-exist error", err)
	}
	if l := f.Calls(); len(l) != 0 {
		t.Errorf("missing --critique file touched bd: %q", l)
	}
	if err := runPivotDismiss([]string{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv", "--rewrite", "ws-ask=" + missing}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing --rewrite file = %v, want a not-exist error", err)
	}
	if l := f.Calls(); len(l) != 0 {
		t.Errorf("missing --rewrite file touched bd: %q", l)
	}
}

// `mugicrew pivot amend` rejects each malformed call as a usage error, and a missing
// --critique file as a read error, before bd is touched.
func TestRunPivotAmendUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{"--gist", "g", "--amendment", "a", "--drafted-by", "ws-pv"},      // no pivot id
		{"ws-pv", "--amendment", "a", "--drafted-by", "ws-pv"},            // no --gist
		{"ws-pv", "--gist", "g", "--drafted-by", "ws-pv"},                 // no --amendment
		{"ws-pv", "--gist", "g", "--amendment", " ", "--drafted-by", "x"}, // empty --amendment
		{"ws-pv", "--gist", "g", "--amendment", "a"},                      // no --drafted-by
		{"ws-pv", "--gist", "g", "--amendment", "a", "--drafted-by", "x", "more"},
		{"ws-pv", "--gist", "g", "--amendment", "a", "--drafted-by", "x", "--nope"},
	} {
		f := bdtest.New(t)
		if err := runPivotAmend(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotAmend(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runPivotAmend(%q) touched bd: %q", argv, l)
		}
	}
	f := bdtest.New(t)
	missing := filepath.Join(t.TempDir(), "absent.md")
	if err := runPivotAmend([]string{"ws-pv", "--gist", "g", "--amendment", "a", "--drafted-by", "x", "--critique", missing}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing --critique file = %v, want a not-exist error", err)
	}
	if l := f.Calls(); len(l) != 0 {
		t.Errorf("missing --critique file touched bd: %q", l)
	}
}

// `mugicrew pivot raise` takes exactly one errand id; anything else is a usage error
// before bd is touched.
func TestRunPivotRaiseUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{""},
		{"ws-t", "more"},                         // stray positional
		{"--pivot", "f"},                         // a flag where the errand goes
		{"ws-t", "--critique"},                   // a flag with no file
		{"ws-t", "--merge-into", "p"},            // a merge with no evidence file
		{"ws-t", "--merge-into", "--pivot", "f"}, // a flag where a value goes
		{"ws-t", "--bogus", "f"},
	} {
		f := bdtest.New(t)
		if err := runPivotRaise(argv, io.Discard); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotRaise(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runPivotRaise(%q) touched bd: %q", argv, l)
		}
	}
}

// A flagged raise reads every body file before it touches bd: a missing one writes
// nothing, and a bad shape is refused by the verb with only reads run.
func TestRunPivotRaiseFlags(t *testing.T) {
	dir := t.TempDir()
	body := filepath.Join(dir, "b.md")
	if err := os.WriteFile(body, []byte("body"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := bdtest.New(t)
	if err := runPivotRaise([]string{"ws-t", "--critique", filepath.Join(dir, "missing")}, io.Discard); err == nil {
		t.Error("a missing body file was accepted")
	}
	if l := f.Calls(); len(l) != 0 {
		t.Errorf("a missing body file touched bd: %q", l)
	}
	for _, argv := range [][]string{
		{"ws-t", "--pivot", body},                                      // pivot without Critique
		{"ws-t", "--pivot", body, "--pivot", body, "--critique", body}, // two pivots
		{"ws-t", "--merge-into", "ws-p", body},                         // merge without Critique
	} {
		f := bdtest.New(t, bd.Bead{ID: "ws-t", Status: "open", Kind: contract.KindErrand, Labels: []string{"kind:errand"}})
		err := runPivotRaise(argv, io.Discard)
		if err == nil || strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotRaise(%q) = %v, want the verb's shape refusal", argv, err)
		}
		if w := graphWrites(f); len(w) != 0 {
			t.Errorf("runPivotRaise(%q): graph write %q", argv, w)
		}
	}
}

// A probe on a bead that is not an open Errand refuses, names the offshoot-Signal
// fallback and writes nothing (only show is run).
func TestRunPivotRaiseRefusesNonErrand(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "ws-t", Status: "open", Kind: contract.KindSignal, Labels: []string{"kind:signal"}})
	err := runPivotRaise([]string{"ws-t"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "offshoot Signal") {
		t.Errorf("runPivotRaise = %v, want a refusal naming the offshoot Signal", err)
	}
	if w := graphWrites(f); len(w) != 0 {
		t.Errorf("graph write %q", w)
	}
}

// `mugicrew surgery new` refuses a missing or empty --title, as signal new does,
// before bd is touched.
func TestRunSurgeryNewUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{"--problem", "p"},          // --title is required
		{"--title", ""},             // and non-empty
		{"--title", "t", "--bogus"}, // unknown flag
		{"--title", "t", "more"},    // stray positional
		{"--title", "t", "--initiative", "x", "--checkpoint", "y"}, // a joined Checkpoint decides membership
		{"--title", "t", "--context", "c", "--checkpoint", "y"},    // a join inherits its Checkpoint's context
		{"--title", "t", "--context", "nope"},                      // unknown: refused before any fetch or create
	} {
		f := bdtest.New(t)
		if err := runSurgeryNew(argv); err == nil {
			t.Errorf("runSurgeryNew(%q) = nil, want a usage error", argv)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runSurgeryNew(%q) touched bd: %q", argv, l)
		}
	}
}

// `mugicrew surgery end` refuses a missing id or stray args before bd is touched.
func TestRunSurgeryEndUsage(t *testing.T) {
	for _, argv := range [][]string{{}, {""}, {"ws-sg", "more"}} {
		f := bdtest.New(t)
		if err := runSurgeryEnd(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runSurgeryEnd(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runSurgeryEnd(%q) touched bd: %q", argv, l)
		}
	}
}

// `mugicrew land-lineage` takes exactly one branch; anything else is a usage error
// (main exits non-zero on it) before the land lock or git is touched.
func TestRunLandLineageUsage(t *testing.T) {
	for _, argv := range [][]string{{}, {"lineage/stock/x-1", "more"}} {
		if err := runLandLineage(argv, io.Discard); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runLandLineage(%q) = %v, want a usage error", argv, err)
		}
	}
}

// A refused or killed push prints the remote's reason and git's stderr; others pass through.
func TestLineageFailurePrintsRemoteWords(t *testing.T) {
	got := lineageFailure(&git.PushRefused{Remote: "origin", Reason: "[remote rejected] (hook declined)", Stderr: "no thanks, said the hook"}).Error()
	for _, want := range []string{"origin", "(hook declined)", "no thanks, said the hook"} {
		if !strings.Contains(got, want) {
			t.Errorf("refused message %q lacks %q", got, want)
		}
	}
	if got := lineageFailure(&git.PushUnknown{Remote: "origin", Stderr: "stuck here"}).Error(); !strings.Contains(got, "stuck here") {
		t.Errorf("unknown message %q lacks stderr", got)
	}
	plain := errors.New("plain")
	if lineageFailure(plain) != plain {
		t.Error("a plain error was rewrapped")
	}
}

// `mugicrew pivot escalate` likewise refuses a bad flag set before bd is touched.
func TestRunPivotEscalateUsage(t *testing.T) {
	for _, argv := range [][]string{
		{},
		{"ws-pv"},                            // --evidence is required
		{"ws-pv", "--spec", "f"},             // not a confirm flag
		{"ws-pv", "--evidence", "f", "more"}, // stray positional
	} {
		f := bdtest.New(t)
		if err := runPivotEscalate(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runPivotEscalate(%q) = %v, want a usage error", argv, err)
		}
		if l := f.Calls(); len(l) != 0 {
			t.Errorf("runPivotEscalate(%q) touched bd: %q", argv, l)
		}
	}
}

// serveLoop holds the single-loop lock around the loop's run and is the loop's
// lifecycle writer: started once held, stopped on a clean exit, failed on a fatal
// error. A second loop is refused with the holder's pid and logs nothing.
func TestServeLoopLockAndLifecycleEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	evs := eventlogtest.Capture(t)
	var refusal error
	err := serveLoop(path, loopMarkers{lockFd: -1}, "", func(func(loop.State)) (*loop.Restart, error) {
		refusal = serveLoop(path, loopMarkers{lockFd: -1}, "", func(func(loop.State)) (*loop.Restart, error) { t.Fatal("second loop ran"); return nil, nil })
		var out strings.Builder
		runLoopStatus(path, &out)
		if want := fmt.Sprintf("state: on\npid: %d\n\nin flight: 0\n", os.Getpid()); out.String() != want {
			t.Errorf("status while held = %q; want %q", out.String(), want)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if refusal == nil || !strings.Contains(refusal.Error(), fmt.Sprintf("loop is already on (pid %d)", os.Getpid())) {
		t.Fatalf("second loop = %v; want a 'loop is already on' refusal", refusal)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.started", "loop.stopped"}) {
		t.Fatalf("events = %v; want started, stopped (refusal unlogged)", got)
	}
	if (*evs)[0].Attrs["detached"] != false {
		t.Fatalf("loop.started attrs = %v; want detached=false", (*evs)[0].Attrs)
	}
	if _, ok := (*evs)[1].Attrs["dur_ms"]; !ok {
		t.Fatalf("loop.stopped attrs = %v; want dur_ms", (*evs)[1].Attrs)
	}
	var out strings.Builder
	runLoopStatus(path, &out)
	if out.String() != "state: off\n" {
		t.Fatalf("status after exit = %q; want off", out.String())
	}

	*evs = nil
	boom := errors.New("boom")
	if err := serveLoop(path, loopMarkers{lockFd: -1}, "", func(func(loop.State)) (*loop.Restart, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("fatal run = %v; want boom", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.started", "loop.failed"}) {
		t.Fatalf("events = %v; want started, failed", got)
	}

	*evs = nil
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o644)
	if err := serveLoop(filepath.Join(blocker, "loop.lock"), loopMarkers{lockFd: -1}, "", func(func(loop.State)) (*loop.Restart, error) { return nil, nil }); err == nil {
		t.Fatal("unopenable lock: want an error")
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("events = %v; want failed", got)
	}
}

// serveLoop maps each loop.State the run reports onto the lock body, and loop
// status --json passes every field through, restart_to and failed_rev included.
func TestServeLoopMapsStateOntoBody(t *testing.T) {
	eventlogtest.Capture(t)
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	pid := os.Getpid()
	err := serveLoop(path, loopMarkers{rev: "0123456789abcdef", lockFd: -1}, "/nix/store/x/bin/mugicrew", func(onState func(loop.State)) (*loop.Restart, error) {
		for _, c := range []struct {
			s    loop.State
			want string
		}{
			{loop.State{State: "on", Rev: "0123456789abcdef"},
				fmt.Sprintf(`{"state":"on","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew"}`, pid)},
			{loop.State{State: "on", Rev: "0123456789abcdef", FailedRev: "fedcba9876543210"},
				fmt.Sprintf(`{"state":"on","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew","failed_rev":"fedcba9876543210"}`, pid)},
			{loop.State{State: "draining", Rev: "0123456789abcdef", RestartTo: "fedcba9876543210", Inflight: []bd.Bead{{ID: "mc-a", Title: "Build: a"}}},
				fmt.Sprintf(`{"state":"draining","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew","inflight":["Build: a"],"restart_to":"fedcba9876543210"}`, pid)},
		} {
			onState(c.s)
			var out strings.Builder
			if err := runLoopStatusJSON(path, &out); err != nil || out.String() != c.want+"\n" {
				t.Errorf("status --json after %+v = %q, %v; want %s", c.s, out.String(), err, c.want)
			}
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if runLoopStatusJSON(path, &out); out.String() != `{"state":"off","pid":0}`+"\n" {
		t.Fatalf("status --json after exit = %q; want off", out.String())
	}
}

// With an inherited lock fd (a restart's exec, ADR 0062 §5) serveLoop adopts the
// lock instead of acquiring it, rewrites the old image's body to its own (on, the
// new rev and store path, no restart_to or failed_rev) and logs loop.started
// restarted=true.
func TestServeLoopAdoptsInheritedLock(t *testing.T) {
	evs := eventlogtest.Capture(t)
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	old, err := looplock.Acquire(path, "0123456789abcdef", "/nix/store/old/bin/mugicrew", "")
	if err != nil {
		t.Fatal(err)
	}
	old.Write(looplock.Status{State: looplock.Draining, Rev: "0123456789abcdef", RestartTo: "fedcba9876543210", FailedRev: "0000"})
	fd, err := old.InheritFd()
	if err != nil {
		t.Fatal(err)
	}
	fd, err = syscall.Dup(fd) // the exec'd image's fd: same open file, so the flock stays held
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	err = serveLoop(path, loopMarkers{detached: true, rev: "fedcba9876543210", lockFd: fd}, "/nix/store/new/bin/mugicrew", func(func(loop.State)) (*loop.Restart, error) {
		var out strings.Builder
		want := fmt.Sprintf(`{"state":"on","pid":%d,"rev":"fedcba9876543210","store_path":"/nix/store/new/bin/mugicrew"}`, os.Getpid())
		if runLoopStatusJSON(path, &out); out.String() != want+"\n" {
			t.Errorf("status --json after adopt = %q; want %s", out.String(), want)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.started", "loop.stopped"}) {
		t.Fatalf("events = %v; want started, stopped", got)
	}
	if a := (*evs)[0].Attrs; a["restarted"] != true || a["detached"] != true {
		t.Fatalf("loop.started attrs = %v; want restarted=true detached=true", a)
	}
	if st, _ := looplock.Read(path); st.State != looplock.Off {
		t.Fatalf("after exit: %+v; want off", st)
	}

	*evs = nil // an fd that does not hold the lock is refused, and that is a failed loop
	if err := serveLoop(path, loopMarkers{rev: "fedcba9876543210", lockFd: 0}, "", func(func(loop.State)) (*loop.Restart, error) { t.Fatal("ran"); return nil, nil }); err == nil {
		t.Fatal("adopt of stdin: want a refusal")
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("events = %v; want failed", got)
	}
}

// A run that returns a *loop.Restart execs its build in place (ADR 0062 §5): each
// loop kind keeps its argv shape and source (ADR 0090 §3) and adds --lock-fd=N, the held lock's fd with
// close-on-exec cleared, after loop.restarting {rev, store_path, dur_ms}. An exec
// that returns failed: loop.failed.
func TestServeLoopRestartExecs(t *testing.T) {
	orig := execLoop
	t.Cleanup(func() { execLoop = orig })
	const sha, bin = "fedcba9876543210fedcba9876543210fedcba98", "/nix/store/new-mugicrew/bin/mugicrew"
	for _, detached := range []bool{false, true} {
		evs := eventlogtest.Capture(t)
		path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
		var execd []string
		execLoop = func(b string, argv, env []string) error {
			execd = append([]string{b}, argv...)
			fd, _ := strconv.Atoi(strings.TrimPrefix(argv[len(argv)-1], lockFdArg))
			if flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0); errno != 0 || flags&syscall.FD_CLOEXEC != 0 {
				t.Errorf("lock fd %d flags %d (%v); want open without close-on-exec", fd, flags, errno)
			}
			if st, _ := looplock.Read(path); st.State != looplock.Draining || st.Pid != os.Getpid() {
				t.Errorf("lock at exec = %+v; want still held, draining", st)
			}
			if !slices.Equal(env, os.Environ()) {
				t.Errorf("exec env differs from ours")
			}
			return errors.New("no exec")
		}
		err := serveLoop(path, loopMarkers{detached: detached, rev: "0123456789abcdef", source: "/src/.git", watch: true, lockFd: -1}, "/nix/store/old-mugicrew/bin/mugicrew", func(onState func(loop.State)) (*loop.Restart, error) {
			if st, _ := looplock.Read(path); !st.Watch {
				t.Errorf("lock body = %+v; want watch: true", st)
			}
			onState(loop.State{State: looplock.Draining, Rev: "0123456789abcdef", RestartTo: sha})
			return &loop.Restart{Rev: sha, Bin: bin}, nil
		})
		if err == nil {
			t.Fatal("failed exec: want an error")
		}
		want := []string{bin, bin, "loop", revArg + sha, sourceArg + "/src/.git", watchArg}
		if detached {
			want = []string{bin, bin, "loop", detachedArg, revArg + sha, sourceArg + "/src/.git", watchArg}
		}
		if len(execd) != len(want)+1 || !slices.Equal(execd[:len(want)], want) || !strings.HasPrefix(execd[len(want)], lockFdArg) {
			t.Fatalf("detached=%v: exec'd %v; want %v %sN", detached, execd, want, lockFdArg)
		}
		if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.started", "loop.restarting", "loop.failed"}) {
			t.Fatalf("events = %v; want started, restarting, failed", got)
		}
		a := (*evs)[1].Attrs
		if _, ok := a["dur_ms"]; !ok || a["rev"] != sha || a["store_path"] != "/nix/store/new-mugicrew" {
			t.Fatalf("loop.restarting = %v; want rev, store_path, dur_ms", a)
		}
	}
}

// An installed (unpinned) loop restarts onto the swapped file at its startup path
// with the lock fd and no --rev, attached or detached (ADR 0406 §5).
func TestExecRestartUnpinnedCarriesLockFdWithoutRev(t *testing.T) {
	orig := execLoop
	t.Cleanup(func() { execLoop = orig })
	eventlogtest.Capture(t)
	const bin = "/usr/lib/node_modules/@jayulabs/mugicrew/bin/mugicrew"
	for _, detached := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
		lk, err := looplock.Acquire(path, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		var argv []string
		execLoop = func(_ string, a, _ []string) error { argv = a; return errors.New("no exec") }
		execRestart(lk, &loop.Restart{Rev: "1.2.3", Bin: bin}, loopMarkers{detached: detached, lockFd: -1}, bin, time.Second)
		lk.Close()
		for _, a := range argv {
			if strings.HasPrefix(a, revArg) {
				t.Fatalf("detached=%v: argv %v carries a rev", detached, argv)
			}
		}
		m, ok := parseLoopMarkers(argv[2:])
		if !ok || m.detached != detached || m.rev != "" || m.lockFd < 0 {
			t.Fatalf("argv %v parses to %+v, %v", argv, m, ok)
		}
	}
}

// A force stop has already logged its own effort.abandoned/loop.forced: serveLoop
// adds neither loop.stopped nor loop.failed, and the process exits cleanly.
func TestServeLoopForcedLogsNoStop(t *testing.T) {
	evs := eventlogtest.Capture(t)
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	if err := serveLoop(path, loopMarkers{lockFd: -1}, "", func(func(loop.State)) (*loop.Restart, error) { return nil, loop.ErrForced }); err != nil {
		t.Fatalf("forced = %v; want nil", err)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.started"}) {
		t.Fatalf("events = %v; want only loop.started", got)
	}
}

// loop stop signals the lock holder's pid once; --force waits for the loop to read
// draining, then signals again (never SIGKILL). Against a draining loop the one
// signal already forces, so nothing more is sent; against an off loop it reports
// off, succeeds, and sends nothing (FR12). Status shows a draining loop's in-flight titles.
func TestRunLoopStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	orig := signalLoop
	t.Cleanup(func() { signalLoop = orig })
	var sent []int
	signalLoop = func(pid int) error { sent = append(sent, pid); return nil }

	var off strings.Builder
	if err := runLoopStop(path, false, &off); err != nil || off.String() != "loop is off\n" {
		t.Fatalf("stop off = %v, %q; want 'loop is off', no error", err, off.String())
	}
	if len(sent) != 0 {
		t.Fatalf("stop off signalled %v", sent)
	}

	lk, err := looplock.Acquire(path, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Close()
	pid := os.Getpid()
	origWait := forceWait
	t.Cleanup(func() { forceWait = origWait })
	forceWait = 50 * time.Millisecond
	// A loop that never reads draining: the plain stop says so rather than return
	// early, so a stop after it can't mistake the window for "on" and force.
	if err := runLoopStop(path, false, io.Discard); err == nil || !strings.Contains(err.Error(), "will force") || !slices.Equal(sent, []int{pid}) {
		t.Fatalf("stop, never draining = %v, sent %v; want one signal to %d and a 'will force' error", err, sent, pid)
	}

	sent = nil
	signalLoop = func(p int) error { // the loop acts on the first signal by going draining
		sent = append(sent, p)
		return lk.Write(looplock.Status{State: looplock.Draining, Inflight: []string{"Build: a", "Build: b"}})
	}
	if err := runLoopStop(path, false, io.Discard); err != nil || !slices.Equal(sent, []int{pid}) {
		t.Fatalf("stop = %v, sent %v; want one signal to %d, returning once draining", err, sent, pid)
	}
	lk.Write(looplock.Status{State: looplock.On})

	sent = nil
	if err := runLoopStop(path, true, io.Discard); err != nil || !slices.Equal(sent, []int{pid, pid}) {
		t.Fatalf("stop --force = %v, sent %v; want two signals to %d", err, sent, pid)
	}
	var out strings.Builder
	runLoopStatus(path, &out)
	if want := fmt.Sprintf("state: draining\npid: %d\n\nin flight: 2\n", pid); out.String() != want {
		t.Fatalf("status = %q; want %q", out.String(), want)
	}

	sent = nil
	if err := runLoopStop(path, true, io.Discard); err != nil || len(sent) != 1 {
		t.Fatalf("stop --force while draining = %v, sent %v; want exactly one signal", err, sent)
	}

	// A restart drain is stopped like on: the first signal converts it (restart_to
	// cleared), and only --force sends the second (ADR 0063 §5).
	restartDrain := looplock.Status{State: looplock.Draining, RestartTo: "fedcba9876543210", Inflight: []string{"Build: a"}}
	signalLoop = func(p int) error {
		sent = append(sent, p)
		return lk.Write(looplock.Status{State: looplock.Draining, Inflight: restartDrain.Inflight})
	}
	for _, force := range []bool{false, true} {
		lk.Write(restartDrain)
		sent = nil
		want := []int{pid}
		if force {
			want = []int{pid, pid}
		}
		if err := runLoopStop(path, force, io.Discard); err != nil || !slices.Equal(sent, want) {
			t.Fatalf("stop force=%v on a restart drain = %v, sent %v; want %v", force, err, sent, want)
		}
	}
}

// --force sends its second signal no sooner than loop.StopWindow after the first,
// counted from the loop's receipt: a late first delivery must not shorten it.
func TestRunLoopStopForceWaitsWindow(t *testing.T) {
	for name, lag := range map[string]time.Duration{"prompt": 0, "first delivery lags": 100 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
			lk, err := looplock.Acquire(path, "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer lk.Close()
			defer func(w time.Duration) { loop.StopWindow = w }(loop.StopWindow)
			loop.StopWindow = 200 * time.Millisecond
			orig := signalLoop
			t.Cleanup(func() { signalLoop = orig })
			var at []time.Time
			signalLoop = func(int) error {
				if len(at) == 0 {
					time.Sleep(lag)
				}
				at = append(at, time.Now()) // the loop's receipt
				return lk.Write(looplock.Status{State: looplock.Draining})
			}
			if err := runLoopStop(path, true, io.Discard); err != nil || len(at) != 2 {
				t.Fatalf("stop --force = %v, %d signals; want 2", err, len(at))
			}
			if d := at[1].Sub(at[0]); d < loop.StopWindow {
				t.Fatalf("second signal %v after first; want >= %v", d, loop.StopWindow)
			}
		})
	}
}

// TestMain lets a test re-exec this binary as mugicrew itself: with
// MUGICREW_TEST_MAIN set, the process runs main on its args instead of the tests.
// stubCommonDir points git.CommonDir at a temp dir for one test. The launch lock and event
// log live under the common dir, and the nix build sandbox has no enclosing repo.
func stubCommonDir(t *testing.T) {
	t.Helper()
	common, was := t.TempDir(), git.CommonDir
	git.CommonDir = func() (string, error) { return common, nil }
	t.Cleanup(func() { git.CommonDir = was })
}

func TestMain(m *testing.M) {
	hitlclaim.PinNoSyncRemote() // a HITL claim is bd's local CAS unless a test pins the referee
	// The real checkout's marker, resolved before any test: a run that leaves it behind changes
	// how this Device's Work log behaves, so it fails the suite below. Skipped when the common
	// dir can't be resolved (the nix sandbox has no repo).
	marker, markerBefore := "", false
	if dir, err := git.CommonDir(); err == nil {
		marker = filepath.Join(dir, "mugicrew", session.WorklogMarker)
		_, serr := os.Stat(marker)
		markerBefore = serr == nil
	}
	if os.Getenv("MUGICREW_TEST_MAIN") != "" {
		version = os.Getenv("MUGICREW_TEST_VERSION") // the re-exec'd binary's stamps
		sourceRoot = os.Getenv("MUGICREW_TEST_SOURCE_ROOT")
		if os.Getenv("MUGICREW_TEST_TTY") != "" {
			stderrIsTTY = func() bool { return true }
		}
		main()
		os.Exit(0)
	}
	if bin := os.Getenv(spawnBin); bin != "" { // a TUI pane's `loop start`: spawn, then linger
		if _, _, err := spawnDetached(os.Getenv(spawnOut), bin, []string{"loop", detachedArg}); err != nil {
			os.Exit(1)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	// The nix sandbox has no git identity; integrate's own git commit-tree needs one.
	for _, k := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		os.Setenv(k+"_NAME", "t")
		os.Setenv(k+"_EMAIL", "t@t")
	}
	// loop start's gitlab preflight would otherwise read the real repo (none in the nix sandbox).
	git.LandStrategyName = func() (string, error) { return git.LandStrategyLocal, nil }
	// Stamps in-process never read the machine's auto_approve.
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{Source: "default"} }
	loop.StopWindow = 0 // tests send stop and force back to back; window tests set their own
	// A command-less pane of a throwaway tmux server runs $SHELL; a login zsh hung up
	// mid-startup dumps core, so every server these tests start takes a minimal sh.
	os.Setenv("SHELL", "/bin/sh")
	// Every test runs on the sealed floor behind the failing-bd fence: none reaches the live
	// Bead Graph, and one that runs bd fails the binary with the leak verdict (ADR 0461).
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	guardDir, guardLog, restorePath := bdtest.FenceBd("root")
	restoreCore := bd.Use(bdtest.Floor())
	code := m.Run()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("root", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	if marker != "" && !markerBefore {
		if _, err := os.Stat(marker); err == nil {
			fmt.Fprintf(os.Stderr, "root: the suite left the Work log marker %s in the real checkout; a test reached worklogMarkUsed through the real git common dir\n", marker)
			code = 1
		}
	}
	os.RemoveAll(guardDir)
	os.Exit(code)
}

// spawnBin, set, makes this test binary spawn spawnBin detached, logging to
// spawnOut, as `loop start` does, then linger like the TUI pane it runs in.
const (
	spawnBin = "MUGICREW_TEST_SPAWN_BIN"
	spawnOut = "MUGICREW_TEST_SPAWN_OUT"
)

// A loop started from the TUI (o) while the TUI runs in a tmux pane survives that
// pane being killed (ADR 0065 §7, D10): the setsid spawn leaves the pane's
// session, so the pane's hangup never reaches it. Real tmux on a throwaway
// -f /dev/null server; skipped without tmux.
func TestDetachedLoopSurvivesKillPane(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc/<pid>/stat")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	dir := t.TempDir()
	sock, pidFile := filepath.Join(dir, "s.sock"), filepath.Join(dir, "loop.pid")
	loopBin := filepath.Join(dir, "loop")
	// The pid lands by rename, so a poll never reads a partial one.
	if err := os.WriteFile(loopBin, []byte("#!/bin/sh\necho $$ > "+pidFile+".tmp && mv "+pidFile+".tmp "+pidFile+"\nexec sleep 300\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tm := func(args ...string) {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null"}, args...)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, b)
		}
	}
	t.Cleanup(func() { exec.Command("tmux", "-S", sock, "kill-server").Run() })
	tm("new-session", "-d", "-s", "keep")
	tm("new-session", "-d", "-s", "tui", "env", spawnBin+"="+loopBin, spawnOut+"="+filepath.Join(dir, "loop.out"), os.Args[0])
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the loop never started")
		}
		b, _ := os.ReadFile(pidFile)
		fmt.Sscan(string(b), &pid)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	tm("kill-pane", "-t", "=tui:")
	// The pane's hangup has landed once its own process (the TUI stand-in) is gone.
	for deadline := time.Now().Add(10 * time.Second); exec.Command("tmux", "-S", sock, "has-session", "-t", "=tui").Run() == nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the TUI pane never died")
		}
	}
	time.Sleep(100 * time.Millisecond) // a loop the hangup reached dies with it
	// Not Kill(pid, 0), which a zombie passes: the loop's state must not be Z.
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err != nil || strings.Contains(string(b), ") Z ") {
		t.Fatalf("loop (pid %d) died with the TUI pane: %v", pid, err)
	}
}

// A throwaway tmux server takes /bin/sh as its default-shell, never the human's
// login shell, so killing it can't make that shell dump core. Real tmux; skipped
// without tmux.
func TestThrowawayTmuxServerDefaultsToBinSh(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	t.Cleanup(func() { exec.Command("tmux", "-S", sock, "kill-server").Run() })
	tm := func(args ...string) string {
		t.Helper()
		b, err := exec.Command("tmux", append([]string{"-S", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	tm("new-session", "-d", "-s", "x")
	if got := tm("show-options", "-gv", "default-shell"); got != "/bin/sh" {
		t.Fatalf("default-shell = %q; want /bin/sh", got)
	}
}

// stubBuild stamps this binary as built from source (sourceRoot: a scratch repo,
// whose common dir it returns) and swaps the mainline build resolver for one
// returning rev and bin (or err), recording each "source state" dir pair it was
// asked to build.
func stubBuild(t *testing.T, rev, bin string, err error) (source string, calls *[]string) {
	orig, origRoot := resolveBuild, sourceRoot
	t.Cleanup(func() { resolveBuild, sourceRoot = orig, origRoot })
	sourceRoot = t.TempDir()
	if out, err := exec.Command("git", "init", "-q", sourceRoot).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	source = filepath.Join(sourceRoot, ".git")
	calls = new([]string)
	resolveBuild = func(sourceDir, stateDir string) (string, string, error) {
		*calls = append(*calls, sourceDir+" "+stateDir)
		return rev, bin, err
	}
	return source, calls
}

// loop start refuses a held lock with the holder's state, unlogged, without
// building or spawning (FR8). Off, it builds main and execs the store path as
// `loop --detached --rev=<sha>` in its own session (Setsid), stdin /dev/null
// (nil), stdout+stderr on a freshly truncated loop.out; a spawn that fails is
// loop.failed. A failed build is returned verbatim, logs loop.failed and spawns
// nothing (FR6/FR7).
func TestRunLoopStart(t *testing.T) {
	common := t.TempDir()
	path := filepath.Join(t.TempDir(), "mugicrew-loop.lock") // in the Bead Graph, not the Workspace
	evs := eventlogtest.Capture(t)
	orig := spawnLoop
	t.Cleanup(func() { spawnLoop = orig })
	var spawned *exec.Cmd
	spawnLoop = func(cmd *exec.Cmd) error { spawned = cmd; return errors.New("no exec") }
	const sha, bin = "0123456789abcdef0123456789abcdef01234567", "/nix/store/x-mugicrew/bin/mugicrew"
	_, builds := stubBuild(t, sha, bin, nil)

	lk, err := looplock.Acquire(path, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := runLoopStart(path, common, false, io.Discard); err == nil || !strings.Contains(err.Error(), "loop is already on") {
		t.Fatalf("start while on = %v; want 'loop is already on'", err)
	}
	lk.Write(looplock.Status{State: looplock.Draining, RestartTo: "fedcba9876543210"})
	if err := runLoopStart(path, common, false, io.Discard); err == nil || !strings.Contains(err.Error(), "loop is draining") {
		t.Fatalf("start while restart-draining = %v; want 'loop is draining'", err)
	}
	lk.Close()
	if spawned != nil || len(*evs) != 0 || len(*builds) != 0 {
		t.Fatalf("refused start spawned %v, logged %v, built %v", spawned, eventlogtest.Names(*evs), *builds)
	}

	nixErr := errors.New("error: hash mismatch in fixed-output derivation")
	stubBuild(t, "", "", nixErr)
	if err := runLoopStart(path, common, false, io.Discard); err != nixErr {
		t.Fatalf("failed build = %v; want nix's error verbatim", err)
	}
	if got := eventlogtest.Names(*evs); spawned != nil || !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("failed build spawned %v, events %v; want no spawn, loop.failed", spawned, got)
	}
	*evs = nil
	source, builds := stubBuild(t, sha, bin, nil)

	out := filepath.Join(common, "mugicrew", "loop.out")
	os.WriteFile(out, []byte("last run's panic"), 0o644)
	if err := runLoopStart(path, common, false, io.Discard); err == nil {
		t.Fatal("failed spawn: want an error")
	}
	if !slices.Equal(*builds, []string{source + " " + common}) {
		t.Fatalf("built %v; want one build of %s into %s", *builds, source, common)
	}
	if want := []string{"loop", detachedArg, revArg + sha, sourceArg + source}; spawned == nil || spawned.Path != bin || !slices.Equal(spawned.Args[1:], want) {
		t.Fatalf("spawned %v; want %s %v", spawned, bin, want)
	}
	if spawned.SysProcAttr == nil || !spawned.SysProcAttr.Setsid || spawned.Stdin != nil {
		t.Fatalf("SysProcAttr %+v, stdin %v; want Setsid, stdin /dev/null", spawned.SysProcAttr, spawned.Stdin)
	}
	f, ok := spawned.Stdout.(*os.File)
	if !ok || spawned.Stderr != spawned.Stdout || f.Name() != out {
		t.Fatalf("stdout %v, stderr %v; want both on %s", spawned.Stdout, spawned.Stderr, out)
	}
	if b, _ := os.ReadFile(out); len(b) != 0 {
		t.Fatalf("loop.out = %q; want truncated", b)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("events = %v; want loop.failed", got)
	}
}

// loop start on a stop drain cancels it (ADR 0236): SIGUSR1 via cancelLoop, no
// build or spawn, no event, and "loop resumed (pid N)" once the lock leaves the
// drain. A lock gone off mid-wait, or a signal that finds no process, ends in an
// ordinary fresh start; a loop that never leaves the drain is an error naming
// the older-build cause.
func TestRunLoopStartCancelsStopDrain(t *testing.T) {
	common := t.TempDir()
	path := filepath.Join(t.TempDir(), "mugicrew-loop.lock")
	evs := eventlogtest.Capture(t)
	origSpawn, origCancel, origWait := spawnLoop, cancelLoop, forceWait
	t.Cleanup(func() { spawnLoop, cancelLoop, forceWait = origSpawn, origCancel, origWait })
	var spawned *exec.Cmd
	spawnLoop = func(cmd *exec.Cmd) error { spawned = cmd; return errors.New("no exec") }
	_, builds := stubBuild(t, "0123456789abcdef0123456789abcdef01234567", "/nix/store/x-mugicrew/bin/mugicrew", nil)
	lk, err := looplock.Acquire(path, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lk.Close() })
	drain := looplock.Status{State: looplock.Draining, Inflight: []string{"Build: a"}}

	t.Run("resumes", func(t *testing.T) {
		lk.Write(drain)
		var sent []int
		cancelLoop = func(pid int) error {
			sent = append(sent, pid)
			lk.Write(looplock.Status{State: looplock.On})
			return nil
		}
		var out strings.Builder
		if err := runLoopStart(path, common, true, &out); err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("loop resumed (pid %d)\n", os.Getpid()); out.String() != want || !slices.Equal(sent, []int{os.Getpid()}) {
			t.Fatalf("printed %q, signalled %v; want %q once", out.String(), sent, want)
		}
		if spawned != nil || len(*builds) != 0 || len(*evs) != 0 {
			t.Fatalf("cancel spawned %v, built %v, logged %v", spawned, *builds, eventlogtest.Names(*evs))
		}
	})
	t.Run("lock off mid-wait starts fresh", func(t *testing.T) {
		lk.Write(drain)
		cancelLoop = func(int) error { lk.Close(); return nil }
		runLoopStart(path, common, false, io.Discard)
		if spawned == nil || len(*builds) != 1 {
			t.Fatalf("spawned %v, built %v; want a fresh start", spawned, *builds)
		}
	})
	t.Run("ESRCH re-reads to a fresh start", func(t *testing.T) {
		lk.Close()
		lk, err = looplock.Acquire(path, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		lk.Write(drain)
		spawned, *builds = nil, nil
		cancelLoop = func(int) error { lk.Close(); return syscall.ESRCH }
		runLoopStart(path, common, false, io.Discard)
		if spawned == nil || len(*builds) != 1 {
			t.Fatalf("spawned %v, built %v; want a fresh start", spawned, *builds)
		}
	})
	t.Run("never leaves the drain", func(t *testing.T) {
		lk, err = looplock.Acquire(path, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		lk.Write(drain)
		spawned, *builds = nil, nil
		cancelLoop = func(int) error { return nil }
		forceWait = 50 * time.Millisecond
		err := runLoopStart(path, common, false, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "did not leave its drain") || spawned != nil || len(*builds) != 0 {
			t.Fatalf("err %v, spawned %v, built %v; want the older-build error and no start", err, spawned, *builds)
		}
	})
}

// Bare loop is the foreground launcher (ADR 0060 §1): a held lock refuses,
// unlogged, without building or exec'ing; a failed build is returned verbatim,
// logs loop.failed and execs nothing; off, it execs the store path in place as
// `loop --rev=<sha>` with this process's env.
func TestRunLoopForeground(t *testing.T) {
	common := t.TempDir()
	path := filepath.Join(t.TempDir(), "mugicrew-loop.lock") // in the Bead Graph, not the Workspace
	evs := eventlogtest.Capture(t)
	orig := execLoop
	t.Cleanup(func() { execLoop = orig })
	var execd []string
	execLoop = func(bin string, argv, env []string) error {
		execd = append([]string{bin}, argv...)
		if !slices.Equal(env, os.Environ()) {
			t.Errorf("exec env differs from ours")
		}
		return errors.New("no exec")
	}
	const sha, bin = "0123456789abcdef0123456789abcdef01234567", "/nix/store/x-mugicrew/bin/mugicrew"
	_, builds := stubBuild(t, sha, bin, nil)

	lk, err := looplock.Acquire(path, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := runLoopForeground(path, common, false); err == nil || !strings.Contains(err.Error(), "loop is already on") {
		t.Fatalf("loop while on = %v; want 'loop is already on'", err)
	}
	lk.Close()
	if execd != nil || len(*evs) != 0 || len(*builds) != 0 {
		t.Fatalf("refused loop exec'd %v, logged %v, built %v", execd, eventlogtest.Names(*evs), *builds)
	}

	bad := errors.New("land_strategy unusable")
	defer func(f func() (string, error)) { git.LandStrategyName = f }(git.LandStrategyName)
	git.LandStrategyName = func() (string, error) { return "", bad }
	if err := runLoopForeground(path, common, false); !errors.Is(err, bad) {
		t.Fatalf("foreground loop with a failing preflight = %v; want %v", err, bad)
	}
	if execd != nil || len(*builds) != 0 {
		t.Fatalf("failed preflight exec'd %v, built %v", execd, *builds)
	}
	*evs = nil
	git.LandStrategyName = func() (string, error) { return git.LandStrategyLocal, nil }

	nixErr := errors.New("error: hash mismatch in fixed-output derivation")
	stubBuild(t, "", "", nixErr)
	if err := runLoopForeground(path, common, false); err != nixErr {
		t.Fatalf("failed build = %v; want nix's error verbatim", err)
	}
	if got := eventlogtest.Names(*evs); execd != nil || !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("failed build exec'd %v, events %v; want no exec, loop.failed", execd, got)
	}
	*evs = nil
	source, builds := stubBuild(t, sha, bin, nil)

	if err := runLoopForeground(path, common, false); err == nil {
		t.Fatal("failed exec: want an error")
	}
	if !slices.Equal(*builds, []string{source + " " + common}) {
		t.Fatalf("built %v; want one build of %s into %s", *builds, source, common)
	}
	if want := []string{bin, bin, "loop", revArg + sha, sourceArg + source}; !slices.Equal(execd, want) {
		t.Fatalf("exec'd %v; want %v", execd, want)
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("events = %v; want loop.failed", got)
	}
}

// A limited loop's status is its hold (ADR 0295 §3): the limit section names the
// local reset time and where the reset came from; --json is the Status as is.
func TestRunLoopStatusLimited(t *testing.T) {
	pid := os.Getpid()
	oLocal := time.Local
	t.Cleanup(func() { time.Local = oLocal })
	time.Local = time.UTC
	path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
	lk, err := looplock.Acquire(path, "0123456789abcdef", "/nix/store/x/bin/mugicrew", "")
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Close()
	now := time.Now()
	reset := time.Date(now.Year(), now.Month(), now.Day(), 15, 44, 0, 0, time.UTC)
	for _, c := range []struct{ source, line string }{
		{"message", "reset time from: message"},
		{"usage", "reset time from: usage"},
		{"fallback", "reset time from: fallback (1h, no reset time found)"},
	} {
		lk.Write(looplock.Status{State: looplock.Limited, Rev: "0123456789abcdef", Inflight: []string{"Build: a", "Build: b"}, ResetsAt: reset, LimitSource: c.source})
		var out, j strings.Builder
		runLoopStatus(path, &out)
		runLoopStatusJSON(path, &j)
		if want := fmt.Sprintf("state: limited\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 2\n\nheld by usage limit until: 15:44\n%s\n", pid, c.line); out.String() != want {
			t.Errorf("%s status = %q; want %q", c.source, out.String(), want)
		}
		if want := fmt.Sprintf(`{"state":"limited","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew","inflight":["Build: a","Build: b"],"resets_at":%q,"limit_source":%q}`+"\n", pid, reset.Format(time.RFC3339), c.source); j.String() != want {
			t.Errorf("%s --json = %q; want %q", c.source, j.String(), want)
		}
	}
}

// loop status has three shapes (ADR 0295), text and --json: an installed loop
// names its executable and no rev; a pinned unwatched loop names main's short rev
// and its store path, and shows stale and restarting when asked; a watched loop adds a section naming the
// source repo and its mainline, and alone shows the watching line; stale and restarting show on any from-source loop.
func TestRunLoopStatusShapes(t *testing.T) {
	pid := os.Getpid()
	status := func(path string) (text, js string) {
		var out, j strings.Builder
		runLoopStatus(path, &out)
		runLoopStatusJSON(path, &j)
		return out.String(), j.String()
	}
	held := func(rev, storePath, source string) (string, *looplock.Lock) {
		path := filepath.Join(t.TempDir(), "mugicrew", "loop.lock")
		lk, err := looplock.Acquire(path, rev, storePath, source)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lk.Close() })
		return path, lk
	}

	path, _ := held("", "/usr/local/bin/mugicrew", "")
	text, js := status(path)
	if want := fmt.Sprintf("state: on\npid: %d\n\nstore: /usr/local/bin/mugicrew\n\nin flight: 0\n", pid); text != want {
		t.Errorf("installed status = %q; want %q", text, want)
	}
	if want := fmt.Sprintf(`{"state":"on","pid":%d,"store_path":"/usr/local/bin/mugicrew"}`+"\n", pid); js != want {
		t.Errorf("installed --json = %q; want %q", js, want)
	}

	path, lk := held("0123456789abcdef", "/nix/store/x/bin/mugicrew", "")
	text, js = status(path)
	if want := fmt.Sprintf("state: on\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n", pid); text != want {
		t.Errorf("pinned status = %q; want %q", text, want)
	}
	if want := fmt.Sprintf(`{"state":"on","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew"}`+"\n", pid); js != want {
		t.Errorf("pinned --json = %q; want %q", js, want)
	}
	lk.Write(looplock.Status{State: looplock.Draining, Rev: "0123456789abcdef", Inflight: []string{"Build: a", "Build: b"}})
	if text, _ = status(path); text != fmt.Sprintf("state: draining\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 2\n", pid) {
		t.Errorf("pinned drain status = %q", text)
	}
	lk.Write(looplock.Status{State: looplock.On, Rev: "0123456789abcdef", FailedRev: "fedcba9876543210"})
	if text, _ = status(path); text != fmt.Sprintf("state: on (stale)\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n\nstale: build of main fedcba9 failed (see build.failed in events)\n", pid) {
		t.Errorf("unwatched pinned failed status = %q; want stale line, no watching line", text)
	}
	lk.Write(looplock.Status{State: looplock.Draining, Rev: "0123456789abcdef", RestartTo: "fedcba9876543210", Inflight: []string{"Build: a"}})
	if text, _ = status(path); text != fmt.Sprintf("state: draining\nrestarting onto: main fedcba9\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 1\n", pid) {
		t.Errorf("unwatched restart drain status = %q", text)
	}
	lk.Write(looplock.Status{State: looplock.Limited, Rev: "0123456789abcdef", FailedRev: "fedcba9876543210", LimitSource: "usage", ResetsAt: time.Date(2030, 1, 1, 15, 44, 0, 0, time.Local)})
	if text, _ = status(path); text != fmt.Sprintf("state: limited (stale)\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n\nheld by usage limit until: Jan 1 15:44\nreset time from: usage\n\nstale: build of main fedcba9 failed (see build.failed in events)\n", pid) {
		t.Errorf("limited failed status = %q", text)
	}

	src := filepath.Join(t.TempDir(), "oe")
	if out, err := exec.Command("git", "init", "-q", src).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if out, err := exec.Command("git", "-C", src, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk").CombinedOutput(); err != nil {
		t.Fatalf("set origin/HEAD: %v: %s", err, out)
	}
	source := filepath.Join(src, ".git")
	watching := fmt.Sprintf("\nwatching: %s trunk\n", src)
	path, lk = held("0123456789abcdef", "/nix/store/x/bin/mugicrew", source)
	text, js = status(path)
	if want := fmt.Sprintf("state: on\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n", pid) + watching; text != want {
		t.Errorf("watched status = %q; want %q", text, want)
	}
	if want := fmt.Sprintf(`{"state":"on","pid":%d,"rev":"0123456789abcdef","store_path":"/nix/store/x/bin/mugicrew","watch":true,"source":%q}`+"\n", pid, source); js != want {
		t.Errorf("watched --json = %q; want %q", js, want)
	}
	lk.Write(looplock.Status{State: looplock.On, Rev: "0123456789abcdef", FailedRev: "fedcba9876543210"})
	if text, _ = status(path); text != fmt.Sprintf("state: on (stale)\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n\nstale: build of main fedcba9 failed (see build.failed in events)\n", pid)+watching {
		t.Errorf("stale status = %q; want %q", text, fmt.Sprintf("state: on (stale)\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 0\n\nstale: build of main fedcba9 failed (see build.failed in events)\n", pid)+watching)
	}
	lk.Write(looplock.Status{State: looplock.Draining, Rev: "0123456789abcdef", RestartTo: "fedcba9876543210", Inflight: []string{"Build: a", "Build: b"}})
	if text, _ = status(path); text != fmt.Sprintf("state: draining\nrestarting onto: main fedcba9\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 2\n", pid)+watching {
		t.Errorf("restart drain status = %q; want %q", text, fmt.Sprintf("state: draining\nrestarting onto: main fedcba9\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 2\n", pid)+watching)
	}
	lk.Write(looplock.Status{State: looplock.Draining, Rev: "0123456789abcdef", Inflight: []string{"Build: a"}}) // a stop converted it
	if text, _ = status(path); text != fmt.Sprintf("state: draining\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 1\n", pid)+watching {
		t.Errorf("converted drain status = %q; want %q", text, fmt.Sprintf("state: draining\npid: %d\n\nmain: 0123456\nstore: /nix/store/x/bin/mugicrew\n\nin flight: 1\n", pid)+watching)
	}
}

// An installed (unstamped) binary is a fixed tool (ADR 0090 §2): loop start builds
// nothing and spawns itself as `loop --detached`, with no rev or source; bare loop
// builds and execs nothing but runs the loop in place (here failing to resolve a
// Workspace, outside any repo).
func TestLoopUnstampedRunsAsItself(t *testing.T) {
	_, builds := stubBuild(t, "r", "/nix/store/x-mugicrew/bin/mugicrew", nil) // records any build
	sourceRoot = ""                                                           // then unstamp
	origSpawn, origExec := spawnLoop, execLoop
	t.Cleanup(func() { spawnLoop, execLoop = origSpawn, origExec })
	var spawned *exec.Cmd
	spawnLoop = func(cmd *exec.Cmd) error { spawned = cmd; return errors.New("no exec") }
	execLoop = func(string, []string, []string) error { t.Fatal("exec'd an unstamped loop"); return nil }
	eventlogtest.Capture(t)
	path, common := filepath.Join(t.TempDir(), "loop.lock"), t.TempDir()

	runLoopStart(path, common, false, io.Discard)
	self, _ := os.Executable()
	if spawned == nil || spawned.Path != self || !slices.Equal(spawned.Args[1:], []string{"loop", detachedArg}) {
		t.Fatalf("spawned %v; want %s loop %s", spawned, self, detachedArg)
	}
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if err := runLoopForeground(path, common, false); err == nil {
		t.Fatal("in-place loop outside a repo: want its resolve error")
	}
	if len(*builds) != 0 {
		t.Fatalf("unstamped loop built %v", *builds)
	}
}

// The hidden markers round-trip (ADR 0090 §3): what a launcher or restart execs
// parses back to the same markers, --source and --watch included.
func TestLoopMarkersRoundTrip(t *testing.T) {
	for _, m := range []loopMarkers{
		{detached: true, lockFd: -1},
		{rev: "abc", source: "/src/.git", lockFd: -1},
		{detached: true, rev: "abc", source: "/src/.git", lockFd: 3},
		{lockFd: 3},                 // an installed loop's restart
		{detached: true, lockFd: 3}, // and its detached one
		{rev: "abc", lockFd: 0},     // a pre-ADR-0090 image's restart: no --source
		{rev: "abc", source: "/src/.git", watch: true, lockFd: -1},
		{detached: true, rev: "abc", source: "/src/.git", watch: true, lockFd: 3},
	} {
		if got, ok := parseLoopMarkers(m.args()[1:]); !ok || got != m {
			t.Errorf("parse(%v) = %+v, %v; want %+v", m.args(), got, ok, m)
		}
	}
}

func TestLoopMarkersRejectMalformedInstalledForm(t *testing.T) {
	for _, argv := range [][]string{{lockFdArg}, {lockFdArg + "x"}, {lockFdArg + "-1"}, {lockFdArg + "3", watchArg}, {lockFdArg + "3", lockFdArg + "4"}} {
		if m, ok := parseLoopMarkers(argv); ok {
			t.Errorf("parse(%v) = %+v; want not markers", argv, m)
		}
	}
}

// --watch needs the source stamp (Spec FR19): unstamped, loop --watch,
// loop start --watch and the TUI's --watch all fail at parse time, before any
// lock is taken or build runs.
func TestWatchWithoutStampErrorsBeforeLock(t *testing.T) {
	_, builds := stubBuild(t, "r", "/nix/store/x-mugicrew/bin/mugicrew", nil)
	sourceRoot = ""
	graph := t.TempDir()
	t.Setenv("BEADS_DIR", graph)
	for _, argv := range [][]string{{watchArg}, {"start", watchArg}} {
		if err := runLoopVerb(argv); err == nil || !strings.Contains(err.Error(), "--watch") {
			t.Errorf("loop %v unstamped = %v; want the --watch refusal", argv, err)
		}
	}
	if _, _, err := cutWatch([]string{watchArg}); err == nil {
		t.Error("mugicrew --watch unstamped: want the --watch refusal")
	}
	if ents, _ := os.ReadDir(graph); len(ents) != 0 || len(*builds) != 0 {
		t.Fatalf("refused --watch left %v in the graph, built %v", ents, *builds)
	}
}

// A stamped loop start --watch spawns its build watched: --watch rides the
// markers after --source (ADR 0090 §4).
func TestLoopStartWatchSpawnsWatched(t *testing.T) {
	orig := spawnLoop
	t.Cleanup(func() { spawnLoop = orig })
	var spawned *exec.Cmd
	spawnLoop = func(cmd *exec.Cmd) error { spawned = cmd; return errors.New("no exec") }
	const sha, bin = "0123456789abcdef0123456789abcdef01234567", "/nix/store/x-mugicrew/bin/mugicrew"
	source, _ := stubBuild(t, sha, bin, nil)
	t.Chdir(filepath.Dir(source)) // the Workspace: a scratch repo, so loop.out lands there
	eventlogtest.Capture(t)
	t.Setenv("BEADS_DIR", t.TempDir())
	runLoopVerb([]string{"start", watchArg})
	if want := []string{"loop", detachedArg, revArg + sha, sourceArg + source, watchArg}; spawned == nil || !slices.Equal(spawned.Args[1:], want) {
		t.Fatalf("spawned %v; want %v", spawned, want)
	}
}

// Anything but the four verbs (and the hidden markers) is a usage error, before
// any lock is touched, and the usage lists no marker (ADR 0060 §3). Marker forms
// route straight to the loop with no build: outside a repo they fail resolving
// the lock, not with usage.
func TestRunLoopVerbUsage(t *testing.T) {
	_, builds := stubBuild(t, "", "", errors.New("built"))
	for _, argv := range [][]string{{"bogus"}, {"start", "now"}, {"stop", "--force", "x"}, {"--force"}, {"status", "stop"}, {""}, {"stop --force"}, {"status", watchArg}, {watchArg, "start"}, {"stop", watchArg},
		{"--rev="}, {revArg + "abc", detachedArg}, {detachedArg, revArg + "abc", "x"}, {detachedArg, detachedArg}, {sourceArg + "/s"},
		{revArg + "abc", sourceArg}, {revArg + "abc", lockFdArg + "3", sourceArg + "/s"}, {detachedArg, sourceArg + "/s", revArg + "abc"},
		{lockFdArg + "x"}, {lockFdArg + "-1"}, {lockFdArg + "3", "x"}, {revArg + "abc", lockFdArg}, {revArg + "abc", lockFdArg + "x"}, {revArg + "abc", lockFdArg + "-1"}, {lockFdArg + "3", revArg + "abc"}} {
		err := runLoopVerb(argv)
		if err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("loop %v = %v; want usage", argv, err)
		} else if strings.Contains(err.Error(), detachedArg) || strings.Contains(err.Error(), revArg) || strings.Contains(err.Error(), sourceArg) || strings.Contains(err.Error(), lockFdArg) {
			t.Errorf("usage %q lists a marker", err)
		}
	}
	for _, doc := range []string{"pinned", "clone", "warm", "cold", watchArg, "-C <scratch Workspace>"} { // ADR 0060 §2, D9; ADR 0090 §8
		if !strings.Contains(loopUsage, doc) {
			t.Errorf("usage %q never mentions %s", loopUsage, doc)
		}
	}
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	eventlogtest.Capture(t)
	for _, argv := range [][]string{{revArg + "abc"}, {detachedArg, revArg + "abc"}, {detachedArg, revArg + "abc", lockFdArg + "3"},
		{detachedArg}, {revArg + "abc", sourceArg + "/s"}, {detachedArg, revArg + "abc", sourceArg + "/s", lockFdArg + "3"},
		{lockFdArg + "3"}, {detachedArg, lockFdArg + "3"}} { // an installed restart's rev-less argv
		if err := runLoopVerb(argv); err == nil || strings.HasPrefix(err.Error(), "usage:") || err.Error() == "built" {
			t.Errorf("loop %v = %v; want routed to the loop, failing on the lock", argv, err)
		}
	}
	if len(*builds) != 0 {
		t.Fatalf("marker forms built %v", *builds)
	}
}

// A start that can't open the lock leaves a trace (FR31): loop.failed, no spawn.
func TestRunLoopStartLockUnreadable(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	evs := eventlogtest.Capture(t)
	orig := spawnLoop
	t.Cleanup(func() { spawnLoop = orig })
	spawnLoop = func(*exec.Cmd) error { t.Fatal("spawned despite an unreadable lock"); return nil }
	if err := runLoopStart(filepath.Join(notDir, "loop.lock"), t.TempDir(), false, io.Discard); err == nil {
		t.Fatal("unreadable lock: want an error")
	}
	if got := eventlogtest.Names(*evs); !slices.Equal(got, []string{"loop.failed"}) {
		t.Fatalf("events = %v; want loop.failed", got)
	}
}

// End to end: loop start returns once a real detached child (this test binary,
// stubbed in as main's pinned build, re-exec'd as mugicrew) holds the lock; status
// reads on with the child's pid and build, the child's PATH leads with its own
// dir, and it logs loop.started detached=true; a second start is refused; loop
// stop drains it to off, leaving its stderr in loop.out.
func TestLoopStartDetachedEndToEnd(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(repo)
	fakeBd(t, "", "") // every bd call fails: the child loop only logs tick failures
	pathLog := filepath.Join(t.TempDir(), "path.log")
	t.Setenv("FAKE_BD_PATH", pathLog) // the child's bd records the PATH it inherited
	self, _ := os.Executable()
	stubBuild(t, "fedcba9876543210fedcba9876543210fedcba98", self, nil) // the "store path" is this test binary
	t.Setenv("MUGICREW_TEST_MAIN", "1")
	t.Setenv("MUGICREW_POLL_INTERVAL", "bogus") // the child's stderr warning must land in loop.out
	t.Setenv("BEADS_DIR", t.TempDir())          // as requireGraph exports it; the child inherits it
	path, common, err := resolveLoop()
	if err != nil {
		t.Fatal(err)
	}

	var started strings.Builder
	if err := runLoopStart(path, common, false, &started); err != nil {
		t.Fatal(err)
	}
	st, _ := looplock.Read(path)
	if st.State != looplock.On || st.Pid == 0 || st.Pid == os.Getpid() {
		t.Fatalf("after start: %+v; want on with the child's pid", st)
	}
	child := st.Pid
	t.Cleanup(func() { // a failed test must not strand the child; a passed one reaped it (its pid may be reused)
		if t.Failed() {
			syscall.Kill(child, syscall.SIGKILL)
		}
	})
	if want := fmt.Sprintf("loop started (pid %d)\n", st.Pid); started.String() != want {
		t.Fatalf("start printed %q; want %q", started.String(), want)
	}
	var status strings.Builder
	runLoopStatus(path, &status)
	if want := fmt.Sprintf("state: on\npid: %d\n\nmain: fedcba9\nstore: %s\n\nin flight: 0\n", child, self); status.String() != want {
		t.Fatalf("status = %q; want %q", status.String(), want)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pathLog)
		if first, _, _ := strings.Cut(string(b), string(os.PathListSeparator)); len(b) > 0 {
			if first != filepath.Dir(self) {
				t.Fatalf("child PATH starts %q; want the pinned build's dir %q", first, filepath.Dir(self))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child loop never ran bd")
		}
	}
	if err := runLoopStart(path, common, false, io.Discard); err == nil || !strings.Contains(err.Error(), "loop is already on") {
		t.Fatalf("second start = %v; want 'loop is already on'", err)
	}
	if err := runLoopStop(path, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); st.State != looplock.Off; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("loop never stopped: %+v", st)
		}
		st, _ = looplock.Read(path)
	}
	dir := filepath.Join(common, "mugicrew") // the Workspace's state, not the lock's dir
	if out, _ := os.ReadFile(filepath.Join(dir, "loop.out")); !strings.Contains(string(out), "ignoring invalid MUGICREW_POLL_INTERVAL") {
		t.Fatalf("loop.out = %q; want the child's stderr", out)
	}
	evs, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	if !strings.Contains(string(evs), `"msg":"loop.started"`) || !strings.Contains(string(evs), `"detached":true`) {
		t.Fatalf("events.jsonl = %s; want loop.started detached=true", evs)
	}
}

// An unstamped loop's children inherit a PATH leading with the binary's own dir
// (Spec FR11, FR15): loop start spawns this test binary, re-exec'd as an unstamped
// mugicrew, through main(); the bd it runs records the PATH it inherited.
func TestUnstampedLoopChildPathLeadsWithSelf(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(repo)
	fakeBd(t, "", "") // PATH now leads with the stub dir, not the binary's
	pathLog := filepath.Join(t.TempDir(), "path.log")
	t.Setenv("FAKE_BD_PATH", pathLog)
	t.Setenv("MUGICREW_TEST_MAIN", "1")
	t.Setenv("BEADS_DIR", t.TempDir())
	origRoot := sourceRoot
	sourceRoot = "" // unstamped: loop start spawns os.Executable()
	t.Cleanup(func() { sourceRoot = origRoot })
	path, common, err := resolveLoop()
	if err != nil {
		t.Fatal(err)
	}
	if err := runLoopStart(path, common, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	st, _ := looplock.Read(path)
	t.Cleanup(func() { syscall.Kill(st.Pid, syscall.SIGKILL) })
	self, _ := os.Executable()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pathLog)
		if first, _, _ := strings.Cut(string(b), string(os.PathListSeparator)); len(b) > 0 {
			if first != filepath.Dir(self) {
				t.Fatalf("child PATH starts %q; want the binary's dir %q", first, filepath.Dir(self))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the child loop never ran bd")
		}
	}
	if err := runLoopStop(path, true, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// fakeNix puts a stub `nix` first on PATH standing in for main@rev's
// packages.mugicrew (ADR 0064 §4): its outPath is <store>/<blob of src at rev>, so a
// commit leaving src alone (docs) keeps the outPath, and `build --out-link L`
// copies bin (this test binary) into that store dir's bin/mugicrew, points L at
// it and prints it. It parses looplock's flakeRef shape. Every argv is appended to
// the returned log.
func fakeNix(t *testing.T, bin string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "nix.log")
	script := `#!/bin/sh
echo "$*" >> "$FAKE_NIX_LOG"
verb=$1; shift
ref=
link=
while [ $# -gt 0 ]; do
	case "$1" in
	--out-link) link=$2; shift ;;
	git+file://*) ref=$1 ;;
	esac
	shift
done
common=${ref#git+file://}; common=${common%%\?*}
rev=${ref##*rev=}; rev=${rev%%#*}
blob=$(git --git-dir "$common" rev-parse "$rev:src") || exit 1
out=$FAKE_NIX_STORE/$blob-mugicrew
case "$verb" in
eval) printf '%s' "$out" ;;
build)
	[ -x "$out/bin/mugicrew" ] || { mkdir -p "$out/bin" && cp "$FAKE_NIX_BIN" "$out/bin/mugicrew"; } || exit 1
	ln -sfn "$out" "$link" && echo "$out" ;;
*) echo "fake nix: unknown $verb" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "nix"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_NIX_LOG", logPath)
	t.Setenv("FAKE_NIX_STORE", t.TempDir())
	t.Setenv("FAKE_NIX_BIN", bin)
	return logPath
}

// A restart hands the new build a PATH without the old image's own bin dir:
// only a leading entry equal to the dir goes; the rest of PATH, in order,
// and every other env var stay; prepend-then-strip N times returns the original PATH.
func TestStripPathHead(t *testing.T) {
	sep := string(os.PathListSeparator)
	self := "/nix/store/aaa-mugicrew/bin"
	cases := []struct {
		name string
		env  []string
		want []string
	}{
		{"leads", []string{"HOME=/h", "PATH=" + self + sep + "/usr/bin" + sep + "/bin", "X=1"},
			[]string{"HOME=/h", "PATH=/usr/bin" + sep + "/bin", "X=1"}},
		{"later", []string{"PATH=/usr/bin" + sep + self + sep + "/bin"},
			[]string{"PATH=/usr/bin" + sep + self + sep + "/bin"}},
		{"absent", []string{"PATH=/usr/bin" + sep + "/bin", "Y=" + self},
			[]string{"PATH=/usr/bin" + sep + "/bin", "Y=" + self}},
		{"prefix only", []string{"PATH=" + self + "x" + sep + "/bin"},
			[]string{"PATH=" + self + "x" + sep + "/bin"}},
		{"sole entry", []string{"PATH=" + self}, []string{"PATH="}},
		{"no PATH", []string{"HOME=/h"}, []string{"HOME=/h"}},
	}
	for _, c := range cases {
		if got := stripPathHead(c.env, self); !slices.Equal(got, c.want) {
			t.Errorf("%s: stripPathHead = %q, want %q", c.name, got, c.want)
		}
	}

	orig := "/usr/bin" + sep + "/bin"
	env := []string{"PATH=" + orig}
	for i := range 7 {
		dir := fmt.Sprintf("/nix/store/%d-mugicrew/bin", i)
		env = []string{"PATH=" + dir + sep + strings.TrimPrefix(env[0], "PATH=")} // leadPathWithSelf's prepend
		env = stripPathHead(env, dir)                                             // execRestart's strip
	}
	if env[0] != "PATH="+orig {
		t.Errorf("after 7 restarts PATH = %q, want %q", env[0], "PATH="+orig)
	}
}

// An unstamped binary leads PATH with its own dir so bare `mugicrew` in a
// crewmate resolves to it (Spec FR11–15); a stamped one leaves PATH alone, and a
// PATH already leading with the dir isn't doubled. stripPathHead undoes the prefix.
func TestLeadPathWithSelf(t *testing.T) {
	sep := string(os.PathListSeparator)
	exe, _ := os.Executable()
	self := filepath.Dir(exe)
	orig := "/usr/bin" + sep + "/bin"
	origRoot := sourceRoot
	t.Cleanup(func() { sourceRoot = origRoot })
	for _, c := range []struct{ name, root, path, want string }{
		{"unstamped prepends", "", orig, self + sep + orig},
		{"stamped leaves", "/src", orig, orig},
		{"already leading", "", self + sep + orig, self + sep + orig},
		{"later entry still prepends", "", "/usr/bin" + sep + self, self + sep + "/usr/bin" + sep + self},
	} {
		sourceRoot = c.root
		t.Setenv("PATH", c.path)
		leadPathWithSelf()
		if got := os.Getenv("PATH"); got != c.want {
			t.Errorf("%s: PATH = %q, want %q", c.name, got, c.want)
		}
	}
	sourceRoot = ""
	t.Setenv("PATH", orig)
	leadPathWithSelf()
	leadPathWithSelf() // idempotent
	if got := stripPathHead(os.Environ(), self); !slices.Contains(got, "PATH="+orig) {
		t.Errorf("strip after prefix: PATH not restored to %q", orig)
	}
}

// End to end, a restart (ADR 0064 §4): a detached watched pinned
// loop, self-hosted (Spec FR44), launched from a linked worktree through the real build path (a fake nix) notices a commit to main
// that changes the outPath, builds it, drains and execs onto it in place:
// build.started → build.done → loop.restarting → loop.started restarted=true, all
// on the one pid, and the lock reads on with the new rev and store path, still
// watched: --watch rode the restart's argv (ADR 0090 §4). A
// following docs commit (outPath unchanged) only rewrites rev: no build.
func TestLoopRestartDetachedEndToEnd(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(file, body string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", file)
		git("commit", "-qm", file)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	first := commit("src", "v1")
	wt := filepath.Join(t.TempDir(), "wt")
	git("worktree", "add", "-q", "-b", "side", wt) // started from a linked worktree: the lock and builds use the common dir
	t.Chdir(wt)
	fakeBd(t, "", "") // every bd call fails: the loop only logs tick failures
	self, _ := os.Executable()
	nixLog := fakeNix(t, self)
	origRoot := sourceRoot
	t.Cleanup(func() { sourceRoot = origRoot })
	sourceRoot = repo // a dev binary of this repo: source and Workspace are one (self-hosting)
	t.Setenv("MUGICREW_TEST_MAIN", "1")
	t.Setenv("MUGICREW_POLL_INTERVAL", "50ms")
	t.Setenv("BEADS_DIR", t.TempDir()) // as requireGraph exports it; the child inherits it
	path, common, err := resolveLoop()
	if err != nil {
		t.Fatal(err)
	}
	waitLock := func(what string, ok func(looplock.Status) bool) looplock.Status {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			st, _ := looplock.Read(path)
			if ok(st) {
				return st
			}
			if time.Now().After(deadline) {
				t.Fatalf("lock never %s: %+v", what, st)
			}
		}
	}

	if err := runLoopStart(path, common, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	st, _ := looplock.Read(path)
	child, oldBin := st.Pid, st.StorePath
	if st.State != looplock.On || child == 0 || child == os.Getpid() || st.Rev != first || !strings.HasSuffix(oldBin, "-mugicrew/bin/mugicrew") {
		t.Fatalf("after start: %+v; want on with the child's pid, rev %s, a fake store bin", st, first)
	}
	t.Cleanup(func() { // a failed test must not strand the child; a passed one reaped it
		if t.Failed() {
			syscall.Kill(child, syscall.SIGKILL)
		}
	})

	second := commit("src", "v2")
	st = waitLock("restarted onto "+second, func(s looplock.Status) bool { return s.Rev == second })
	if st.State != looplock.On || st.Pid != child || st.StorePath == oldBin || !strings.HasSuffix(st.StorePath, "-mugicrew/bin/mugicrew") || st.RestartTo != "" || st.FailedRev != "" || !st.Watch {
		t.Fatalf("after restart: %+v; want on, watched, pid %d, a new store bin (was %s), no restart_to/failed_rev", st, child, oldBin)
	}
	newBin := st.StorePath
	dir := filepath.Join(common, "mugicrew") // the Workspace's state, not the lock's dir
	if link, _ := os.Readlink(filepath.Join(dir, "loop-build")); link != filepath.Dir(filepath.Dir(newBin)) {
		t.Fatalf("loop-build -> %q; want the new store dir of %s", link, newBin)
	}

	docs := commit("README", "docs")
	st = waitLock("rewritten to "+docs, func(s looplock.Status) bool { return s.Rev == docs })
	if st.State != looplock.On || st.Pid != child || st.StorePath != newBin {
		t.Fatalf("after docs commit: %+v; want on, pid %d, still %s", st, child, newBin)
	}
	if err := runLoopStop(path, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	waitLock("off", func(s looplock.Status) bool { return s.State == looplock.Off })

	if b, _ := os.ReadFile(nixLog); strings.Count("\n"+string(b), "\nbuild ") != 2 { // the launch, the restart
		t.Fatalf("nix calls:\n%s\nwant two builds (launch, restart), none for the docs commit", b)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	var seq []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var ev struct {
			Msg       string `json:"msg"`
			Pid       int    `json:"pid"`
			Rev       string `json:"rev"`
			Restarted bool   `json:"restarted"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Pid != child {
			continue
		}
		switch ev.Msg {
		case "build.started", "build.done", "build.failed", "loop.restarting", "loop.started", "loop.stopped":
			seq = append(seq, fmt.Sprintf("%s %s %v", ev.Msg, ev.Rev, ev.Restarted))
		}
	}
	want := []string{"loop.started  false", "build.started " + second + " false", "build.done " + second + " false",
		"loop.restarting " + second + " false", "loop.started  true", "loop.stopped  false"}
	if !slices.Equal(seq, want) {
		t.Fatalf("pid %d events:\n%s\nwant:\n%s", child, strings.Join(seq, "\n"), strings.Join(want, "\n"))
	}
}

// `mugicrew abort` takes exactly one bead id (a usage error otherwise, before
// anything runs), runs the shared abort by cli, prints the pids it signalled or
// "no live process; paused only", and fails on a refusal (ADR 0083).
func TestRunAbort(t *testing.T) {
	orig := abortEffort
	t.Cleanup(func() { abortEffort = orig })
	var called []string
	abortEffort = func(id, by string) ([]int, bool, error) {
		called = append(called, id+" "+by)
		switch id {
		case "ws-live":
			return []int{41, 42}, false, nil
		case "ws-held":
			return nil, true, nil
		case "ws-open":
			return nil, false, errors.New("ws-open: nothing in flight")
		}
		return nil, false, nil
	}
	for _, argv := range [][]string{nil, {"mc-a", "mc-b"}} {
		if err := runAbort(argv, io.Discard); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runAbort(%q) = %v, want a usage error", argv, err)
		}
	}
	if len(called) != 0 {
		t.Fatalf("a usage error must abort nothing, got %v", called)
	}
	for id, want := range map[string]string{"ws-live": "signalled 41 42\n", "ws-dead": "no live process; paused only\n", "ws-held": "dispatcher holds it with no child; paused, it stops or finishes at its next step\n"} {
		var out bytes.Buffer
		if err := runAbort([]string{id}, &out); err != nil || out.String() != want {
			t.Errorf("abort %s = %q, %v, want %q", id, out.String(), err, want)
		}
	}
	if err := runAbort([]string{"ws-open"}, io.Discard); err == nil {
		t.Error("a refusal must exit non-zero")
	}
	if !slices.Contains(called, "ws-live cli") {
		t.Errorf("abort must run by cli, got %v", called)
	}
}

// `mugicrew chart append|drop <chart> <section> <line>` (Spec D9) maps
// its sub-verb onto one locked Chart-body edit; anything else is a usage error
// that edits nothing.
func TestRunChart(t *testing.T) {
	gittest.InScratchRepo(t)
	body := "# Chart\n\n## Decisions-so-far\n\n- old\n\n## Not-yet-specified\n\n- fog\n"
	f := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open", Description: body})
	for _, argv := range [][]string{nil, {"append", "mc-c", "Notes"}, {"move", "mc-c", "Notes", "- x"}, {"drop", "mc-c", "Notes", "- x", "extra"}} {
		if err := runChart(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runChart(%q) = %v, want a usage error", argv, err)
		}
	}
	if got := f.Bead("mc-c").Description; got != body {
		t.Fatalf("a usage error must edit nothing, got %q", got)
	}
	if err := runChart([]string{"append", "mc-c", "Decisions-so-far", "- mc-c.1: yes"}); err != nil {
		t.Fatal(err)
	}
	if err := runChart([]string{"drop", "mc-c", "Not-yet-specified", "- fog"}); err != nil {
		t.Fatal(err)
	}
	got := f.Bead("mc-c").Description
	if !strings.Contains(got, "- old\n- mc-c.1: yes") || strings.Contains(got, "- fog") {
		t.Errorf("end body = %q", got)
	}
}

// `mugicrew chart finish <chart> --survey <survey>` maps onto one guarded stamp;
// any other shape is a usage error that stamps nothing.
func TestRunChartFinish(t *testing.T) {
	gittest.InScratchRepo(t)
	body := "# Chart\n\n## Decisions-so-far\n\n- mc-s: settled\n\n## Not-yet-specified\n\n"
	f := bdtest.New(t,
		bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open", Description: body},
		bdtest.Claimed(bd.Bead{ID: "mc-s", Kind: contract.KindSurvey, Parent: "mc-c", Notes: "settled"}))
	for _, argv := range [][]string{{"finish"}, {"finish", "mc-c"}, {"finish", "mc-c", "mc-s"}, {"finish", "mc-c", "--survey"}, {"finish", "mc-c", "--survey", "mc-s", "x"}} {
		if err := runChart(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runChart(%q) = %v, want a usage error", argv, err)
		}
	}
	if f.Bead("mc-c").HasLabel(contract.LabelDefogged) {
		t.Fatal("a usage error must stamp nothing")
	}
	if err := runChart([]string{"finish", "mc-c", "--survey", "mc-s"}); err != nil {
		t.Fatal(err)
	}
	if !f.Bead("mc-c").HasLabel(contract.LabelDefogged) {
		t.Errorf("chart not stamped: %v", f.Bead("mc-c").Labels)
	}
}

// `mugicrew hitl-hook` never blocks or talks to Claude (Spec FR29): it
// exits 0 with empty stdout on garbage stdin, with the pane var missing, and with
// a pane var naming no server, even outside a repo.
func TestHitlHookAlwaysSilent(t *testing.T) {
	t.Chdir(t.TempDir())
	self, _ := os.Executable()
	for _, tc := range []struct{ stdin, pane string }{
		{"not json", ""},
		{`{"hook_event_name":"Stop"}`, ""},
		{`{"hook_event_name":"Stop"}`, filepath.Join(t.TempDir(), "none.sock") + ",%1"},
		{`{"hook_event_name":"Stop","last_assistant_message":"` + contract.ClosingPhrase + `"}`, filepath.Join(t.TempDir(), "mugicrew", "tmux.sock") + ",%1"},
	} {
		cmd := exec.Command(self, "hitl-hook")
		cmd.Env = append(os.Environ(), "MUGICREW_TEST_MAIN=1", "MUGICREW_HITL_PANE="+tc.pane)
		cmd.Stdin = strings.NewReader(tc.stdin)
		out, err := cmd.Output()
		if err != nil || len(out) != 0 {
			t.Errorf("hitl-hook stdin %q pane %q = %v, stdout %q; want exit 0 and no stdout", tc.stdin, tc.pane, err, out)
		}
	}
}

// `mugicrew --help`, -h and help print the usage on stdout and exit 0 from a
// repo with no Bead Graph and from outside any repo (the gate is bypassed),
// also after -C, ignoring trailing args and logging nothing (Spec FR1–5, FR10).
func TestHelpPrintsUsage(t *testing.T) {
	repo, bare := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Setenv("BEADS_DIR", "")
	self, _ := os.Executable()
	for _, tc := range []struct {
		dir  string
		args []string
	}{
		{repo, []string{"--help"}}, {repo, []string{"-h"}}, {repo, []string{"help"}},
		{bare, []string{"--help"}}, {bare, []string{"help", "foo", "bar"}},
		{bare, []string{"-C", repo, "--help"}}, {bare, []string{"-C", repo, "-h", "x"}},
	} {
		cmd := exec.Command(self, tc.args...)
		cmd.Dir = tc.dir
		cmd.Env = append(os.Environ(), "MUGICREW_TEST_MAIN=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil || string(out) != usage+"\n" || stderr.Len() != 0 {
			t.Errorf("%v in %s = %v, stdout %q, stderr %q; want exit 0 and the usage", tc.args, tc.dir, err, out, stderr.String())
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "mugicrew", "events.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("help left an event log: %v", err)
	}
}

// An unknown verb still exits 1 and points at --help, without the full usage (FR9).
func TestUnknownCommandPointsAtHelp(t *testing.T) {
	t.Chdir(t.TempDir())
	self, _ := os.Executable()
	cmd := exec.Command(self, "bogus")
	cmd.Env = append(os.Environ(), "MUGICREW_TEST_MAIN=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("bogus = %v, want exit 1; output %s", err, out)
	}
	if !strings.Contains(string(out), "mugicrew --help") || strings.Contains(string(out), "land-lineage") {
		t.Errorf("output %q, want the --help hint and not the usage", out)
	}
}

// The graph noun is gone: any subcommand is an unknown command and usage has no graph line.
func TestGraphVerbIsUnknown(t *testing.T) {
	t.Chdir(t.TempDir())
	self, _ := os.Executable()
	for _, sub := range []string{"push", "fetch"} {
		cmd := exec.Command(self, "graph", sub)
		cmd.Env = append(os.Environ(), "MUGICREW_TEST_MAIN=1")
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "unknown command") {
			t.Errorf("graph %s = %v, %s; want exit 1 and the unknown-command error", sub, err, out)
		}
	}
	if strings.Contains(usage, "mugicrew graph") {
		t.Error("usage still lists a graph verb")
	}
}

// Drift guard: the usage names every user-facing verb main dispatches and none
// of the hidden surface (FR7, FR8; ADR 0060 §3, ADR 0037, ADR 0099).
func TestUsageListsVerbsNotHidden(t *testing.T) {
	for _, verb := range []string{"signal new", "signal triage", "signal offshoot", "errand new", "surgery new", "surgery end", "pivot confirm",
		"pivot escalate", "pivot raise", "reconcile", "loop", "abort", "ps", "stats", "doctor", "transcript", "integrate", "chart append|drop", "land-lineage", "--watch", "-C <dir>"} {
		if !strings.Contains(usage, "\n  mugicrew "+verb) {
			t.Errorf("usage lacks %q", verb)
		}
	}
	for _, hidden := range []string{"hitl-run", "hitl-follow", "doc-pane", "hitl-hook", "bead-detail", detachedArg, revArg, sourceArg, lockFdArg} {
		if strings.Contains(usage, hidden) {
			t.Errorf("usage leaks hidden %q", hidden)
		}
	}
}

// rootCtx is appCtx's ForKind pinned to a Workspace root, so the triage verb's
// profile resolution runs against a test catalog without a git repo.
type rootCtx struct{ root string }

func (c rootCtx) ForKind(k contract.Kind) (contract.Ctx, string, error) { return ctxForKind(c.root, k) }

// A HITL Signal triage resolves the signal kind's Agent Profile like the TUI
// launch (Spec FR25, FR29, FR33; ADR 0125): a mapped profile's --model and env
// reach the exec'd command (env, never argv) and hitl.launched names it; the
// built-in has no profile attr; an unrunnable mapping is refused with
// profile.unusable {launch: hitl} and nothing exec'd.
func TestTriageResolvesSignalProfile(t *testing.T) {
	stubCommonDir(t)
	// Luffy's best-effort adoption lookup warns when bd can't find the fake Signal.
	first := func(capt *[]eventlogtest.Event) eventlogtest.Event {
		for _, e := range *capt {
			if e.Name != "adoption.skipped" && !strings.HasPrefix(e.Name, "claim.") {
				return e
			}
		}
		return eventlogtest.Event{}
	}
	t.Setenv("DEEPSEEK_API_KEY", "sk-123")
	t.Setenv("BEADS_DIR", t.TempDir()+"/.beads") // the adoption lookup must not read an inherited graph
	noDrafts(t)
	origExec, origCwd := interactiveExec, resolveCwd
	t.Cleanup(func() { interactiveExec, resolveCwd = origExec, origCwd })
	resolveCwd = func(bd.Bead) (string, func(), error) { return "/repo", func() {}, nil }
	sig := bd.Bead{ID: "sig1", Kind: contract.KindSignal}

	root := profileWorkspace(t, deepseekCatalog, "[kind_profiles]\nsignal = \"deepseek\"\n")
	capt := eventlogtest.Capture(t)
	var got *exec.Cmd
	interactiveExec = func(cmd *exec.Cmd) error { got = cmd; return nil }
	if err := triage(rootCtx{root}, sig); err != nil {
		t.Fatalf("triage: %v", err)
	}
	if got == nil || !slices.Contains(got.Args, "deepseek-chat") || !slices.Contains(got.Env, "ANTHROPIC_AUTH_TOKEN=sk-123") {
		t.Fatalf("exec'd %+v; want --model deepseek-chat and the profile env", got)
	}
	if !strings.Contains(strings.Join(got.Args, " "), "You are Luffy, triaging") {
		t.Errorf("signal triage exec'd %v; want Luffy's triage session (ADR 0129)", got.Args)
	}
	if strings.Contains(strings.Join(got.Args, " "), "sk-123") {
		t.Errorf("profile env leaked into argv: %v", got.Args)
	}
	if a := first(capt).Attrs; first(capt).Name != "hitl.launched" || a["profile"] != "deepseek" {
		t.Errorf("first event = %+v, want hitl.launched profile=deepseek", first(capt))
	}

	root = profileWorkspace(t, deepseekCatalog, "")
	capt = eventlogtest.Capture(t)
	got = nil
	if err := triage(rootCtx{root}, sig); err != nil || got == nil || got.Env != nil {
		t.Fatalf("built-in triage = %v, cmd %+v; want an exec with the inherited env", err, got)
	}
	if _, ok := first(capt).Attrs["profile"]; ok {
		t.Errorf("built-in hitl.launched carries a profile attr: %v", first(capt).Attrs)
	}

	root = profileWorkspace(t, deepseekCatalog, "[kind_profiles]\nsignal = \"opus\"\n")
	capt = eventlogtest.Capture(t)
	got = nil
	err := triage(rootCtx{root}, sig)
	if err == nil || !strings.HasPrefix(err.Error(), "profile opus: ") || got != nil {
		t.Fatalf("unrunnable triage = %v, exec'd %v; want a profile opus refusal, nothing exec'd", err, got)
	}
	if e := first(capt); e.Name != "profile.unusable" || e.Attrs["profile"] != "opus" || e.Attrs["launch"] != "hitl" || e.Attrs["kind"] != "signal" || e.Attrs["bead"] != "sig1" {
		t.Errorf("events = %+v, want profile.unusable {opus, hitl}", *capt)
	} else if _, ok := e.Attrs["path"]; ok || e.Attrs["reason"] != "not declared" {
		t.Errorf("undeclared refusal attrs = %v, want no path and reason not declared", e.Attrs)
	}

	root = profileWorkspace(t, deepseekCatalog, "[profiles.bad]\nharness = \"claudecode\"\nmodle = \"x\"\n[kind_profiles]\nsignal = \"bad\"\n")
	capt = eventlogtest.Capture(t)
	if err := triage(rootCtx{root}, sig); err == nil {
		t.Fatal("bad-table triage launched")
	}
	var a map[string]any
	for _, e := range *capt {
		if e.Name == "profile.unusable" {
			a = e.Attrs
		}
	}
	if a["path"] != cfglayer.SharedPath(root) || !strings.HasSuffix(fmt.Sprint(a["reason"]), " (from .mugicrew/config.toml)") {
		t.Errorf("bad-table refusal attrs = %v, want path %s and reason ending (from .mugicrew/config.toml)", a, cfglayer.SharedPath(root))
	}
}

// `mugicrew recover <bead> [--discard]` maps Recover's outcome to its exit code
// (ADR 0127 §9): 0 repaired or nothing to recover, printing one line per step
// then any pause left; 1 refused or a usage error, with the way out; 2 a failed
// step, saying re-run.
func TestRunRecover(t *testing.T) {
	orig := recoverBead
	t.Cleanup(func() { recoverBead = orig })
	var called []string
	recoverBead = func(id string, o chopper.Opts) (chopper.Report, error) {
		called = append(called, fmt.Sprint(id, " discard=", o.Discard))
		switch id {
		case "mc-dead":
			return chopper.Report{Verdict: chopper.Dead, Lines: []string{"dropped tree /t/wt", "unclaimed"}, Remaining: []string{"manual"}}, nil
		case "mc-live":
			return chopper.Report{}, &chopper.Refused{Reason: "mc-live: alive (pids 7); stop it with mugicrew abort mc-live"}
		case "mc-fail":
			return chopper.Report{Lines: []string{"fenced with paused:recovering"}}, &chopper.Failed{Bead: "mc-fail", Step: "unclaim", Err: errors.New("bd down")}
		}
		return chopper.Report{}, nil
	}
	for _, argv := range [][]string{{"mc-a", "mc-b"}, {"--nope", "mc-a"}, {"--force"}} {
		var errw bytes.Buffer
		if code := runRecover(argv, io.Discard, &errw); code != 1 || !strings.Contains(errw.String(), "usage:") {
			t.Errorf("runRecover(%q) = %d, %q, want exit 1 and usage", argv, code, errw.String())
		}
	}
	if len(called) != 0 {
		t.Fatalf("a usage error must recover nothing, got %v", called)
	}
	for _, c := range []struct {
		argv      []string
		code      int
		out, errw string
	}{
		{[]string{"mc-dead", "--discard"}, 0, "dropped tree /t/wt\nunclaimed\nstill paused: manual\n", ""},
		{[]string{"mc-clean"}, 0, "mc-clean: nothing to recover\n", ""},
		{[]string{"mc-live"}, 1, "", "mc-live: alive (pids 7); stop it with mugicrew abort mc-live\n"},
		{[]string{"mc-fail"}, 2, "fenced with paused:recovering\n", "mc-fail: unclaim failed: bd down; paused:recovering stays, re-run mugicrew recover mc-fail\n"},
	} {
		var out, errw bytes.Buffer
		if code := runRecover(c.argv, &out, &errw); code != c.code || out.String() != c.out || errw.String() != c.errw {
			t.Errorf("recover %q = %d, out %q, err %q; want %d, %q, %q", c.argv, code, out.String(), errw.String(), c.code, c.out, c.errw)
		}
	}
	if want := []string{"mc-dead discard=true", "mc-clean discard=false", "mc-live discard=false", "mc-fail discard=false"}; !slices.Equal(called, want) {
		t.Errorf("calls = %q, want %q", called, want)
	}
}

// `mugicrew recover` with no argument prints Chopper's listing and exits 0, or 1
// if the listing fails; it never repairs.
func TestRunRecoverLists(t *testing.T) {
	ob, ol := recoverBead, listStranded
	t.Cleanup(func() { recoverBead, listStranded = ob, ol })
	recoverBead = func(id string, _ chopper.Opts) (chopper.Report, error) {
		t.Errorf("the listing recovered %s", id)
		return chopper.Report{}, nil
	}
	listStranded = func(w io.Writer) error { _, err := fmt.Fprintln(w, "nothing stranded"); return err }
	var out bytes.Buffer
	if code := runRecover(nil, &out, io.Discard); code != 0 || out.String() != "nothing stranded\n" {
		t.Errorf("recover = %d, %q; want 0 and the listing", code, out.String())
	}
	listStranded = func(io.Writer) error { return errors.New("bd down") }
	var errw bytes.Buffer
	if code := runRecover(nil, io.Discard, &errw); code != 1 || errw.String() != "bd down\n" {
		t.Errorf("recover with bd down = %d, %q; want 1 naming it", code, errw.String())
	}
}

// --force passes through to Recover; whether the loop being on refuses it is
// Judge's call per bead (ADR 0391), tested in chopper.
func TestRunRecoverForcePassesThrough(t *testing.T) {
	orig := recoverBead
	t.Cleanup(func() { recoverBead = orig })
	var got chopper.Opts
	recoverBead = func(_ string, o chopper.Opts) (chopper.Report, error) { got = o; return chopper.Report{}, nil }
	if code := runRecover([]string{"--force", "mc-a"}, io.Discard, io.Discard); code != 0 || !got.Force || got.Discard {
		t.Fatalf("recover --force mc-a = %d, opts %+v; want Force passed", code, got)
	}
}

// `mugicrew withdraw <head>`, its alias `initiative withdraw <head>` and
// `initiative cancel <initiative>` (Spec mc-5rttm D8) map onto the verbs with one
// in-flight test: an active AFK effort or a live session. Anything else is a
// usage error that acts on nothing.
func TestRunInitiative(t *testing.T) {
	oc, ow, osn := cancelInitiative, withdrawChain, initiativeSessions
	t.Cleanup(func() { cancelInitiative, withdrawChain, initiativeSessions = oc, ow, osn })
	initiativeSessions = func() (map[string]session.Info, error) {
		return map[string]session.Info{"luffy": {State: session.Alive}, "gone": {State: session.Exited}}, nil
	}
	var called []string
	var flight func(bd.Bead) bool
	var released []string
	var why string
	cancelInitiative = func(id string, o withdraw.Opts) (withdraw.Result, error) {
		called, flight, released, why = append(called, "cancel "+id), o.InFlight, o.Release, o.Why
		return withdraw.Result{}, nil
	}
	withdrawChain = func(id string, o withdraw.Opts) (withdraw.Result, error) {
		called = append(called, "withdraw "+id)
		return withdraw.Result{}, nil
	}
	for _, argv := range [][]string{nil, {"cancel"}, {"adopt", "x"}} {
		if err := runInitiative(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runInitiative(%q) = %v, want a usage error", argv, err)
		}
	}
	for _, argv := range [][]string{nil, {}, {""}} {
		if err := runWithdraw(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runWithdraw(%q) = %v, want a usage error", argv, err)
		}
	}
	if err := runInitiative([]string{"cancel", "in", "--why", "obsolete"}); err != nil {
		t.Fatal(err)
	}
	if why != "obsolete" {
		t.Errorf("why = %q", why)
	}
	for _, argv := range [][]string{
		{"cancel", "in", "--release", "a", "--release", "b", "--why", "w1"},
		{"cancel", "in", "--release", "a", "--why", "w1", "--release", "b", "--discard"},
		{"cancel", "in", "--why", "w1", "--release", "a", "--release", "b"},
	} {
		if err := runInitiative(argv); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(released, []string{"a", "b"}) || why != "w1" {
			t.Errorf("%q: released = %q, why = %q", argv, released, why)
		}
	}
	called = called[:1]
	for _, argv := range [][]string{{"cancel", "in", "stray"}, {"cancel", "--release", "a"}, {"cancel", "in", "--release"},
		{"cancel", "in"}, {"cancel", "in", "--release", "a"}, {"cancel", "in", "--why", ""}, {"cancel", "in", "--why", "  "}, {"cancel", "in", "--why"}} {
		if err := runInitiative(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runInitiative(%q) = %v, want a usage error", argv, err)
		}
	}
	if err := runInitiative([]string{"withdraw", "cp"}); err != nil {
		t.Fatal(err)
	}
	if err := runWithdraw([]string{"cp2"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(called, []string{"cancel in", "withdraw cp", "withdraw cp2"}) {
		t.Errorf("called = %q", called)
	}
	for _, tc := range []struct {
		b    bd.Bead
		want bool
	}{
		{bd.Bead{ID: "b", Kind: contract.KindBuild, Status: "in_progress"}, true},
		{bd.Bead{ID: "b", Kind: contract.KindBuild, Status: "open"}, false},
		{bd.Bead{ID: "luffy", Kind: contract.KindSignal, Status: "in_progress"}, true},
		{bd.Bead{ID: "gone", Kind: contract.KindSignal, Status: "in_progress"}, false},
	} {
		if got := flight(tc.b); got != tc.want {
			t.Errorf("inFlight(%s %s) = %v, want %v", tc.b.ID, tc.b.Status, got, tc.want)
		}
	}
}

// `mugicrew initiative adopt <head> <initiative>` / `release <head>` (Spec D5)
// re-parent the head under the accepted-race kind (ADR 0459), reading no session table.
func TestRunInitiativeAdoptRelease(t *testing.T) {
	oa := initiativeSessions
	t.Cleanup(func() { initiativeSessions = oa })
	initiativeSessions = func() (map[string]session.Info, error) { return nil, errors.New("tmux down") }
	f := bdtest.New(t,
		bd.Bead{ID: "in", Kind: contract.KindInitiative, Status: "open", Title: "Init", Container: true},
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open", Title: "CP", Container: true},
	)
	for _, argv := range [][]string{{"adopt", "x"}, {"adopt", "x", "y", "z"}, {"release"}, {"release", "a", "b"}} {
		if err := runInitiative(argv); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runInitiative(%q) = %v, want a usage error", argv, err)
		}
	}
	parent := func() string {
		b, err := bd.Show("cp")
		if err != nil {
			t.Fatal(err)
		}
		return b.Parent
	}
	if err := runInitiative([]string{"adopt", "cp", "in"}); err != nil {
		t.Fatal(err)
	}
	if got := parent(); got != "in" {
		t.Errorf("after adopt, parent = %q, want in", got)
	}
	if err := runInitiative([]string{"release", "cp"}); err != nil {
		t.Fatal(err)
	}
	if got := parent(); got != "" {
		t.Errorf("after release, parent = %q, want none", got)
	}
	_ = f
}

// Bare mugicrew opens the TUI with no flag: outside the private server the
// self-launch re-passes only --watch (Spec FR1, FR3, FR5); --v2 is a usage error
// like any unknown argument (FR9).
func TestBareLaunchesTUI(t *testing.T) {
	orig := launchTUI
	t.Cleanup(func() { launchTUI = orig })
	var got [][]string
	launchTUI = func(args ...string) error { got = append(got, args); return nil }
	t.Setenv("TMUX", "")
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	t.Chdir(repo)
	for _, watch := range []bool{false, true} {
		if err := runBare(watch); err != nil {
			t.Fatalf("runBare(watch=%v): %v", watch, err)
		}
	}
	if len(got) != 2 || len(got[0]) != 0 || !slices.Equal(got[1], []string{watchArg}) {
		t.Errorf("launches = %q; want bare then [--watch]", got)
	}
	self, _ := os.Executable()
	cmd := exec.Command(self, "--v2")
	cmd.Env = append(os.Environ(), "MUGICREW_TEST_MAIN=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "unknown command") {
		t.Errorf("--v2 = %v, %s; want exit 1 and the unknown-command error", err, out)
	}
}

// surgeryRepo is a scratch git repo with one commit on main, the cwd of a surgery new that
// cuts a Checkpoint branch.
func surgeryRepo(t *testing.T) {
	t.Helper()
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(repo)
}

func captureSurgeryNew(argv []string) (string, error) {
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	err := runSurgeryNew(argv)
	os.Stdout = stdout
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b), err
}

// `mugicrew surgery new --checkpoint` joins the Checkpoint (Spec D5): success
// prints the Surgery id, files it under the Checkpoint and claims it; a refusal is
// prefixed "surgery new: " and files nothing.
func TestRunSurgeryNewCheckpoint(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Title: "CP", Container: true},
		bd.Bead{ID: "ws-busy", Kind: contract.KindCheckpoint, Status: "open", Title: "Busy", Container: true},
		bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Status: "open", Title: "Landing", Parent: "ws-busy"},
	)
	out, err := captureSurgeryNew([]string{"--title", "Fix", "--problem", "p", "--checkpoint", "ws-cp"})
	if err != nil {
		t.Fatal(err)
	}
	sg := filedOffshoot(t, f)
	if out != sg.ID+"\n" || sg.Kind != contract.KindSurgery || sg.Parent != "ws-cp" || sg.Title != "Fix" || sg.Status != "in_progress" {
		t.Errorf("out %q, filed %+v", out, sg)
	}
	out, err = captureSurgeryNew([]string{"--title", "Fix", "--checkpoint", "ws-busy"})
	if err == nil || !strings.HasPrefix(err.Error(), "surgery new: ws-busy is landing") || out != "" || len(f.CreatedByRun()) != 1 {
		t.Errorf("refusal: out %q err %v, created %d", out, err, len(f.CreatedByRun()))
	}
}

// Without --checkpoint surgery new files a fresh Checkpoint (into --initiative when named,
// refusing a closed one) and the Surgery under it, claimed.
func TestRunSurgeryNewFreshCheckpoint(t *testing.T) {
	for _, tc := range []struct{ name, initiative string }{{"unparented", ""}, {"in an Initiative", "in"}} {
		t.Run(tc.name, func(t *testing.T) {
			surgeryRepo(t)
			f := bdtest.New(t, bd.Bead{ID: "in", Kind: contract.KindInitiative, Status: "open", Title: "Init", Container: true})
			argv := []string{"--title", "Fix", "--problem", "p"}
			if tc.initiative != "" {
				argv = append(argv, "--initiative", tc.initiative)
			}
			out, err := captureSurgeryNew(argv)
			if err != nil {
				t.Fatal(err)
			}
			var cp, sg bd.Bead
			for _, b := range f.CreatedByRun() {
				switch b.Kind {
				case contract.KindCheckpoint:
					cp = b
				case contract.KindSurgery:
					sg = b
				}
			}
			if cp.ID == "" || sg.ID == "" || out != sg.ID+"\n" || cp.Parent != tc.initiative || sg.Parent != cp.ID || sg.Status != "in_progress" {
				t.Errorf("out %q, checkpoint %+v, surgery %+v", out, cp, sg)
			}
		})
	}
	t.Run("a closed Initiative files nothing", func(t *testing.T) {
		surgeryRepo(t)
		f := bdtest.New(t, bd.Bead{ID: "old", Kind: contract.KindInitiative, Status: "closed", Title: "Old", Container: true})
		if _, err := captureSurgeryNew([]string{"--title", "Fix", "--initiative", "old"}); err == nil || len(f.CreatedByRun()) != 0 {
			t.Errorf("err %v, created %d", err, len(f.CreatedByRun()))
		}
	})
}

// `mugicrew surgery new --context` over a Workspace declaring a repo = context passes the
// context through: the filed Checkpoint carries context: and repo:, its branch is cut in the
// child repo (not the root), and the Surgery is claimed under it.
func TestRunSurgeryNewContextRepo(t *testing.T) {
	ws, kid := contextstest.Workspace(t)
	f := bdtest.New(t)
	out, err := captureSurgeryNew([]string{"--title", "Fix", "--problem", "p", "--context", "kid"})
	if err != nil {
		t.Fatal(err)
	}
	var cp, sg bd.Bead
	for _, b := range f.CreatedByRun() {
		switch b.Kind {
		case contract.KindCheckpoint:
			cp = b
		case contract.KindSurgery:
			sg = b
		}
	}
	if cp.ID == "" || out != sg.ID+"\n" || sg.Parent != cp.ID || sg.Status != "in_progress" || cp.Status != "open" {
		t.Fatalf("out %q, checkpoint %+v, surgery %+v", out, cp, sg)
	}
	for _, l := range []string{"context:kid", "repo:kid"} {
		if !slices.Contains(cp.Labels, l) {
			t.Errorf("checkpoint labels %v lack %s", cp.Labels, l)
		}
	}
	branch := "checkpoint/" + cp.ID
	if got := contextstest.Git(t, kid, "rev-parse", branch); got != contextstest.Git(t, kid, "rev-parse", "main") {
		t.Errorf("child branch at %s, want the child's main head", got)
	}
	if got := contextstest.Git(t, ws, "branch", "--list", branch); got != "" {
		t.Errorf("root repo has branch %q, want none", got)
	}
}

// A failure at any step of the fresh filing deletes what it made: the CLI says nothing was
// filed and the graph holds no bead; a failing delete names the leftover ids.
func TestRunSurgeryNewFailureCleansUp(t *testing.T) {
	for _, tc := range []struct{ verb, id string }{{"Create", "*"}, {"AddLabels", "*"}, {"Batch", "*"}} {
		t.Run(tc.verb, func(t *testing.T) {
			surgeryRepo(t)
			f := bdtest.New(t)
			f.FailOn(tc.verb, tc.id, errors.New("boom"))
			_, err := captureSurgeryNew([]string{"--title", "Fix"})
			if err == nil || !strings.Contains(err.Error(), "nothing filed") {
				t.Errorf("err = %v, want nothing filed", err)
			}
			if n := len(f.CreatedByRun()); n != 0 {
				t.Errorf("%d beads left behind", n)
			}
		})
	}
	t.Run("a failing delete names the leftovers", func(t *testing.T) {
		surgeryRepo(t)
		f := bdtest.New(t)
		f.FailOn("Batch", "*", errors.New("boom"))
		f.FailOn("Delete", "*", errors.New("no delete"))
		_, err := captureSurgeryNew([]string{"--title", "Fix"})
		var ids []string
		for _, b := range f.CreatedByRun() {
			ids = append(ids, b.ID)
		}
		if err == nil || len(ids) != 2 || !strings.Contains(err.Error(), "left behind") || !strings.Contains(err.Error(), ids[0]) || !strings.Contains(err.Error(), ids[1]) {
			t.Errorf("err = %v, ids = %v", err, ids)
		}
	})
}

// nestedHost builds a Workspace declaring [context.child] repo = "child" (ignored by
// the Workspace repo), a detached host of its mainline, and the child materialized in
// it on effort/<id> for each id, one commit ahead of checkpoint/cp. It returns the
// host path and chdirs into it (Spec FR 26).
func nestedHost(t *testing.T, dirs ...string) (host string) {
	t.Helper()
	g := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	ws := t.TempDir()
	g(ws, "init", "-q", "-b", "main")
	cfg := "land_strategy = \"local\"\n"
	for _, d := range dirs {
		cfg += "\n[context." + d + "]\nrepo = \"" + d + "\"\n"
	}
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte(cfg), 0o644)
	os.WriteFile(filepath.Join(ws, ".gitignore"), []byte(strings.Join(dirs, "/\n")+"/\n"), 0o644)
	g(ws, "add", ".")
	g(ws, "commit", "-q", "-m", "root")
	host = filepath.Join(t.TempDir(), "host")
	g(ws, "worktree", "add", "-q", "--detach", host, "main")
	for _, d := range dirs {
		main := filepath.Join(ws, d)
		os.Mkdir(main, 0o755)
		g(main, "init", "-q", "-b", "main")
		g(main, "commit", "-q", "--allow-empty", "-m", "root")
		g(main, "branch", "checkpoint/cp")
		if _, err := git.Repo(main).Materialize(filepath.Join(host, d), "b1", "checkpoint/cp", ""); err != nil {
			t.Fatal(err)
		}
		g(filepath.Join(host, d), "commit", "-q", "--allow-empty", "-m", "work")
	}
	t.Chdir(host)
	return host
}

// nestedBuild is the leaf Build integrate reads, under its Checkpoint cp.
var nestedBuild = []bd.Bead{
	{ID: "b1", Title: "leaf", Status: "in_progress", Kind: contract.KindBuild, Labels: []string{"kind:build"}, Parent: "cp"},
	{ID: "cp", Title: "cp", Status: "open", Kind: contract.KindCheckpoint, Labels: []string{"kind:checkpoint"}},
}

// A detached host with one child on effort/<id> integrates it onto the child's
// container; the Workspace's refs never move (Spec FR 26).
func TestIntegrateFromTheHostIntegratesTheOneChild(t *testing.T) {
	host := nestedHost(t, "child")
	bdtest.New(t, nestedBuild...)
	if rc := runIntegrate(nil); rc != 0 {
		t.Fatalf("runIntegrate = %d, want 0", rc)
	}
	out, _ := exec.Command("git", "-C", filepath.Join(host, "child"), "log", "-1", "--format=%s", "checkpoint/cp").Output()
	if got := strings.TrimSpace(string(out)); got != "feat: leaf [b1]" {
		t.Errorf("child checkpoint/cp tip = %q, want the squash", got)
	}
}

// Two children on an effort branch are ambiguous: exit 1, nothing integrated.
func TestIntegrateFromTheHostRefusesTwoChildren(t *testing.T) {
	host := nestedHost(t, "alpha", "beta")
	bdtest.New(t, nestedBuild...)
	if rc := runIntegrate(nil); rc != 1 {
		t.Fatalf("runIntegrate = %d, want 1", rc)
	}
	out, _ := exec.Command("git", "-C", filepath.Join(host, "alpha"), "rev-list", "--count", "checkpoint/cp").Output()
	if got := strings.TrimSpace(string(out)); got != "1" {
		t.Errorf("alpha checkpoint/cp has %s commits, want the untouched 1", got)
	}
}

// Run from inside the child, integrate refuses with the Workspace-tree hint.
func TestIntegrateFromInsideTheChildRefuses(t *testing.T) {
	host := nestedHost(t, "child")
	// ADR 0168 §2: only a bead carrying context: is checked
	withCtx := slices.Clone(nestedBuild)
	withCtx[1].Labels = []string{"kind:checkpoint", "context:child"} // the container carries it; a leaf never does
	bdtest.New(t, withCtx...)
	t.Chdir(filepath.Join(host, "child"))
	r, w, _ := os.Pipe()
	orig := os.Stderr
	os.Stderr = w
	rc := runIntegrate(nil)
	os.Stderr = orig
	w.Close()
	msg, _ := io.ReadAll(r)
	if rc != 1 || !strings.Contains(string(msg), "run mugicrew integrate from the Workspace tree") {
		t.Fatalf("runIntegrate in the child = %d, %q; want 1 and the Workspace-tree hint", rc, msg)
	}
}

// A leaf never carries context:; the guard reads it off the routed container.
func TestIntegrateFromInsideTheChildRefusesAnUnlabelledLeaf(t *testing.T) {
	host := nestedHost(t, "child")
	g := bdtest.New(t, nestedBuild...)
	// a leaf carries no context:; its container does
	g.Mutate("cp", func(b *bd.Bead) { b.Labels = append(b.Labels, "context:child") })
	t.Chdir(filepath.Join(host, "child"))
	r, w, _ := os.Pipe()
	origErr := os.Stderr
	os.Stderr = w
	rc := runIntegrate(nil)
	os.Stderr = origErr
	w.Close()
	msg, _ := io.ReadAll(r)
	if rc != 1 || !strings.Contains(string(msg), "run mugicrew integrate from the Workspace tree") {
		t.Fatalf("runIntegrate in the child = %d, %q; want 1 and the Workspace-tree hint", rc, msg)
	}
}

// With no contexts declared a detached tree keeps today's refusal.
func TestIntegrateDetachedWithNoContextsKeepsTodaysRefusal(t *testing.T) {
	host := nestedHost(t)
	t.Chdir(host)
	_, want := git.CurrentEffort()
	if rc := runIntegrate(nil); rc != 1 || want == nil {
		t.Errorf("runIntegrate = %d (%v), want 1", rc, want)
	}
}

// gitShim wraps git on PATH so every spawn is logged; it returns the log path.
func gitShim(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "git.log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// assertNoAncestorGit fails if any logged git call names a dir above the Workspace.
func assertNoAncestorGit(t *testing.T, log, ws string) {
	t.Helper()
	b, _ := os.ReadFile(log)
	for p := filepath.Dir(ws); ; p = filepath.Dir(p) {
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, " "+p+" ") || strings.HasSuffix(l, " "+p) {
				t.Errorf("git call walked up to %s: %q", p, l)
			}
		}
		if p == filepath.Dir(p) {
			return
		}
	}
}

// FR 4: with no repo = declared, integrate runs no git per ancestor of the cwd.
func TestIntegrateNoContextsRunsNoAncestorGit(t *testing.T) {
	ws := t.TempDir()
	g := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", ws, "-c", "user.email=t@e.com", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	g("init", "-q", "-b", "main")
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte("land_strategy = \"local\"\n"), 0o644)
	g("add", ".")
	g("commit", "-q", "-m", "root")
	g("branch", "checkpoint/cp")
	eff := filepath.Join(t.TempDir(), "eff")
	g("worktree", "add", "-q", "-b", "effort/b1", eff, "checkpoint/cp")
	if out, err := exec.Command("git", "-C", eff, "-c", "user.email=t@e.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "work").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	bdtest.New(t, nestedBuild...)
	log := gitShim(t)

	t.Chdir(eff)
	if rc := runIntegrate(nil); rc != 0 {
		t.Fatalf("runIntegrate = %d, want 0", rc)
	}
	assertNoAncestorGit(t, log, eff)

	// the detached refusal: today's text, and no Detached probe
	g("worktree", "add", "-q", "--detach", filepath.Join(filepath.Dir(eff), "det"), "main")
	det := filepath.Join(filepath.Dir(eff), "det")
	os.Truncate(log, 0)
	t.Chdir(det)
	_, want := git.CurrentEffort()
	os.Truncate(log, 0)
	r, w, _ := os.Pipe()
	orig := os.Stderr
	os.Stderr = w
	rc := runIntegrate(nil)
	os.Stderr = orig
	w.Close()
	msg, _ := io.ReadAll(r)
	if rc != 1 || strings.TrimSpace(string(msg)) != want.Error() {
		t.Errorf("refusal = %d %q, want 1 %q", rc, msg, want)
	}
	assertNoAncestorGit(t, log, det)

}

func TestVersionString(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = ""
	if got := versionString(); got != "unknown" {
		t.Fatalf("unset: got %q", got)
	}
	version = "1.2.3"
	if got := versionString(); got != "1.2.3" {
		t.Fatalf("set: got %q", got)
	}
}

// `mugicrew approval rework <approval> --critique <file>...` dispatches to the
// rework act with every repeated --critique, and prints the ids it returns.
func TestRunApproval(t *testing.T) {
	gittest.InScratchRepo(t)
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a.md", "b.md"} {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("# Title "+n+"\n\nbody\n"), 0o644)
		files = append(files, p)
	}
	f := bdtest.New(t,
		bd.Bead{ID: "cp", Kind: contract.KindCheckpoint, Status: "open"},
		bdtest.Claimed(bd.Bead{ID: "ap", Kind: contract.KindApproval, Parent: "cp"}),
		bdtest.Draft("ap", bd.Bead{ID: "stray", Kind: contract.KindCritique, Parent: "cp", Title: "stray"}))
	for _, argv := range [][]string{nil, {"rework"}, {"nope", "ap", "--critique", "a"}, {"rework", "ap", "x", "--critique", "a"}} {
		if err := runApproval(argv, io.Discard); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("runApproval(%q) = %v, want a usage error", argv, err)
		}
	}
	var out strings.Builder
	if err := runApproval([]string{"rework", "ap", "--critique", files[0], "--critique", files[1]}, &out); err != nil {
		t.Fatal(err)
	}
	ids := strings.Fields(out.String())
	if len(ids) != 2 {
		t.Fatalf("out %q", out.String())
	}
	for i, id := range ids {
		if b := f.Bead(id); b.Status != "open" || b.Title != "Title "+[]string{"a.md", "b.md"}[i] {
			t.Errorf("%s = %+v, want an open published Critique", id, b)
		}
	}
	if f.Bead("ap").Status != "closed" {
		t.Errorf("approval = %+v, want closed", f.Bead("ap"))
	}
}

// intakeWorkspace is a Workspace root whose shared config is cfg, with a fake acli
// on PATH printing out and a per-test bdtest fake, seeded with seed, as the graph; it returns
// the acli argv log and the fake, whose CreatedByRun is the Signals filed.
func intakeWorkspace(t *testing.T, cfg, out string, seed ...bd.Bead) (argvLog string, g *bdtest.Fake) {
	t.Helper()
	ws := t.TempDir()
	if err := exec.Command("git", "init", "-q", ws).Run(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(ws, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(ws, ".mugicrew", "config.toml"), []byte(cfg), 0o644)
	origRoot := git.RepoRoot
	t.Cleanup(func() { git.RepoRoot = origRoot })
	git.RepoRoot = func() (string, error) { return ws, nil }
	g = bdtest.New(t, seed...)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "out"), []byte(out), 0o644)
	os.WriteFile(filepath.Join(dir, "acli"), []byte("#!/bin/sh\necho \"$*\" >> "+dir+"/argv.log\ncat "+dir+"/out\n"), 0o755)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return filepath.Join(dir, "argv.log"), g
}

// filedOf is every Signal the run filed: title, body, ref.
func filedOf(g *bdtest.Fake) [][3]string {
	var out [][3]string
	for _, b := range g.CreatedByRun() {
		out = append(out, [3]string{b.Title, b.Description, b.ExternalRef})
	}
	return out
}

func TestIntakeJiraFilesARefCarryingSignal(t *testing.T) {
	log, g := intakeWorkspace(t, "[jira]\nsite = \"acme.atlassian.net\"\n", `{"key":"ABC-1","fields":{"summary":"Fix it","status":{"name":"Open","statusCategory":{"key":"new"}}}}`)
	var out strings.Builder
	if err := runIntakeJira([]string{"ABC-1"}, &out); err != nil {
		t.Fatal(err)
	}
	filed := filedOf(g)
	wantBody := "Jira work item ABC-1: https://acme.atlassian.net/browse/ABC-1\n\nTriage reads this work item from Jira; this body only points at it:\n\n    acli jira workitem view ABC-1\n"
	if want := [][3]string{{"ABC-1: Fix it", wantBody, "jira-ABC-1"}}; !slices.Equal(filed, want) {
		t.Errorf("filed %q, want %q", filed, want)
	}
	if id := g.CreatedByRun()[0].ID; out.String() != id+"\n" {
		t.Errorf("printed %q, want the Signal id %s", out.String(), id)
	}
	if b, _ := os.ReadFile(log); string(b) != "jira workitem view ABC-1 --fields summary,status --json\n" {
		t.Errorf("acli argv log %q: want exactly one view call", b)
	}
}

func TestIntakeJiraMovedKeyWins(t *testing.T) {
	_, g := intakeWorkspace(t, "[jira]\nsite = \"acme.atlassian.net\"\n", `{"key":"NEW-9","fields":{"summary":"Moved","status":{"name":"Open","statusCategory":{"key":"new"}}}}`)
	var out strings.Builder
	if err := runIntakeJira([]string{"OLD-1"}, &out); err != nil {
		t.Fatal(err)
	}
	f := filedOf(g)[0]
	if f[0] != "NEW-9: Moved" || f[2] != "jira-NEW-9" || !strings.Contains(f[1], "https://acme.atlassian.net/browse/NEW-9") {
		t.Errorf("filed %q, want the returned key throughout", f)
	}
	if want := "OLD-1 is now NEW-9\n" + g.CreatedByRun()[0].ID + "\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestIntakeJiraRenameLineSurvivesBdFailure(t *testing.T) {
	moved := `{"key":"NEW-9","fields":{"summary":"Moved","status":{"name":"Open","statusCategory":{"key":"new"}}}}`
	for name, verb := range map[string]string{"carrier": "List", "filing": "Create"} {
		t.Run(name, func(t *testing.T) {
			_, g := intakeWorkspace(t, "[jira]\nsite = \"acme.atlassian.net\"\n", moved)
			g.FailOn(verb, "*", errors.New("boom"))
			var out strings.Builder
			err := runIntakeJira([]string{"OLD-1"}, &out)
			if err == nil || err.Error() != "intake jira OLD-1: boom" {
				t.Errorf("err = %v", err)
			}
			if out.String() != "OLD-1 is now NEW-9\n" {
				t.Errorf("printed %q", out.String())
			}
		})
	}
}

func TestIntakeJiraWantsExactlyOneKey(t *testing.T) {
	for _, argv := range [][]string{nil, {"A-1", "B-2"}} {
		if err := runIntakeJira(argv, io.Discard); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("runIntakeJira(%v) = %v, want a usage error", argv, err)
		}
	}
}

func TestIntakeJiraReintakeSupersedesOntoCarrier(t *testing.T) {
	_, g := intakeWorkspace(t, "[jira]\nsite = \"acme.atlassian.net\"\n", `{"key":"ABC-1","fields":{"summary":"Fix it","status":{"name":"Open","statusCategory":{"key":"new"}}}}`,
		bd.Bead{ID: "mc-old", Kind: contract.KindSignal, Status: "open", ExternalRef: "jira-ABC-1"})
	var out strings.Builder
	if err := runIntakeJira([]string{"ABC-1"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(g.CreatedByRun()) != 1 {
		t.Fatalf("filed %d, want 1", len(g.CreatedByRun()))
	}
	id := g.CreatedByRun()[0].ID
	if b := g.Bead(id); b.Status != "closed" || b.CloseReason != "duplicate: mc-old" {
		t.Errorf("new Signal = %+v, want closed duplicate: mc-old", b)
	}
	if got, _ := g.Edges(id, bd.Down, "supersedes"); len(got) != 1 || got[0].Bead.ID != "mc-old" {
		t.Errorf("supersedes edges = %+v, want one onto mc-old", got)
	}
	if !strings.HasPrefix(out.String(), id+"\n") || !strings.Contains(out.String(), "mc-old") {
		t.Errorf("printed %q, want the id then a line naming the carrier", out.String())
	}
}

const jiraNew = `{"key":"ABC-1","fields":{"summary":"Fix it","status":{"name":"Open","statusCategory":{"key":"new"}}}}`

// latchFake is the graph behind a latch test: a bdtest fake seeded with the targets mc-a and
// mc-b, run in a scratch repo so the filing's land lock never locks this checkout's. The
// accessors read the graph's end state: the Latches the verb filed, the targets each one
// blocks, and every blocks edge from a target.
type latchFake struct{ g *bdtest.Fake }

// latchWorkspace is an intakeWorkspace on a seeded graph.
func latchWorkspace(t *testing.T, cfg, out string) (*latchFake, string) {
	t.Helper()
	gittest.InScratchRepo(t)
	log, g := intakeWorkspace(t, cfg, out,
		bd.Bead{ID: "mc-a", Kind: contract.KindErrand, Status: "open"},
		bd.Bead{ID: "mc-b", Kind: contract.KindErrand, Status: "open"})
	return &latchFake{g: g}, log
}

// filed is every Latch the run created: title, body, ref, draftedBy.
func (f *latchFake) filed() [][4]string {
	var out [][4]string
	for _, b := range f.g.CreatedByRun() {
		if b.Kind != contract.KindLatch {
			continue
		}
		by := ""
		for _, l := range b.Labels {
			if v, ok := strings.CutPrefix(l, "drafted-by:"); ok {
				by = v
			}
		}
		out = append(out, [4]string{b.Title, b.Description, b.ExternalRef, by})
	}
	return out
}

// edges is every blocks edge from a seeded target to a Latch, as {blocked, blocker}.
func (f *latchFake) edges() [][2]string {
	var out [][2]string
	for _, id := range []string{"mc-a", "mc-b", "mc-ini"} {
		rows, _ := f.g.Edges(id, bd.Down, "blocks")
		for _, r := range rows {
			out = append(out, [2]string{id, r.Bead.ID})
		}
	}
	return out
}

// filedBlocks is the targets each filed Latch blocks, in filing order.
func (f *latchFake) filedBlocks() [][]string {
	var out [][]string
	for _, b := range f.g.CreatedByRun() {
		if b.Kind != contract.KindLatch {
			continue
		}
		var targets []string
		for _, e := range f.edges() {
			if e[1] == b.ID {
				targets = append(targets, e[0])
			}
		}
		out = append(out, targets)
	}
	return out
}

// laidEdges counts the AddEdge calls the run made: a Latch filed with its edges makes none.
func (f *latchFake) laidEdges() int {
	n := 0
	for _, c := range f.g.Calls() {
		if strings.HasPrefix(c, "AddEdge") {
			n++
		}
	}
	return n
}

// drop removes a seeded target, so the verb finds no such bead.
func (f *latchFake) drop(id string) {
	var keep []bd.Bead
	for _, id2 := range []string{"mc-a", "mc-b", "mc-ini"} {
		if id2 == id {
			continue
		}
		if b, err := f.g.Show(id2); err == nil {
			keep = append(keep, b)
		}
	}
	f.g.Replace(keep...)
}

// initiative seeds an Initiative target.
func (f *latchFake) initiative(id string) {
	f.g.Seed(bd.Bead{ID: id, Kind: contract.KindInitiative, Status: "open"})
}

// existingLatch seeds an open Latch mc-old on ref that already blocks each of have.
func (f *latchFake) existingLatch(ref string, have ...string) {
	f.g.Seed(bd.Bead{ID: "mc-old", Kind: contract.KindLatch, Status: "open", ExternalRef: ref, Labels: []string{"kind:latch", "paused:failing"}})
	for _, h := range have {
		if err := f.g.AddEdge(h, "mc-old", "blocks"); err != nil {
			panic(err)
		}
	}
}

const siteCfg = "[jira]\nsite = \"acme.atlassian.net\"\n"

func TestLatchJiraFirstFilingBlocksEachTarget(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	var out strings.Builder
	if err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	wantBody := "Watches: jira ABC-1\nhttps://acme.atlassian.net/browse/ABC-1\n\nFix it"
	if len(f.filed()) != 1 || f.filed()[0] != [4]string{"Jira ABC-1 is done", wantBody, "jira-latch-ABC-1", ""} {
		t.Errorf("filed = %q", f.filed())
	}
	if !slices.Equal(f.filedBlocks()[0], []string{"mc-a", "mc-b"}) || f.laidEdges() != 0 || out.String() != "bdct-1\n" {
		t.Errorf("blocks %v, edges %v, out %q", f.filedBlocks(), f.edges(), out.String())
	}
}

func TestLatchJiraUsageErrorsBeforeAcli(t *testing.T) {
	_, log := latchWorkspace(t, siteCfg, jiraNew)
	for _, argv := range [][]string{{}, {"ABC-1"}, {"--blocks", "mc-a"}, {"ABC-1", "--blocks"}} {
		if err := runLatchJira(argv, io.Discard); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("runLatchJira(%v) = %v, want a usage error", argv, err)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("acli ran on a usage error")
	}
}

func TestLatchJiraMissingTargetFilesNothing(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	f.drop("mc-b")
	err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a", "--blocks", "mc-b"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "mc-b") || len(f.filed()) != 0 || len(f.edges()) != 0 {
		t.Errorf("err %v, filed %v, edges %v", err, f.filed(), f.edges())
	}
}

func TestLatchRefusesAnInitiativeTarget(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	f.initiative("mc-ini")
	for name, err := range map[string]error{
		"jira": runLatchJira([]string{"ABC-1", "--blocks", "mc-a", "--blocks", "mc-ini"}, io.Discard),
		"mr":   runLatchMR([]string{"!1", "--blocks", "mc-ini"}, io.Discard),
	} {
		if err == nil || !strings.Contains(err.Error(), "mc-ini") || !strings.Contains(err.Error(), "Initiative") {
			t.Errorf("%s: err = %v, want a refusal naming the Initiative", name, err)
		}
	}
	if len(f.filed()) != 0 || len(f.edges()) != 0 {
		t.Errorf("filed %v, edges %v", f.filed(), f.edges())
	}
}

func TestLatchJiraBadSiteAndFailedReadAreDiagnosedAndFileNothing(t *testing.T) {
	f, log := latchWorkspace(t, "[jira]\nsite = \"https://x\"\n", jiraNew)
	err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a"}, io.Discard)
	if err == nil || !strings.HasPrefix(err.Error(), "latch jira ABC-1: [jira] site must be a bare host") {
		t.Errorf("bad site err = %v", err)
	}
	if _, serr := os.Stat(log); serr == nil {
		t.Error("acli ran before the site check")
	}
	f, _ = latchWorkspace(t, siteCfg, "usage: acli")
	err = runLatchJira([]string{"ABC-1", "--blocks", "mc-a"}, io.Discard)
	if want := "latch jira ABC-1: acli gave unexpected output for ABC-1; it may be too old (check 'acli --version' and update)"; err == nil || err.Error() != want || len(f.filed()) != 0 {
		t.Errorf("err = %v, filed %v", err, f.filed())
	}
}

func TestLatchJiraMovedKeyWinsAndDoneFilesNothing(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, `{"key":"NEW-9","fields":{"summary":"Moved","status":{"name":"Closed","statusCategory":{"key":"done"}}}}`)
	var out strings.Builder
	if err := runLatchJira([]string{"OLD-1", "--blocks", "mc-a"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "OLD-1 is now NEW-9\nNEW-9 is already done; no latch filed\n"; out.String() != want || len(f.filed()) != 0 || len(f.edges()) != 0 {
		t.Errorf("out %q filed %v edges %v", out.String(), f.filed(), f.edges())
	}
	f, _ = latchWorkspace(t, siteCfg, `{"key":"NEW-9","fields":{"summary":"Moved","status":{"name":"Open","statusCategory":{"key":"new"}}}}`)
	out.Reset()
	runLatchJira([]string{"OLD-1", "--blocks", "mc-a"}, &out)
	if !strings.HasPrefix(out.String(), "OLD-1 is now NEW-9\n") || f.filed()[0][2] != "jira-latch-NEW-9" {
		t.Errorf("out %q filed %q", out.String(), f.filed())
	}
}

func TestLatchJiraRerunReusesLatchAndAddsOnlyMissingEdges(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	f.existingLatch("jira-latch-ABC-1", "mc-a")
	var out strings.Builder
	if err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(f.filed()) != 0 || !slices.Equal(f.edges(), [][2]string{{"mc-a", "mc-old"}, {"mc-b", "mc-old"}}) || out.String() != "mc-old\n" {
		t.Errorf("filed %v edges %v out %q", f.filed(), f.edges(), out.String())
	}
}

// A closed latch is invisible to bd.LatchOf, so the re-run files a fresh one that blocks the target.
func TestLatchJiraClosedLatchIsIgnored(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	var out strings.Builder
	if err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(f.filed()) != 1 || f.laidEdges() != 0 || !slices.Equal(f.filedBlocks()[0], []string{"mc-a"}) {
		t.Errorf("filed %v blocks %v edges %v", f.filed(), f.filedBlocks(), f.edges())
	}
}

func TestLatchJiraDraftedByFilesADraft(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	if err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a", "--drafted-by", "mc-me"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(f.filed()) != 1 || f.filed()[0][3] != "mc-me" {
		t.Errorf("filed = %q", f.filed())
	}
}

// A failing create exits non-zero with no edge call after it, for both verbs.
func TestLatchFailingCreateFilesNothing(t *testing.T) {
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	f.g.FailOn("Create", "*", errors.New("bd down"))
	if err := runLatchJira([]string{"ABC-1", "--blocks", "mc-a"}, io.Discard); err == nil || !strings.Contains(err.Error(), "bd down") || len(f.edges()) != 0 {
		t.Errorf("jira: err %v edges %v", err, f.edges())
	}
	g, _ := mrWorkspace(t, "gitlab", openMR, nil)
	g.g.FailOn("Create", "*", errors.New("bd down"))
	if err := runLatchMR([]string{"!7", "--blocks", "mc-a"}, io.Discard); err == nil || !strings.Contains(err.Error(), "bd down") || len(g.edges()) != 0 {
		t.Errorf("mr: err %v edges %v", err, g.edges())
	}
}

// mrWorkspace fakes the bd legs (latchWorkspace), the land strategy, the Forge
// project and the MR read.
func mrWorkspace(t *testing.T, strategy string, mr *forge.MR, readErr error) (*latchFake, *[]string) {
	t.Helper()
	f, _ := latchWorkspace(t, siteCfg, jiraNew)
	oS, oP, oG := git.LandStrategyName, forgeProject, getMR
	t.Cleanup(func() { git.LandStrategyName, forgeProject, getMR = oS, oP, oG })
	git.LandStrategyName = func() (string, error) { return strategy, nil }
	forgeProject = func() (forge.Project, error) { return forge.Project{Host: "gl.example.com", ID: "ns%2Fp"}, nil }
	var reads []string
	getMR = func(p forge.Project, iid int) (*forge.MR, error) {
		reads = append(reads, fmt.Sprintf("%s/%s!%d", p.Host, p.ID, iid))
		return mr, readErr
	}
	return f, &reads
}

var openMR = &forge.MR{State: forge.StateOpened, Title: "Add thing", WebURL: "https://gl.example.com/a/b/-/merge_requests/7"}

func TestLatchMRFilesTitleBodyAndRefExactly(t *testing.T) {
	f, reads := mrWorkspace(t, "gitlab", openMR, nil)
	var out strings.Builder
	if err := runLatchMR([]string{"a/b!7", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	wantBody := "Watches: mr gl.example.com/a/b!7\nhttps://gl.example.com/a/b/-/merge_requests/7\n\nAdd thing"
	if len(f.filed()) != 1 || f.filed()[0] != [4]string{"MR a/b!7 is merged", wantBody, "gitlab-mr-latch-gl.example.com/a/b!7", ""} {
		t.Errorf("filed = %q", f.filed())
	}
	if f.laidEdges() != 0 || !slices.Equal(f.filedBlocks()[0], []string{"mc-a", "mc-b"}) || out.String() != "bdct-1\n" || len(*reads) != 1 || (*reads)[0] != "gl.example.com/a%2Fb!7" {
		t.Errorf("edges %v out %q reads %v", f.edges(), out.String(), *reads)
	}
}

func TestLatchMRBareIIDUsesTheForgeProject(t *testing.T) {
	f, _ := mrWorkspace(t, "gitlab", openMR, nil)
	if err := runLatchMR([]string{"!3", "--blocks", "mc-a"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if f.filed()[0][0] != "MR ns/p!3 is merged" {
		t.Errorf("title = %q", f.filed()[0][0])
	}
}

func TestLatchMRRefusalsFileNothing(t *testing.T) {
	cases := []struct {
		name, strategy, ref, want string
		mr                        *forge.MR
		readErr                   error
	}{
		{"local strategy", "local", "!1", "needs land_strategy=gitlab", openMR, nil},
		{"push strategy", "push", "!1", "needs land_strategy=gitlab (this Workspace is push)", openMR, nil},
		{"closed", "gitlab", "!1", "ns/p!1 is closed", &forge.MR{State: forge.StateClosed}, nil},
		{"read failure", "gitlab", "!1", "latch mr !1: forge: not found; ", nil, forge.ErrNotFound},
		{"wrong host", "gitlab", "https://x.example.com/a/-/merge_requests/1", "x.example.com", openMR, nil},
		{"malformed", "gitlab", "nope", "not an MR URL", openMR, nil},
	}
	for _, c := range cases {
		f, _ := mrWorkspace(t, c.strategy, c.mr, c.readErr)
		err := runLatchMR([]string{c.ref, "--blocks", "mc-a"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), c.want) || len(f.filed()) != 0 || len(f.edges()) != 0 {
			t.Errorf("%s: err %v filed %v edges %v", c.name, err, f.filed(), f.edges())
		}
	}
	f, _ := mrWorkspace(t, "gitlab", openMR, nil)
	f.drop("mc-b")
	if err := runLatchMR([]string{"!1", "--blocks", "mc-a", "--blocks", "mc-b"}, io.Discard); err == nil || len(f.filed()) != 0 {
		t.Errorf("missing bead: err %v filed %v", err, f.filed())
	}
	for _, argv := range [][]string{{}, {"!1"}, {"--blocks", "mc-a"}} {
		if err := runLatchMR(argv, io.Discard); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("runLatchMR(%v) = %v, want usage", argv, err)
		}
	}
}

func TestLatchMRAlreadyMergedFilesNothingAndSucceeds(t *testing.T) {
	f, _ := mrWorkspace(t, "gitlab", &forge.MR{State: forge.StateMerged}, nil)
	var out strings.Builder
	if err := runLatchMR([]string{"a/b!7", "--blocks", "mc-a"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a/b!7 is already merged; no latch filed\n" || len(f.filed()) != 0 || len(f.edges()) != 0 {
		t.Errorf("out %q filed %v edges %v", out.String(), f.filed(), f.edges())
	}
}

func TestLatchMRRerunAddsOnlyMissingEdgesAndDraftedByIsParentless(t *testing.T) {
	f, _ := mrWorkspace(t, "gitlab", openMR, nil)
	f.existingLatch("gitlab-mr-latch-gl.example.com/ns/p!7", "mc-a")
	var out strings.Builder
	if err := runLatchMR([]string{"!7", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(f.filed()) != 0 || !slices.Equal(f.edges(), [][2]string{{"mc-a", "mc-old"}, {"mc-b", "mc-old"}}) || out.String() != "mc-old\n" {
		t.Errorf("filed %v edges %v out %q", f.filed(), f.edges(), out.String())
	}
	f, _ = mrWorkspace(t, "gitlab", openMR, nil)
	if err := runLatchMR([]string{"!7", "--blocks", "mc-a", "--drafted-by", "mc-me"}, io.Discard); err != nil || f.filed()[0][3] != "mc-me" {
		t.Errorf("err %v filed %q", err, f.filed())
	}
}

// deployWorkspace is mrWorkspace plus stubs for the deploy-reach Forge reads. envs
// maps an environment name to its id; deployed is the environment's latest
// successful deployment sha; ancestors lists the "landed" shas the Forge says are
// contained. reads logs every GitLab read made after the MR read.
type deployFake struct {
	*latchFake
	envs       map[string]int
	deployed   string
	landed     string
	unnamed    *forge.UnnamedLanding
	contained  bool
	readErr    error
	reads      []string
	mrReadsCnt *[]string
}

func deployWorkspace(t *testing.T, mr *forge.MR) *deployFake {
	t.Helper()
	f, mrReads := mrWorkspace(t, "gitlab", mr, nil)
	d := &deployFake{latchFake: f, envs: map[string]int{"prod": 12, "dev": 3}, deployed: "dep1", landed: "land1", mrReadsCnt: mrReads}
	oE, oD, oL, oC := environmentID, deployedSHA, landedCommit, deployContains
	t.Cleanup(func() { environmentID, deployedSHA, landedCommit, deployContains = oE, oD, oL, oC })
	environmentID = func(p forge.Project, name string) (int, bool, error) {
		d.reads = append(d.reads, "env-by-name "+name)
		id, ok := d.envs[name]
		return id, ok, d.readErr
	}
	deployedSHA = func(p forge.Project, id int) (string, error) {
		d.reads = append(d.reads, fmt.Sprintf("env %d", id))
		return d.deployed, d.readErr
	}
	landedCommit = func(p forge.Project, m *forge.MR) (string, *forge.UnnamedLanding, error) {
		d.reads = append(d.reads, "landed")
		return d.landed, d.unnamed, d.readErr
	}
	deployContains = func(p forge.Project, landed, deployed string) (bool, error) {
		d.reads = append(d.reads, "contains")
		return d.contained, d.readErr
	}
	return d
}

var mergedMR = &forge.MR{State: forge.StateMerged, Title: "Add thing", WebURL: "https://gl.example.com/a/b/-/merge_requests/7", SHA: "abcdef1234567890", TargetBranch: "main"}

func TestLatchMRDeployReachFilesTitleBodyAndRefExactly(t *testing.T) {
	d := deployWorkspace(t, openMR)
	var out strings.Builder
	if err := runLatchMR([]string{"a/b!7", "--until", "deployed:prod", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	wantBody := "Watches: mr gl.example.com/a/b!7 deployed:prod\nEnvironment: 12\nhttps://gl.example.com/a/b/-/merge_requests/7\n\nAdd thing"
	if len(d.filed()) != 1 || d.filed()[0] != [4]string{"MR a/b!7 is in prod", wantBody, "gitlab-mr-latch-gl.example.com/a/b!7@deployed:prod", ""} {
		t.Errorf("filed = %q", d.filed())
	}
	if !slices.Equal(d.filedBlocks()[0], []string{"mc-a", "mc-b"}) || d.laidEdges() != 0 || out.String() != "bdct-1\n" {
		t.Errorf("blocks %v edges %v out %q", d.filedBlocks(), d.edges(), out.String())
	}
	// writer and parser agree
	sys, item, cond, err := brook.Watches(d.filed()[0][1])
	if err != nil || sys != "mr" || item != "gl.example.com/a/b!7" || cond != "deployed:prod" {
		t.Errorf("Watches = %q %q %q %v", sys, item, cond, err)
	}
	// open MR: no landed-commit, deployment or containment read
	if !slices.Equal(d.reads, []string{"env-by-name prod"}) {
		t.Errorf("reads = %v", d.reads)
	}
}

func TestLatchMRDefaultAndExplicitMergedAreByteIdentical(t *testing.T) {
	for _, argv := range [][]string{{"a/b!7", "--blocks", "mc-a"}, {"a/b!7", "--until", "merged", "--blocks", "mc-a"}} {
		d := deployWorkspace(t, openMR)
		if err := runLatchMR(argv, io.Discard); err != nil {
			t.Fatal(err)
		}
		wantBody := "Watches: mr gl.example.com/a/b!7\nhttps://gl.example.com/a/b/-/merge_requests/7\n\nAdd thing"
		if len(d.filed()) != 1 || d.filed()[0] != [4]string{"MR a/b!7 is merged", wantBody, "gitlab-mr-latch-gl.example.com/a/b!7", ""} || len(d.reads) != 0 {
			t.Errorf("%v: filed %q reads %v", argv, d.filed(), d.reads)
		}
	}
}

func TestLatchMRBadUntilIsRefusedWithUsageAndNoGitLabRead(t *testing.T) {
	for _, until := range []string{"deployed:", "later", "Merged", "deployed"} {
		d := deployWorkspace(t, openMR)
		err := runLatchMR([]string{"a/b!7", "--until", until, "--blocks", "mc-a"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "usage") || !strings.Contains(err.Error(), "--until") || len(*d.mrReadsCnt) != 0 || len(d.reads) != 0 || len(d.filed()) != 0 {
			t.Errorf("--until %q: err %v mr reads %v reads %v filed %v", until, err, *d.mrReadsCnt, d.reads, d.filed())
		}
	}
	d := deployWorkspace(t, openMR)
	err := runLatchMR([]string{"a/b!7", "--until", "deployed:my env", "--blocks", "mc-a"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "whitespace") || len(*d.mrReadsCnt) != 0 || len(d.filed()) != 0 {
		t.Errorf("whitespace env: err %v mr reads %v filed %v", err, *d.mrReadsCnt, d.filed())
	}
}

func TestLatchMRDeployReachRefusals(t *testing.T) {
	cases := []struct {
		name string
		mr   *forge.MR
		set  func(*deployFake)
		want string
	}{
		{"closed unmerged", &forge.MR{State: forge.StateClosed}, nil, "ns/p!7 is closed, not merged"},
		{"unknown environment", openMR, func(d *deployFake) { d.envs = nil }, `no environment "prod" in project ns/p`},
		{"environment read fails", openMR, func(d *deployFake) { d.readErr = errors.New("boom") }, "boom"},
		{"landed commit read fails", mergedMR, func(d *deployFake) { d.readErr = errors.New("boom"); d.envs = map[string]int{"prod": 1} }, "boom"},
		{"landed commit read 404", mergedMR, func(d *deployFake) { d.readErr = forge.ErrNoCommonAncestor; d.envs = map[string]int{"prod": 1} }, "no common ancestor"},
		{"landed commit unnameable", mergedMR, func(d *deployFake) {
			d.unnamed = &forge.UnnamedLanding{HeadSHA: "abcdef1234567890", TargetBranch: "main"}
		},
			"mr ns/p!7 was fast-forward merged without a squash or merge commit, and its head abcdef12 is not on main"},
	}
	for _, c := range cases {
		d := deployWorkspace(t, c.mr)
		if c.set != nil {
			c.set(d)
		}
		err := runLatchMR([]string{"!7", "--until", "deployed:prod", "--blocks", "mc-a"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), c.want) || len(d.filed()) != 0 || len(d.edges()) != 0 {
			t.Errorf("%s: err %v filed %v edges %v", c.name, err, d.filed(), d.edges())
		}
	}
	// a failed containment or deployment read files nothing either
	for _, name := range []string{"contains", "env"} {
		d := deployWorkspace(t, mergedMR)
		if name == "contains" {
			deployContains = func(forge.Project, string, string) (bool, error) { return false, forge.ErrUnknownRef }
		} else {
			deployedSHA = func(forge.Project, int) (string, error) { return "", forge.ErrNotFound }
		}
		if err := runLatchMR([]string{"!7", "--until", "deployed:prod", "--blocks", "mc-a"}, io.Discard); err == nil || len(d.filed()) != 0 {
			t.Errorf("%s read failure: err %v filed %v", name, err, d.filed())
		}
	}
}

func TestLatchMRDeployReachAlreadyContainedFilesNothingAndSucceeds(t *testing.T) {
	d := deployWorkspace(t, mergedMR)
	d.contained = true
	var out strings.Builder
	if err := runLatchMR([]string{"a/b!7", "--until", "deployed:prod", "--blocks", "mc-a"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a/b!7 already in prod; no latch filed\n" || len(d.filed()) != 0 || len(d.edges()) != 0 {
		t.Errorf("out %q filed %v edges %v", out.String(), d.filed(), d.edges())
	}
}

func TestLatchMRDeployReachMergedNotContainedFiles(t *testing.T) {
	for name, set := range map[string]func(*deployFake){
		"not contained":            func(d *deployFake) { d.contained = false },
		"no successful deployment": func(d *deployFake) { d.deployed = ""; d.contained = true },
	} {
		d := deployWorkspace(t, mergedMR)
		set(d)
		if err := runLatchMR([]string{"a/b!7", "--until", "deployed:prod", "--blocks", "mc-a"}, io.Discard); err != nil || len(d.filed()) != 1 {
			t.Errorf("%s: err %v filed %v", name, err, d.filed())
		}
	}
}

func TestLatchMRDeployReachRerunReusesAndAddsOnlyMissingEdges(t *testing.T) {
	d := deployWorkspace(t, openMR)
	d.existingLatch("gitlab-mr-latch-gl.example.com/ns/p!7@deployed:prod", "mc-a")
	var out strings.Builder
	if err := runLatchMR([]string{"!7", "--until", "deployed:prod", "--blocks", "mc-a", "--blocks", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(d.filed()) != 0 || !slices.Equal(d.edges(), [][2]string{{"mc-a", "mc-old"}, {"mc-b", "mc-old"}}) || out.String() != "mc-old\n" {
		t.Errorf("filed %v edges %v out %q", d.filed(), d.edges(), out.String())
	}
}

// Dedup is an exact ref match: merged and deploy-reach, and two environments, ask for distinct refs.
func TestLatchMRDeployReachDoesNotDedupAgainstMergedOrOtherEnvironments(t *testing.T) {
	d := deployWorkspace(t, openMR)
	for _, argv := range [][]string{
		{"a/b!7", "--blocks", "mc-a"},
		{"a/b!7", "--until", "deployed:dev", "--blocks", "mc-a"},
		{"a/b!7", "--until", "deployed:prod", "--blocks", "mc-a"},
	} {
		if err := runLatchMR(argv, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, l := range d.filed() {
		got = append(got, l[2])
	}
	want := []string{"gitlab-mr-latch-gl.example.com/a/b!7", "gitlab-mr-latch-gl.example.com/a/b!7@deployed:dev", "gitlab-mr-latch-gl.example.com/a/b!7@deployed:prod"}
	if !slices.Equal(got, want) {
		t.Errorf("filed refs = %v, want %v", got, want)
	}
}

func TestLatchMRDeployReachDraftedByFilesADraft(t *testing.T) {
	d := deployWorkspace(t, openMR)
	if err := runLatchMR([]string{"!7", "--until", "deployed:prod", "--blocks", "mc-a", "--drafted-by", "mc-me"}, io.Discard); err != nil || d.filed()[0][3] != "mc-me" {
		t.Errorf("err %v filed %q", err, d.filed())
	}
}

// bead-detail's failures go to stderr with a non-zero exit and nothing on stdout.
func TestBeadDetailBadWidthFailsOnStderr(t *testing.T) {
	for _, w := range []string{"wide", "0"} {
		var out, errw strings.Builder
		if code := beadDetail("mc-x", w, &out, &errw); code == 0 || out.Len() != 0 || !strings.Contains(errw.String(), "bead-detail:") {
			t.Errorf("width %q: code %d, stdout %q, stderr %q", w, code, out.String(), errw.String())
		}
	}
}

// `mugicrew rebase` exit codes and stdout: refusals exit 1 and print to stderr; the
// idempotent outcomes exit 0.
func TestRunRebaseExitCodes(t *testing.T) {
	t.Setenv(eventlog.EffortEnv, "")
	t.Setenv("MUGICREW_HITL_PANE", "")
	old := rebaseSeams
	t.Cleanup(func() { rebaseSeams = old })
	rebaseSeams = rebase.Seams{
		Repo:       func(bd.Bead) (git.Repo, string) { return "", "" },
		Strategy:   func() (string, error) { return git.LandStrategyLocal, nil },
		HasBranch:  func(git.Repo, string) bool { return true },
		Landed:     func(git.Repo, string) (bool, error) { return false, nil },
		Base:       func(git.Repo) (string, error) { return "b4se", nil },
		Head:       func(git.Repo, string) (string, error) { return "t1p", nil },
		IsAncestor: func(_ git.Repo, a, _ string) bool { return false },
	}
	f := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"}) // mc-gone is unseeded
	f.FailOn("Show", "mc-down", errors.New("dolt unreachable"))
	for _, tc := range []struct {
		argv     []string
		code     int
		out, err string
	}{
		{[]string{"mc-c"}, 0, "filed: ", ""},
		{[]string{"mc-gone"}, 1, "", "refused"},
		{[]string{"mc-down"}, 1, "", "rebase:"},
		{nil, 1, "", "usage"},
	} {
		var o, e strings.Builder
		if code := runRebase(tc.argv, &o, &e); code != tc.code || !strings.Contains(o.String(), tc.out) || !strings.Contains(e.String(), tc.err) {
			t.Errorf("%v: code %d out %q err %q", tc.argv, code, o.String(), e.String())
		}
		if tc.argv != nil && tc.argv[0] == "mc-down" && strings.Contains(e.String(), "refused") {
			t.Errorf("infra error reported as refusal: %q", e.String())
		}
	}
	rebaseSeams.IsAncestor = func(git.Repo, string, string) bool { return true }
	var o, e strings.Builder
	if code := runRebase([]string{"mc-c"}, &o, &e); code != 0 || o.String() != "already on mainline: b4se\n" {
		t.Errorf("already on mainline: code %d out %q", code, o.String())
	}
}

// A crewmate session (effort env or HITL pane) is refused before the argument count is
// read and never reaches the filing seam.
func TestRunRebaseRefusesCrewmate(t *testing.T) {
	old := rebaseSeams
	t.Cleanup(func() { rebaseSeams = old })
	rebaseSeams = rebase.Seams{}
	f := bdtest.New(t, bd.Bead{ID: "mc-c", Kind: contract.KindChart, Status: "open"})
	for _, env := range []string{eventlog.EffortEnv, "MUGICREW_HITL_PANE"} {
		for _, argv := range [][]string{{"mc-c"}, nil, {"a", "b"}} {
			t.Setenv(eventlog.EffortEnv, "")
			t.Setenv("MUGICREW_HITL_PANE", "")
			t.Setenv(env, "x,y")
			var o, e strings.Builder
			code := runRebase(argv, &o, &e)
			if code != 1 || o.String() != "" || strings.Count(e.String(), "\n") != 1 ||
				!strings.Contains(e.String(), "human-only") || !strings.Contains(e.String(), "ADR 0262") ||
				!strings.Contains(e.String(), "r row") || !strings.Contains(e.String(), "offshoot Signal") {
				t.Errorf("%s %v: code %d out %q err %q", env, argv, code, o.String(), e.String())
			}
		}
	}
	if i := f.CallIndex(func(c string) bool { return strings.HasPrefix(c, "Show") }); i >= 0 {
		t.Errorf("Show reached by a crewmate refusal: %v", f.Calls())
	}
}

// loop restart (ADR 0289 §5, ADR 0288 §5): the lock pre-states refuse or report
// without a signal; otherwise SIGUSR2 goes through restartLoop and the holder's
// events after it, scripted here, decide the outcome.
func TestRunLoopRestart(t *testing.T) {
	const rev, next = "abc1234000000000000000000000000000000000", "def5678000000000000000000000000000000000"
	origSig, origWait := restartLoop, forceWait
	t.Cleanup(func() { restartLoop, forceWait = origSig, origWait })
	pid := os.Getpid()
	setup := func(t *testing.T, st looplock.Status) (path, common string, lk *looplock.Lock) {
		common, path = t.TempDir(), filepath.Join(t.TempDir(), "mugicrew-loop.lock")
		if err := os.MkdirAll(filepath.Join(common, "mugicrew"), 0o755); err != nil {
			t.Fatal(err)
		}
		lk, err := looplock.Acquire(path, rev, "/nix/store/x-mugicrew/bin/mugicrew", "")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lk.Close() })
		lk.Write(st)
		return path, common, lk
	}
	emit := func(common string, evs ...map[string]any) {
		f, err := os.OpenFile(filepath.Join(common, "mugicrew", "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		for _, ev := range evs {
			b, _ := json.Marshal(ev)
			f.Write(append(b, '\n'))
		}
	}
	ev := func(pid int, msg string, kv ...any) map[string]any {
		m := map[string]any{"time": time.Now().Format(time.RFC3339Nano), "level": "INFO", "msg": msg, "pid": pid}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}

	pre := []struct {
		name string
		st   looplock.Status
		off  bool
		out  string // stdout when it succeeds
		err  string
	}{
		{name: "off", off: true, err: "loop is off; loop start runs main's latest build"},
		{name: "installed", st: looplock.Status{State: looplock.On}, err: fmt.Sprintf("loop (pid %d) is not from source; stop and start it to change builds", pid)},
		{name: "stop drain", st: looplock.Status{State: looplock.Draining, Rev: rev}, err: fmt.Sprintf("loop (pid %d) is stopping; loop start cancels the stop drain", pid)},
		{name: "restart drain", st: looplock.Status{State: looplock.Draining, Rev: rev, RestartTo: next, Inflight: []string{"a", "b"}},
			out: fmt.Sprintf("loop is already restarting onto main def5678 (pid %d, 2 in flight)\n", pid)},
	}
	for _, c := range pre {
		t.Run("pre "+c.name, func(t *testing.T) {
			st := c.st
			path, common, lk := setup(t, st)
			if c.name == "installed" { // an installed loop writes no rev
				lk.Close()
				lk, _ = looplock.Acquire(path, "", "/bin/mugicrew", "")
				t.Cleanup(func() { lk.Close() })
				lk.Write(st)
			}
			if c.off {
				lk.Close()
			}
			sent := false
			restartLoop = func(int) error { sent = true; return nil }
			var out strings.Builder
			err := runLoopRestart(path, common, &out)
			if sent || out.String() != c.out || (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
				t.Fatalf("out %q err %v signalled %v; want out %q err %q, no signal", out.String(), err, sent, c.out, c.err)
			}
		})
	}

	outcomes := []struct {
		name   string
		script func(common string) []map[string]any
		out    string
		err    string
	}{
		{"current", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "current")}
		}, "loop is already on main abc1234\n", ""},
		{"restart.current", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "building"), ev(pid, "restart.current", "rev", "def5678abcd")}
		}, "loop is already on main def5678\n", ""},
		{"stopping", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "stopping")}
		}, "", fmt.Sprintf("loop (pid %d) is stopping; loop start cancels the stop drain", pid)},
		{"unsourced", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "unsourced")}
		}, "", fmt.Sprintf("loop (pid %d) is not from source; stop and start it to change builds", pid)},
		{"build failed", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "building"), ev(pid, "build.started"), ev(pid, "build.failed", "rev", next, "err", "boom")}
		}, "", "build of main def5678 failed (see build.failed in events)"},
		{"drain started; other pids ignored", func(string) []map[string]any {
			return []map[string]any{ev(pid+1, "build.failed", "rev", "bad"), ev(pid, "restart.requested", "outcome", "building"), ev(pid+1, "loop.draining", "restart_to", "zzz", "inflight", 9),
				ev(pid, "build.done"), ev(pid, "loop.draining", "restart_to", next, "inflight", 2)}
		}, fmt.Sprintf("loop restarting onto main def5678 (pid %d, 2 in flight)\n", pid), ""},
		{"stop took over", func(string) []map[string]any {
			return []map[string]any{ev(pid, "restart.requested", "outcome", "building"), ev(pid, "loop.draining", "inflight", 1)}
		}, "", fmt.Sprintf("loop (pid %d) is stopping; loop start cancels the stop drain", pid)},
	}
	for _, c := range outcomes {
		t.Run(c.name, func(t *testing.T) {
			path, common, _ := setup(t, looplock.Status{State: looplock.On, Rev: rev})
			emit(common, ev(pid, "restart.requested", "outcome", "stale before the mark"))
			restartLoop = func(p int) error {
				if p != pid {
					t.Errorf("signalled %d, want %d", p, pid)
				}
				emit(common, c.script(common)...)
				return nil
			}
			var out strings.Builder
			err := runLoopRestart(path, common, &out)
			if out.String() != c.out || (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
				t.Fatalf("out %q err %v; want out %q err %q", out.String(), err, c.out, c.err)
			}
		})
	}

	t.Run("no ack is an old build", func(t *testing.T) {
		path, common, _ := setup(t, looplock.Status{State: looplock.On, Rev: rev})
		restartLoop = func(int) error { return nil }
		forceWait = 100 * time.Millisecond
		err := runLoopRestart(path, common, io.Discard)
		if want := fmt.Sprintf("loop (pid %d) did not answer the restart request (an old build); stop and start it", pid); err == nil || err.Error() != want {
			t.Fatalf("err %v; want %q", err, want)
		}
	})
	t.Run("lock released mid-wait", func(t *testing.T) {
		path, common, lk := setup(t, looplock.Status{State: looplock.On, Rev: rev})
		restartLoop = func(int) error {
			emit(common, ev(pid, "restart.requested", "outcome", "building"))
			lk.Close()
			return nil
		}
		forceWait = 50 * time.Millisecond // acked: the build wait is unbounded, only the lock ends it
		err := runLoopRestart(path, common, io.Discard)
		if err == nil || err.Error() != "loop is off; loop start runs main's latest build" {
			t.Fatalf("err %v; want the off line", err)
		}
	})
}

// End to end, loop restart (ADR 0289): an unwatched detached loop stays put on a
// commit to main until `loop restart` signals it; the verb returns with the
// drain-started line, and the loop builds, drains and execs onto the new build on
// the same pid, still unwatched: restart.requested → build.started → build.done →
// loop.draining{restart_to} → loop.restarting → loop.started restarted=true.
func TestLoopRestartVerbEndToEnd(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(file, body string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", file)
		git("commit", "-qm", file)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q", "-b", "main")
	first := commit("src", "v1")
	wt := filepath.Join(t.TempDir(), "wt")
	git("worktree", "add", "-q", "-b", "side", wt)
	t.Chdir(wt)
	fakeBd(t, "", "")
	self, _ := os.Executable()
	fakeNix(t, self)
	origRoot := sourceRoot
	t.Cleanup(func() { sourceRoot = origRoot })
	sourceRoot = repo
	t.Setenv("MUGICREW_TEST_MAIN", "1")
	t.Setenv("MUGICREW_POLL_INTERVAL", "50ms")
	t.Setenv("BEADS_DIR", t.TempDir())
	path, common, err := resolveLoop()
	if err != nil {
		t.Fatal(err)
	}
	if err := runLoopStart(path, common, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	st, _ := looplock.Read(path)
	child, oldBin := st.Pid, st.StorePath
	t.Cleanup(func() {
		if t.Failed() {
			syscall.Kill(child, syscall.SIGKILL)
		}
	})
	if st.Rev != first || st.Watch {
		t.Fatalf("after start: %+v; want unwatched on rev %s", st, first)
	}

	second := commit("src", "v2")
	time.Sleep(300 * time.Millisecond) // unwatched: several ticks pass and nothing restarts
	if st, _ = looplock.Read(path); st.Rev != first {
		t.Fatalf("unwatched loop moved on its own: %+v", st)
	}
	var out strings.Builder
	if err := runLoopRestart(path, common, &out); err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("loop restarting onto main %s (pid %d, 0 in flight)\n", second[:7], child); out.String() != want {
		t.Fatalf("printed %q; want %q", out.String(), want)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if st, _ = looplock.Read(path); st.Rev == second && st.State == looplock.On {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lock never reached rev %s: %+v", second, st)
		}
	}
	if st.Pid != child || st.StorePath == oldBin || st.Watch {
		t.Fatalf("after restart: %+v; want pid %d, a new store bin (was %s), unwatched", st, child, oldBin)
	}
	if err := runLoopStop(path, false, io.Discard); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(common, "mugicrew", "events.jsonl"))
	var seq []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var ev struct {
			Msg       string `json:"msg"`
			Pid       int    `json:"pid"`
			Restarted bool   `json:"restarted"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Pid != child {
			continue
		}
		switch ev.Msg {
		case "restart.requested", "build.started", "build.done", "loop.draining", "loop.restarting", "loop.started":
			seq = append(seq, fmt.Sprintf("%s %v", ev.Msg, ev.Restarted))
		}
	}
	want := []string{"loop.started false", "restart.requested false", "build.started false", "build.done false", "loop.draining false", "loop.restarting false", "loop.started true"}
	if i := slices.Index(seq, "loop.started true"); i >= 0 { // the test's own stop drains after it
		seq = seq[:i+1]
	}
	if !slices.Equal(seq, want) {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(seq, "\n"), strings.Join(want, "\n"))
	}
}

// --discard on `withdraw`, `initiative withdraw` and `initiative cancel` sets
// Opts.Discard; without it a verb that stops for a discard returns its inventory as
// the error and the CLI says nothing closed (Spec mc-5rttm D8).
func TestRunWithdrawDiscardFlag(t *testing.T) {
	oc, ow, osn := cancelInitiative, withdrawChain, initiativeSessions
	t.Cleanup(func() { cancelInitiative, withdrawChain, initiativeSessions = oc, ow, osn })
	initiativeSessions = func() (map[string]session.Info, error) { return nil, nil }
	var got []bool
	record := func(id string, o withdraw.Opts) (withdraw.Result, error) {
		got = append(got, o.Discard)
		return withdraw.Result{}, nil
	}
	cancelInitiative, withdrawChain = record, record
	for _, argv := range [][]string{{"cp"}, {"cp", "--discard"}, {"--discard", "cp"}} {
		if err := runWithdraw(argv); err != nil {
			t.Fatal(err)
		}
	}
	for _, argv := range [][]string{{"withdraw", "cp", "--discard"}, {"cancel", "in", "--why", "w"}, {"cancel", "in", "--discard", "--why", "w"}} {
		if err := runInitiative(argv); err != nil {
			t.Fatal(err)
		}
	}
	if want := []bool{false, true, true, true, false, true}; !slices.Equal(got, want) {
		t.Errorf("Discard = %v, want %v", got, want)
	}
	inv := withdraw.Inventory{Beads: []withdraw.BeadLeftovers{{ID: "b1", Branch: "effort/b1", Unintegrated: 2}}}
	withdrawChain = func(id string, o withdraw.Opts) (withdraw.Result, error) {
		return withdraw.Result{}, &withdraw.DiscardRequiredError{Verb: "withdraw", Target: id, Inventory: inv}
	}
	err := runWithdraw([]string{"cp"})
	if err == nil || !strings.Contains(err.Error(), "effort/b1 (2 unintegrated commits)") || !strings.Contains(err.Error(), "--discard") {
		t.Errorf("err = %v, want the inventory and the flag", err)
	}
}

// The verbs print each kept cleanup item.
func TestPrintKeptItems(t *testing.T) {
	var sb strings.Builder
	printKept(&sb, withdraw.Result{Closed: []string{"h"}, Kept: []withdraw.Item{{Kind: "tree", Bead: "b1", Path: "/tmp/x", Holder: "/home/me/wt"}}})
	if want := "kept tree /tmp/x (b1), held by /home/me/wt\n"; sb.String() != want {
		t.Errorf("output = %q, want %q", sb.String(), want)
	}
}

// A --merge-into keeps its argv position among --pivot and --critique, so "the first
// --critique after it" pairs as it does for a --pivot.
func TestSplitMergeIntoRecordsPosition(t *testing.T) {
	rest, merges, ok := splitMergeInto([]string{"mc-s", "--critique", "a", "--merge-into", "mc-p", "e.md", "--critique", "b"})
	if want := []mergeArg{{pivot: "mc-p", file: "e.md", after: 1}}; !ok || !slices.Equal(merges, want) {
		t.Fatalf("merges = %v ok=%v, want %v", merges, ok, want)
	}
	want := []string{"mc-s", "--critique", "a", "--critique", "b"}
	if !slices.Equal(rest, want) {
		t.Errorf("rest = %q, want %q", rest, want)
	}
}

// The internal position marker is gone: a hand-passed --merge-at is an unknown flag.
func TestReconcileRejectsMergeAtFlag(t *testing.T) {
	err := runReconcile([]string{"mc-s", "--checkpoint", "mc-cp", "--merge-at=1"})
	if err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("err = %v, want the usage error", err)
	}
}

// The withdraw output carries a swept Errand per line, a left-open Errand and each
// land hold released (Spec mc-xw3ez D9).
func TestPrintSweptLines(t *testing.T) {
	var sb strings.Builder
	printSwept(&sb, "tk", withdraw.Result{
		Swept:    []bd.Swept{{Bead: bd.Bead{ID: "t2"}, After: "tk"}},
		Before:   []bd.BeforeClosed{{Bead: bd.Bead{ID: "t1"}, Before: "t2"}},
		LeftOpen: []bd.Held{{Bead: bd.Bead{ID: "t9"}, Before: "cp", Also: []string{"z1", "z2"}}},
		Holds:    []string{"cp2"},
	})
	want := "swept t2 (withdrawn: tk)\nswept t1 (withdrawn: tk; before t2)\nleft open t9: also before z1, z2\nland hold released: cp2\n"
	if sb.String() != want {
		t.Errorf("output = %q, want %q", sb.String(), want)
	}
}

// A Latch withdraw prints the beads it releases.
func TestPrintSweptLatchReleases(t *testing.T) {
	var sb strings.Builder
	printSwept(&sb, "lt", withdraw.Result{LatchReleases: []string{"w1", "w2"}})
	if want := "unblocks: w1 w2\n"; sb.String() != want {
		t.Errorf("output = %q, want %q", sb.String(), want)
	}
}

func TestSplitCarries(t *testing.T) {
	if got := splitCarries(" a, b,,a ,"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("splitCarries = %q, want [a b]", got)
	}
	if got := splitCarries(""); len(got) != 0 {
		t.Errorf("splitCarries(\"\") = %q, want none", got)
	}
}

// loop start refuses over kind:task beads in the parent, before building or
// spawning, so the human sees the doctor-fix error instead of "loop started".
func TestRunLoopStartRefusesLegacyTaskBeads(t *testing.T) {
	common := t.TempDir()
	path := filepath.Join(t.TempDir(), "mugicrew-loop.lock")
	origSpawn := spawnLoop
	t.Cleanup(func() { spawnLoop = origSpawn })
	bdtest.New(t,
		bd.Bead{ID: "ws-a", Status: "open", Labels: []string{"kind:task"}},
		bd.Bead{ID: "ws-b", Status: "closed", Labels: []string{"kind:task"}},
	)
	var spawned *exec.Cmd
	spawnLoop = func(cmd *exec.Cmd) error { spawned = cmd; return errors.New("no exec") }
	_, builds := stubBuild(t, "0123456789abcdef0123456789abcdef01234567", "/nix/store/x-mugicrew/bin/mugicrew", nil)
	err := runLoopStart(path, common, false, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "mugicrew doctor fix") {
		t.Fatalf("start over kind:task beads = %v; want an error naming mugicrew doctor fix", err)
	}
	if spawned != nil || len(*builds) != 0 {
		t.Fatalf("refused start spawned %v, built %v", spawned, *builds)
	}
}

// autoExitTestWorkspace is a git repo whose socket-anchored auto_exit resolution
// the tests below drive: its socket, and a linked worktree of it.
func autoExitTestWorkspace(t *testing.T) (root, sock, linked string) {
	t.Helper()
	root = scratchRepo(t)
	linked = filepath.Join(root, "wt")
	gitIn(t, root, "worktree", "add", "-q", linked, "-b", "side")
	return root, filepath.Join(root, ".git", "mugicrew", "tmux.sock"), linked
}

func writeAutoExit(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("auto_exit = \""+value+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// autoExitAt reads the Workspace's layers from the pane's socket (ADR 0356), whatever
// tree the session runs in: the local layer under the common dir, and the main
// checkout's working-tree shared layer, not a linked worktree's own.
func TestAutoExitAtResolvesFromTheSocket(t *testing.T) {
	root, sock, linked := autoExitTestWorkspace(t)
	t.Chdir(linked) // a deliberately wrong cwd: the linked worktree
	if got := autoExitAt(sock); got != loop.DefaultAutoExit {
		t.Errorf("nothing set = %v, want the default", got)
	}
	writeAutoExit(t, filepath.Join(root, ".mugicrew", "config.toml"), "45s")  // uncommitted, main checkout only
	writeAutoExit(t, filepath.Join(linked, ".mugicrew", "config.toml"), "5m") // the linked tree's own copy
	if got := autoExitAt(sock); got != 45*time.Second {
		t.Errorf("shared layer = %v, want the main checkout's 45s", got)
	}
	// Committed on main after the linked worktree was cut: the linked tree still lacks it.
	gitIn(t, root, "add", ".mugicrew")
	gitIn(t, root, "commit", "-q", "-m", "shared auto_exit")
	if got := autoExitAt(sock); got != 45*time.Second {
		t.Errorf("committed shared layer = %v, want the main checkout's 45s", got)
	}
	writeAutoExit(t, filepath.Join(root, ".git", "mugicrew", "config.toml"), "30s")
	if got := autoExitAt(sock); got != 30*time.Second {
		t.Errorf("local over shared = %v, want 30s", got)
	}
	writeAutoExit(t, filepath.Join(root, ".git", "mugicrew", "config.toml"), "0")
	if got := autoExitAt(sock); got != 0 {
		t.Errorf("off = %v, want 0 (disarm)", got)
	}
}

// A socket whose common dir isn't a git dir, or is gone, is the default, even when
// the process cwd is a Workspace with another value.
func TestAutoExitAtUnresolvableIsDefault(t *testing.T) {
	root, _, _ := autoExitTestWorkspace(t)
	writeAutoExit(t, filepath.Join(root, ".mugicrew", "config.toml"), "45s")
	t.Chdir(root)
	notGit := t.TempDir()
	for _, sock := range []string{
		filepath.Join(notGit, "mugicrew", "tmux.sock"),
		filepath.Join(notGit, "gone", "mugicrew", "tmux.sock"),
	} {
		if got := autoExitAt(sock); got != loop.DefaultAutoExit {
			t.Errorf("autoExitAt(%s) = %v, want the default", sock, got)
		}
	}
}

// The nested-child layout is the one that reproduced the reported symptom: an agent
// that cd'd into a `repo =` child of a host worktree arms from the Workspace's local
// layer, not the child's (which the old cwd walk read, giving the default).
func TestAutoExitAtNestedChildUsesTheWorkspace(t *testing.T) {
	host := nestedHost(t, "child")
	out, err := exec.Command("git", "-C", host, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		t.Fatal(err)
	}
	common := strings.TrimSpace(string(out))
	writeAutoExit(t, filepath.Join(common, "mugicrew", "config.toml"), "30s")
	t.Chdir(filepath.Join(host, "child")) // a deliberately wrong cwd: the nested child repo
	if got := autoExitAt(filepath.Join(common, "mugicrew", "tmux.sock")); got != 30*time.Second {
		t.Errorf("nested child = %v, want the Workspace's 30s", got)
	}
}

// usageRefusals asserts run refuses each malformed argv with the usage line.
func usageRefusals(t *testing.T, name, usage string, run func([]string, io.Writer) error, argvs [][]string) {
	t.Helper()
	for _, argv := range argvs {
		err := run(argv, io.Discard)
		if err == nil || !strings.Contains(err.Error(), usage) {
			t.Errorf("%s(%v) = %v, want the usage line", name, argv, err)
		}
	}
}

// `mugicrew duplicate <dup> <original>` closes the duplicate duplicate: <original> with
// the supersedes edge, and refuses a malformed line, dup == original and an unknown
// original with the graph untouched.
func TestRunDuplicate(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "mc-a", Status: "open", Kind: contract.KindSignal},
		bd.Bead{ID: "mc-b", Status: "open", Kind: contract.KindSignal},
	)
	usageRefusals(t, "runDuplicate", "usage: mugicrew duplicate <dup> <original>", runDuplicate,
		[][]string{nil, {"mc-a"}, {"mc-a", "mc-b", "mc-c"}, {"mc-a", ""}})
	if err := runDuplicate([]string{"mc-a", "mc-a"}, io.Discard); err == nil {
		t.Error("dup == original accepted")
	}
	if err := runDuplicate([]string{"mc-a", "mc-typo"}, io.Discard); err == nil {
		t.Error("unknown original accepted")
	}
	if f.Bead("mc-a").Status != "open" || heldType(t, f, "mc-a", "mc-b") != "" {
		t.Fatal("a refusal wrote")
	}
	if err := runDuplicate([]string{"mc-a", "mc-b"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if b := f.Bead("mc-a"); b.Status != "closed" || b.CloseReason != "duplicate: mc-b" {
		t.Errorf("mc-a = %s %q, want closed duplicate: mc-b", b.Status, b.CloseReason)
	}
	if got := heldType(t, f, "mc-a", "mc-b"); got != "supersedes" {
		t.Errorf("mc-a → mc-b = %q, want supersedes", got)
	}
}

// A duplicate carries its ordering onto the original's live head and then retires; a
// failed carry or live-head read leaves it open; an ended chain and a closed duplicate
// retire without a carry. Asserted on the graph's end state.
func TestRunDuplicateCarries(t *testing.T) {
	seed := func(t *testing.T, dStatus, oStatus string) *bdtest.Fake {
		return bdtest.New(t,
			bd.Bead{ID: "mc-d", Status: dStatus, Kind: contract.KindSignal},
			bd.Bead{ID: "mc-o", Status: oStatus, Kind: contract.KindSignal},
			bd.Bead{ID: "mc-x", Status: "open", BlockedBy: []string{"mc-d"}},
			bd.Bead{ID: "mc-y", Status: "open", BlockedBy: []string{"mc-d"}},
		)
	}
	run := func() (string, error) {
		var buf strings.Builder
		err := runDuplicate([]string{"mc-d", "mc-o"}, &buf)
		return buf.String(), err
	}
	t.Run("carried then retired", func(t *testing.T) {
		f := seed(t, "open", "open")
		out, err := run()
		if err != nil {
			t.Fatal(err)
		}
		if want := "duplicate mc-d: closed duplicate of mc-o\ncarried 2 onto mc-o\n"; out != want {
			t.Errorf("out = %q, want %q", out, want)
		}
		for _, id := range []string{"mc-x", "mc-y"} {
			if got := heldType(t, f, id, "mc-o"); got != "blocks" {
				t.Errorf("%s → mc-o = %q, want blocks", id, got)
			}
		}
		if f.Bead("mc-d").Status != "closed" || heldType(t, f, "mc-d", "mc-o") != "supersedes" {
			t.Error("duplicate not retired")
		}
	})
	t.Run("a failed carry retires nothing", func(t *testing.T) {
		f := seed(t, "open", "open")
		f.FailOn("AddEdge", "*", errors.New("boom"))
		if _, err := run(); err == nil {
			t.Error("carry error swallowed")
		}
		if f.Bead("mc-d").Status == "closed" || heldType(t, f, "mc-d", "mc-o") != "" {
			t.Error("duplicate retired after a failed carry")
		}
	})
	t.Run("an ended chain releases and retires", func(t *testing.T) {
		f := seed(t, "open", "closed")
		out, err := run()
		if err != nil {
			t.Fatal(err)
		}
		if want := "duplicate mc-d: closed duplicate of mc-o\nchain of mc-o ended: released 2\n"; out != want {
			t.Errorf("out = %q, want %q", out, want)
		}
		if heldType(t, f, "mc-x", "mc-o") != "" || f.Bead("mc-d").Status != "closed" {
			t.Error("ended chain carried or left open")
		}
	})
	t.Run("a closed duplicate only retires", func(t *testing.T) {
		f := seed(t, "closed", "open")
		out, err := run()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "carried") || heldType(t, f, "mc-x", "mc-o") != "" {
			t.Errorf("closed duplicate carried: %q", out)
		}
		if heldType(t, f, "mc-d", "mc-o") != "supersedes" {
			t.Error("supersedes edge missing")
		}
	})
}

// `mugicrew obsolete <bead> --by <decider>` closes the defog bead obsolete: <decider>
// and prints one line; a malformed line or unknown decider writes nothing.
func TestRunObsolete(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "mc-a", Status: "open", Kind: contract.KindGrilling},
		bd.Bead{ID: "mc-b", Status: "open", Kind: contract.KindGrilling},
	)
	usageRefusals(t, "runObsolete", "usage: mugicrew obsolete <bead> --by <decider>", runObsolete,
		[][]string{nil, {"mc-a"}, {"mc-a", "--by"}, {"mc-a", "mc-b"}, {"mc-a", "--with", "mc-b"}, {"mc-a", "--by", ""}, {"", "--by", "mc-b"}, {"mc-a", "--by", "mc-b", "x"}})
	if err := runObsolete([]string{"mc-a", "--by", "mc-typo"}, io.Discard); err == nil {
		t.Error("door error swallowed")
	}
	if f.Bead("mc-a").Status != "open" {
		t.Fatal("a refusal wrote")
	}
	var out strings.Builder
	if err := runObsolete([]string{"mc-a", "--by", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "obsolete mc-a: closed, made moot by mc-b\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
	if b := f.Bead("mc-a"); b.Status != "closed" || b.CloseReason != "obsolete: mc-b" {
		t.Errorf("mc-a = %s %q, want closed obsolete: mc-b", b.Status, b.CloseReason)
	}
}

// `mugicrew supersede <bead> --with <new>` closes the defog bead superseded: <new> with
// the supersedes edge and prints one line; a malformed line or unknown <new> writes
// nothing.
func TestRunSupersede(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "mc-a", Status: "open", Kind: contract.KindGrilling},
		bd.Bead{ID: "mc-b", Status: "open", Kind: contract.KindGrilling},
	)
	usageRefusals(t, "runSupersede", "usage: mugicrew supersede <bead> --with <new>", runSupersede,
		[][]string{nil, {"mc-a"}, {"mc-a", "--with"}, {"mc-a", "mc-b"}, {"mc-a", "--by", "mc-b"}, {"mc-a", "--with", ""}, {"", "--with", "mc-b"}, {"mc-a", "--with", "mc-b", "x"}})
	if err := runSupersede([]string{"mc-a", "--with", "mc-typo"}, io.Discard); err == nil {
		t.Error("door error swallowed")
	}
	if f.Bead("mc-a").Status != "open" {
		t.Fatal("a refusal wrote")
	}
	var out strings.Builder
	if err := runSupersede([]string{"mc-a", "--with", "mc-b"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "superseded mc-a: closed, replaced by mc-b\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
	if b := f.Bead("mc-a"); b.Status != "closed" || b.CloseReason != "superseded: mc-b" {
		t.Errorf("mc-a = %s %q", b.Status, b.CloseReason)
	}
	if heldType(t, f, "mc-a", "mc-b") != "supersedes" {
		t.Error("supersedes edge missing")
	}
}

// backgroundGraceAt resolves from the pane's socket as autoExitAt does (ADR 0356,
// ADR 0447 §5): the layers of the Workspace the socket names, whatever the cwd, and
// an unresolvable root is the 5m default.
func TestBackgroundGraceAtResolvesFromTheSocket(t *testing.T) {
	root, sock, linked := autoExitTestWorkspace(t)
	t.Chdir(linked)
	if got := backgroundGraceAt(sock); got != 5*time.Minute {
		t.Errorf("nothing set = %v, want 5m", got)
	}
	write := func(path, v string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("background_grace = \""+v+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".mugicrew", "config.toml"), "2m")
	write(filepath.Join(linked, ".mugicrew", "config.toml"), "9m") // the linked tree's own copy
	if got := backgroundGraceAt(sock); got != 2*time.Minute {
		t.Errorf("shared layer = %v, want the main checkout's 2m", got)
	}
	write(filepath.Join(root, ".git", "mugicrew", "config.toml"), "0")
	if got := backgroundGraceAt(sock); got != 0 {
		t.Errorf("local off = %v, want 0", got)
	}
	notGit := t.TempDir()
	if got := backgroundGraceAt(filepath.Join(notGit, "mugicrew", "tmux.sock")); got != 5*time.Minute {
		t.Errorf("unresolvable = %v, want 5m", got)
	}
}

// A hand-run reconcile of a bead under a Checkpoint another Device stamped, and a hand-run
// integrate of its effort, refuse with the one line before writing; this Device's stamp and
// a graph without a sync remote do not.
func TestHandRunVerbsForeignDeviceStamp(t *testing.T) {
	for _, c := range []struct {
		name, stamp string
		sync, deny  bool
	}{{"other", "other", true, true}, {"mine", "here", true, false}, {"no remote", "other", false, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(bd.PinSyncRemote(c.sync))
			cp := slices.Clone(nestedBuild)
			cp[1].Labels = []string{"kind:checkpoint", "device:" + c.stamp}
			host := nestedHost(t, "child")
			f := bdtest.New(t, cp...)
			t.Cleanup(bd.PinActor("me@here"))
			before := len(f.Calls())
			if c.deny { // a passing reconcile would launch a crewmate, so only the refusal runs here
				err := runReconcile([]string{"b1"})
				if err == nil || !strings.Contains(err.Error(), "branch on Device other") {
					t.Errorf("reconcile err = %v, want the refusal", err)
				}
				for _, call := range f.Calls()[before:] {
					if !strings.HasPrefix(strings.ToLower(call), "show") {
						t.Errorf("a refused reconcile ran bd %v", call)
					}
				}
			}
			rc := runIntegrate(nil)
			tip, _ := exec.Command("git", "-C", filepath.Join(host, "child"), "rev-list", "--count", "checkpoint/cp").Output()
			if c.deny && rc != session.ExitOffPin { // a refusal that will not clear is not a transient 1
				t.Errorf("integrate rc = %d, want %d", rc, session.ExitOffPin)
			}
			if c.deny && strings.TrimSpace(string(tip)) != "1" {
				t.Errorf("a refused integrate moved checkpoint/cp: %s commits", tip)
			}
			if !c.deny && rc != 0 {
				t.Errorf("integrate rc = %d, want 0", rc)
			}
		})
	}
}

// A Build withdraw's flags reach Opts; --fr and --no-fr exclude each other and every
// flag needs its value (Spec mc-3cnhf.86 FR 6, 7).
func TestRunWithdrawBuildFlags(t *testing.T) {
	ow, osn := withdrawChain, initiativeSessions
	t.Cleanup(func() { withdrawChain, initiativeSessions = ow, osn })
	initiativeSessions = func() (map[string]session.Info, error) { return nil, nil }
	var got withdraw.Opts
	var target string
	withdrawChain = func(id string, o withdraw.Opts) (withdraw.Result, error) {
		target, got = id, o
		return withdraw.Result{Closed: []string{id}, BuildReleases: []string{"b2"}}, nil
	}
	if err := runWithdraw([]string{"b1", "--no-fr", "--why", "redundant", "--discard"}); err != nil {
		t.Fatal(err)
	}
	if target != "b1" || !got.NoFR || got.Why != "redundant" || !got.Discard || len(got.FRs) != 0 {
		t.Errorf("target %s opts %+v", target, got)
	}
	if err := runWithdraw([]string{"b1", "--fr", "2", "--fr", "5", "--why", "w"}); err != nil || !slices.Equal(got.FRs, []int{2, 5}) || got.NoFR {
		t.Errorf("err %v opts %+v", err, got)
	}
	if err := runWithdraw([]string{"b1", "b2", "b3", "--no-fr", "--why", "w"}); err != nil || !slices.Equal(got.Also, []string{"b2", "b3"}) {
		t.Errorf("err %v opts %+v", err, got)
	}
	target = ""
	for _, argv := range [][]string{
		{"b1", "--no-fr", "--fr", "1", "--why", "w"},
		{"b1", "--no-fr", "--why"},
		{"b1", "--fr", "x", "--why", "w"},
		{"b1", "--bogus"},
		{"b1", "", "--no-fr", "--why", "w"},
		{"--no-fr", "--why", "w"},
	} {
		if err := runWithdraw(argv); err == nil || target != "" {
			t.Errorf("%v: err %v, called %q", argv, err, target)
		}
	}
}

func TestPrintSweptNamesReleasedBuilds(t *testing.T) {
	var sb strings.Builder
	printSwept(&sb, "b1", withdraw.Result{BuildReleases: []string{"b2", "b3"}})
	if want := "released: b2 b3\n"; sb.String() != want {
		t.Errorf("output = %q, want %q", sb.String(), want)
	}
}

func TestPrintSweptNamesReleasedErrandsDistinctly(t *testing.T) {
	var sb strings.Builder
	printSwept(&sb, "b1", withdraw.Result{BuildReleases: []string{"b2"}, ErrandReleases: []string{"er"}})
	if got := sb.String(); !strings.Contains(got, "released: b2\n") || !strings.Contains(got, "released Errands (work dropped, left open: withdraw each too if unwanted): er\n") {
		t.Errorf("output = %q", got)
	}
}

// A Build withdraw's success output lists the Amendments it wrote.
func TestPrintSweptListsAmendments(t *testing.T) {
	var sb strings.Builder
	printSwept(&sb, "b1", withdraw.Result{Amendments: []string{"AMENDMENT (b1): FR 1 — dropped: w"}})
	if !strings.Contains(sb.String(), "amended: AMENDMENT (b1): FR 1 — dropped: w") {
		t.Errorf("output = %q", sb.String())
	}
}

// A CLI triage holds the bead's session lock across the exec and releases it on
// return, with the launch lock already dropped (Spec D7).
func TestRunInteractiveHoldsSessionLockAcrossExec(t *testing.T) {
	stubCommonDir(t)
	origExec := interactiveExec
	defer func() { interactiveExec = origExec }()
	noDrafts(t)
	var sessionHeld, launchHeld bool
	interactiveExec = func(*exec.Cmd) error {
		sessionHeld, launchHeld = launchlock.SessionHeld("sig1"), launchlock.Held("sig1")
		return nil
	}
	ac := contract.AgentCommand{Argv: []string{"claude"}}
	if err := runInteractive(ac, cwdAt("/repo"), bd.Bead{ID: "sig1", Kind: contract.KindSignal}, ""); err != nil {
		t.Fatal(err)
	}
	if !sessionHeld || launchHeld {
		t.Errorf("during exec: session lock held=%v, launch lock held=%v; want true, false", sessionHeld, launchHeld)
	}
	if launchlock.SessionHeld("sig1") {
		t.Error("session lock still held after runInteractive returned")
	}
}

// `mugicrew recover <id>` on a Signal or Initiative another Device holds with no session
// prints the confirmation and a [y/N]; only y or yes releases (Spec mc-wuaek.26 D5).
func TestRunRecoverReleasesAnotherDevicesClaimAfterYes(t *testing.T) {
	oa, orl, orb, oin := assessRelease, releaseAssessed, recoverBead, recoverIn
	t.Cleanup(func() { assessRelease, releaseAssessed, recoverBead, recoverIn = oa, orl, orb, oin })
	recoverBead = func(id string, _ chopper.Opts) (chopper.Report, error) {
		t.Errorf("recover ran the same-actor path for %s", id)
		return chopper.Report{}, nil
	}
	offer := &chopper.ReleaseAssessment{Bead: bd.Bead{ID: "mc-s"}, Holder: "a@desk", Device: "desk", Offer: true,
		Reading: peerliveness.Result{State: peerliveness.NoSession, Device: "desk", Age: 3 * time.Minute, HasRecord: true},
		Charts:  []string{"chart/mc-d on desk"}, Lose: []string{"mc-h"}}
	assessRelease = func(string) (*chopper.ReleaseAssessment, error) { return offer, nil }
	released := 0
	releaseAssessed = func(*chopper.ReleaseAssessment) (chopper.Report, error) {
		released++
		return chopper.Report{Lines: []string{"released from desk", "deleted Drafts mc-d"}}, nil
	}
	for _, c := range []struct {
		in   string
		code int
	}{{"n\n", 1}, {"\n", 1}, {"", 1}, {"y\n", 0}, {"YES\n", 0}} {
		recoverIn = strings.NewReader(c.in)
		before := released
		var out, errw bytes.Buffer
		code := runRecover([]string{"mc-s"}, &out, &errw)
		if code != c.code {
			t.Errorf("answer %q: exit %d, want %d (%q)", c.in, code, c.code, errw.String())
		}
		for _, want := range []string{"no session on desk, record 3m old", "chart/mc-d on desk", "mc-h will lose its Initiative", "[y/N]"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("answer %q: confirmation lacks %q:\n%s", c.in, want, out.String())
			}
		}
		if got := released - before; (got == 1) != (c.code == 0) {
			t.Errorf("answer %q: %d releases", c.in, got)
		}
		if c.code == 0 && !strings.Contains(out.String(), "released from desk\ndeleted Drafts mc-d\n") {
			t.Errorf("no step lines:\n%s", out.String())
		}
	}
}

// A Live or Unknown reading, or another kind, refuses in one line with exit 1 and no prompt.
func TestRunRecoverRefusesAnotherDevicesLiveClaim(t *testing.T) {
	oa, orl, oin := assessRelease, releaseAssessed, recoverIn
	t.Cleanup(func() { assessRelease, releaseAssessed, recoverIn = oa, orl, oin })
	assessRelease = func(string) (*chopper.ReleaseAssessment, error) {
		return &chopper.ReleaseAssessment{Refusal: "mc-s is claimed by a@desk (live on desk, record 1m old); nothing releases it"}, nil
	}
	releaseAssessed = func(*chopper.ReleaseAssessment) (chopper.Report, error) {
		t.Error("released a live claim")
		return chopper.Report{}, nil
	}
	recoverIn = strings.NewReader("y\n")
	var out, errw bytes.Buffer
	if code := runRecover([]string{"mc-s"}, &out, &errw); code != 1 || out.Len() != 0 || strings.Count(errw.String(), "\n") != 1 || !strings.Contains(errw.String(), "live on desk, record 1m old") {
		t.Errorf("exit %d, out %q, err %q", code, out.String(), errw.String())
	}
}
