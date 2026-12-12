package main

import (
	"bytes"
	"errors"
	"jayulabs.org/mugicrew/internal/reap"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/forge"
)

// initWS is a temp git repo, chdir'd into, with every init seam stubbed: bd calls
// are recorded and bd init "creates" <dir>/.beads.
type initEnv struct {
	dir         string
	calls       [][]string
	graph       bool // a graph already resolves
	tty         bool
	prompts     int
	storePrefix string // what bd config get issue_prefix reads
	storeErr    error
}

func initWS(t *testing.T) *initEnv {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	for _, a := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "i"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	t.Chdir(dir)
	e := &initEnv{dir: dir}
	oldBD, oldTTY, oldProj := initBD, initIsTTY, forgeProject
	oldUser := forgeUserName
	t.Cleanup(func() {
		initBD, initIsTTY, forgeProject, forgeUserName = oldBD, oldTTY, oldProj, oldUser
	})
	initBD = func(_ string, args ...string) (string, error) {
		if args[0] == "config" { // a read, not a store change
			return e.storePrefix, e.storeErr
		}
		e.calls = append(e.calls, args)
		if args[0] == "init" {
			e.graph = true
			os.MkdirAll(filepath.Join(dir, ".beads"), 0o755)
			os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte(".beads/\n"), 0o644) // what --stealth does
		}
		return "", nil
	}
	useGraph(t, nil, func(string) (string, error) {
		if !e.graph {
			return "", &bd.NoGraphError{}
		}
		return filepath.Join(dir, ".beads"), nil
	})
	initIsTTY = func() bool { return e.tty }
	forgeProject = func() (forge.Project, error) { return forge.Project{}, errors.New("no forge") }
	return e
}

func (e *initEnv) run(t *testing.T, in string, args ...string) (string, int) {
	var out bytes.Buffer
	code := runInit(args, strings.NewReader(in), &out)
	return out.String(), code
}

func (e *initEnv) status(t *testing.T) string {
	out, _ := exec.Command("git", "-C", e.dir, "status", "--porcelain").Output()
	return string(out)
}

func (e *initEnv) bdVerbs() []string {
	var v []string
	for _, c := range e.calls {
		v = append(v, strings.Join(c, " "))
	}
	return v
}

func TestInitRefusesTrackedBeadsWithoutRunningBd(t *testing.T) {
	e := initWS(t)
	os.MkdirAll(filepath.Join(e.dir, ".beads"), 0o755)
	os.WriteFile(filepath.Join(e.dir, ".beads", "metadata.json"), []byte("{}"), 0o644)
	exec.Command("git", "-C", e.dir, "add", "-f", ".beads/metadata.json").Run()
	out, code := e.run(t, "", "--prefix", "ab")
	if code == 0 || len(e.calls) != 0 {
		t.Fatalf("code=%d calls=%v", code, e.calls)
	}
	open, roll, item1 := "mugicrew init: the index tracks .beads/ paths\n", "FAIL  beads tracked: .beads/metadata.json\n", "1. FAIL beads tracked\n"
	a, b, c := strings.Index(out, open), strings.Index(out, roll), strings.Index(out, item1)
	if a != 0 || b <= a || c <= b || strings.Contains(out, "FAIL,") {
		t.Fatalf("want opening line, roll-call line, To-fix item, no summary: %s", out)
	}
	item := plainStyle.toFixItem(1, trackedBeadsResult([]string{".beads/metadata.json"}))
	if !strings.Contains(out, item) || strings.Contains(out, "FAIL,") || strings.Contains(out, "fix:") {
		t.Fatalf("to-fix item missing or summary/old fix line present: %s", out)
	}
}

func TestInitRunsExactBdInitOnly(t *testing.T) {
	e := initWS(t)
	out, code := e.run(t, "", "--prefix", "ab")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	want := []string{"init --server --non-interactive --stealth --prefix ab"}
	if got := e.bdVerbs(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("bd calls %v, want %v", got, want)
	}
	env, _ := os.ReadFile(filepath.Join(e.dir, ".beads", ".env"))
	if strings.Contains(string(env), "DOLT_REMOTE_INFO_BRANCH") {
		t.Fatalf(".env = %q", env)
	}
	if s := e.status(t); s != "" {
		t.Fatalf("git status not clean: %q", s)
	}
	if !strings.Contains(out, "ab") || !strings.Contains(out, "server") || !strings.Contains(out, "mugicrew doctor") {
		t.Fatalf("report: %s", out)
	}
}

func TestInitLeavesEnvUntouchedAndIsIdempotent(t *testing.T) {
	e := initWS(t)
	e.graph = true
	os.MkdirAll(filepath.Join(e.dir, ".beads"), 0o755)
	p := filepath.Join(e.dir, ".beads", ".env")
	os.WriteFile(p, []byte("BEADS_DOLT_PASSWORD=x"), 0o600) // no trailing newline
	if _, code := e.run(t, ""); code != 0 {
		t.Fatal(code)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "BEADS_DOLT_PASSWORD=x" {
		t.Fatalf(".env = %q", b)
	}
	if len(e.calls) != 0 {
		t.Fatalf("calls %v", e.calls) // bootstrapped: no bd init, no stop
	}
	e.calls = nil
	out, code := e.run(t, "")
	if code != 0 || len(e.calls) != 0 {
		t.Fatalf("rerun: code=%d calls=%v", code, e.calls)
	}
	if !strings.Contains(out, "left as is") {
		t.Fatalf("report: %s", out)
	}
	if b2, _ := os.ReadFile(p); string(b2) != string(b) {
		t.Fatalf("rerun changed .env: %q", b2)
	}
}

func TestInitExistingKeyWithValueIsKept(t *testing.T) {
	e := initWS(t)
	e.graph = true
	os.MkdirAll(filepath.Join(e.dir, ".beads"), 0o755)
	p := filepath.Join(e.dir, ".beads", ".env")
	os.WriteFile(p, []byte("DOLT_REMOTE_INFO_BRANCH=custom\n"), 0o600)
	e.run(t, "")
	if b, _ := os.ReadFile(p); string(b) != "DOLT_REMOTE_INFO_BRANCH=custom\n" || len(e.calls) != 0 {
		t.Fatalf(".env %q calls %v", b, e.calls)
	}
}

func TestInitNoTTYWithoutPrefixRefuses(t *testing.T) {
	e := initWS(t)
	out, code := e.run(t, "")
	if code == 0 || len(e.calls) != 0 || !strings.Contains(out, "--prefix") {
		t.Fatalf("code=%d calls=%v out=%s", code, e.calls, out)
	}
}

func TestInitTTYPromptsWithGlabDefault(t *testing.T) {
	e := initWS(t)
	e.tty = true
	forgeProject = func() (forge.Project, error) { return forge.Project{Host: "gl.example"}, nil }
	forgeUserName = func(forge.Project) (string, error) { return "Jane.Doe_X", nil }
	out, code := e.run(t, "\n") // accept the default
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	if got := e.bdVerbs()[0]; got != "init --server --non-interactive --stealth --prefix jane-doe-x" {
		t.Fatalf("argv %q (prompt: %s)", got, out)
	}
	e2 := initWS(t)
	e2.tty = true
	e2.run(t, "mine\n")
	if got := e2.bdVerbs()[0]; !strings.HasSuffix(got, "--prefix mine") {
		t.Fatalf("argv %q", got)
	}
}

func localMouse(t *testing.T, e *initEnv) string {
	b, _ := os.ReadFile(filepath.Join(e.dir, ".git", "mugicrew", "config.toml"))
	return string(b)
}

func TestInitMousePrompt(t *testing.T) {
	for in, want := range map[string]string{"y\n": "mouse = true", "N\n": "mouse = false", "\n": "mouse = false"} {
		e := initWS(t)
		e.graph, e.tty = true, true
		out, code := e.run(t, in)
		if code != 0 || !strings.Contains(out, "Enable mouse mode? [y/N]") || !strings.Contains(out, "Shift-drag") {
			t.Fatalf("%q: code=%d out=%s", in, code, out)
		}
		if got := localMouse(t, e); !strings.Contains(got, want) {
			t.Fatalf("%q: config %q, want %q", in, got, want)
		}
	}
}

func TestInitMouseFlagSkipsPromptAndWrites(t *testing.T) {
	for v, want := range map[string]string{"on": "mouse = true", "off": "mouse = false"} {
		e := initWS(t)
		e.graph, e.tty = true, true
		out, code := e.run(t, "", "--mouse", v)
		if code != 0 || strings.Contains(out, "Enable mouse mode?") || !strings.Contains(localMouse(t, e), want) {
			t.Fatalf("%s: code=%d out=%s cfg=%q", v, code, out, localMouse(t, e))
		}
	}
}

func TestInitMouseNoTTYLeavesKeyUnset(t *testing.T) {
	e := initWS(t)
	e.graph = true
	out, code := e.run(t, "y\n")
	if code != 0 || strings.Contains(out, "Enable mouse mode?") || localMouse(t, e) != "" {
		t.Fatalf("code=%d out=%s cfg=%q", code, out, localMouse(t, e))
	}
}

func TestInitMouseSetKeySkipsPrompt(t *testing.T) {
	e := initWS(t)
	e.graph, e.tty = true, true
	e.run(t, "", "--mouse", "on")
	out, code := e.run(t, "N\n")
	if code != 0 || strings.Contains(out, "Enable mouse mode?") || !strings.Contains(localMouse(t, e), "mouse = true") {
		t.Fatalf("code=%d out=%s cfg=%q", code, out, localMouse(t, e))
	}
}

func TestInitMouseFlagOverridesSetKey(t *testing.T) {
	e := initWS(t)
	e.graph, e.tty = true, true
	e.run(t, "", "--mouse", "on")
	out, code := e.run(t, "", "--mouse", "off")
	if code != 0 || !strings.Contains(localMouse(t, e), "mouse = false") {
		t.Fatalf("code=%d out=%s cfg=%q", code, out, localMouse(t, e))
	}
}

func TestInitMouseUnusableLocalSkipsPromptWithWarning(t *testing.T) {
	e := initWS(t)
	e.graph, e.tty = true, true
	e.run(t, "", "--mouse", "on")
	p := filepath.Join(e.dir, ".git", "mugicrew", "config.toml")
	if err := os.WriteFile(p, []byte("[tui]\nmouse = \"yes\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code := e.run(t, "y\n")
	if code != 0 || strings.Contains(out, "Enable mouse mode?") || !strings.Contains(out, "unusable") {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestInitMouseBadValueIsUsageError(t *testing.T) {
	e := initWS(t)
	e.graph = true
	out, code := e.run(t, "", "--mouse", "maybe")
	if code == 0 || !strings.Contains(out, "usage") || localMouse(t, e) != "" {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

// TestInitRealBd drives a real bd in a scratch BEADS_DIR-free clone: server mode,
// dolt_database follows the prefix, and nothing is committed.
func TestInitRealBd(t *testing.T) {
	if _, err := exec.LookPath("bd"); err != nil {
		t.Skip("bd absent")
	}
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("dolt absent")
	}
	bdtest.RealBd(t)()         // past the fence, with the CLI Core
	t.Cleanup(bd.PinGraph("")) // this test makes and aims at its own scratch graph, not RealBd's
	e := initWS(t)
	initBD = bd.RunIn
	t.Cleanup(bd.Use(bd.CLI())) // over initWS's stubbed graph resolver
	t.Setenv("BEADS_DIR", "")   // restored on cleanup
	os.Unsetenv("BEADS_DIR")    // an ambient BEADS_DIR would aim bd at the real graph
	reap.Reap(t, e.dir)
	t.Cleanup(func() { exec.Command("bd", "-C", e.dir, "dolt", "stop").Run() })
	head := func() string {
		o, _ := exec.Command("git", "-C", e.dir, "rev-parse", "HEAD").Output()
		return string(o)
	}
	before := head()
	out, code := e.run(t, "", "--prefix", "zq")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	meta, _ := os.ReadFile(filepath.Join(e.dir, ".beads", "metadata.json"))
	if !strings.Contains(string(meta), `"server"`) || !strings.Contains(string(meta), `"dolt_database": "zq"`) {
		t.Fatalf("metadata: %s", meta)
	}
	if head() != before || e.status(t) != "" {
		t.Fatalf("committed or dirty: %q", e.status(t))
	}
}

func TestInitSamePrefixOnResolvingGraphIsARerun(t *testing.T) {
	e := initWS(t)
	e.graph, e.storePrefix = true, "p"
	os.MkdirAll(filepath.Join(e.dir, ".beads"), 0o755)
	out, code := e.run(t, "", "--prefix", "p")
	env, _ := os.ReadFile(filepath.Join(e.dir, ".beads", ".env"))
	if code != 0 || !strings.Contains(out, "left as is") || strings.Contains(string(env), "DOLT_REMOTE_INFO_BRANCH") {
		t.Fatalf("code=%d out=%s env=%q", code, out, env)
	}
	for _, c := range e.calls {
		if c[0] == "init" {
			t.Fatalf("bd init ran: %v", e.calls)
		}
	}
}

func TestInitDifferentOrUnreadablePrefixOnResolvingGraphRefuses(t *testing.T) {
	for name, set := range map[string]func(*initEnv){
		"different":  func(e *initEnv) { e.storePrefix = "other" },
		"unreadable": func(e *initEnv) { e.storeErr = errors.New("boom") },
	} {
		t.Run(name, func(t *testing.T) {
			e := initWS(t)
			e.graph = true
			set(e)
			os.MkdirAll(filepath.Join(e.dir, ".beads"), 0o755)
			out, code := e.run(t, "", "--prefix", "p")
			if code == 0 || len(e.calls) != 0 || !strings.Contains(out, "bd init --server --stealth --prefix p") {
				t.Fatalf("code=%d calls=%v out=%s", code, e.calls, out)
			}
		})
	}
}

func TestInitHintsWorkspaceSetUp(t *testing.T) {
	e := initWS(t)
	out, code := e.run(t, "", "--prefix", "ab")
	hint := "mugicrew init workspace"
	if code != 0 || !strings.Contains(out, hint) || !strings.Contains(out, "docs/install.md#first-human-in-a-workspace") || strings.Index(out, hint) > strings.Index(out, "run mugicrew doctor next") {
		t.Fatalf("code %d: %s", code, out)
	}
	if got := e.bdVerbs(); len(got) != 1 {
		t.Fatalf("bd calls %v", got)
	}
	e = initWS(t)
	os.MkdirAll(filepath.Join(e.dir, ".mugicrew"), 0o755)
	os.WriteFile(filepath.Join(e.dir, ".mugicrew", "config.toml"), []byte("land_strategy = \"local\"\n[initiatives]\nrequired = true\n"), 0o644)
	out, code = e.run(t, "", "--prefix", "ab")
	if code != 0 || strings.Contains(out, hint) || len(e.bdVerbs()) != 1 {
		t.Fatalf("code %d: %s", code, out)
	}
}
