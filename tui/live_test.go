package tui

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/hitlclaim"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/bddirect"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/looplock"
	"jayulabs.org/mugicrew/rebase"
	"jayulabs.org/mugicrew/remnant"
	"jayulabs.org/mugicrew/session"
	"jayulabs.org/mugicrew/withdraw"
)

// srcDir is the package directory, where TestMain found it before entering the scratch repo.
var srcDir string

// golden is the path of a testdata file, whatever directory the test binary sits in.
func golden(name string) string { return filepath.Join(srcDir, "testdata", name) }

// TestMain keeps every test off the real bd, tmux, git and loop lock.
func TestMain(m *testing.M) {
	// The pinned ids are proved first, with their probe fds closed before the ruler
	// opens; a failed check stands the guard down, never fails the gate.
	var instr *instrCounters
	instrErr := pmuSelfCheck(pmuCore, pmuAtom)
	if instrErr == nil {
		instr, instrErr = openInstrCounters() // before any setup, so every thread is counted
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400) // fewer collections; a developer's GOGC still wins
	}
	timerCmd = func(_ time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		return func() tea.Msg { return fn(time.Now()) }
	} // no timer is armed: a tick's command yields its message at once
	upgradePoll = 0             // the upgrade wait never sleeps
	hitlclaim.PinNoSyncRemote() // a launch's claim is bd's local CAS unless a test pins the referee
	eventlogtest.Discard()
	srcDir, _ = os.Getwd()
	cleanRepo := gittest.EnterScratchRepo("tui-test-*") // a test that reaches a helper taking the land lock locks a scratch repo; removed before os.Exit
	// Any real mode-snapshot stamp reads fixed config inputs: never the machine's auto_approve or land_strategy.
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{Source: "default"} }
	loop.ReadApprovalRules = func() loop.ApprovalRules { return loop.ApprovalRules{} }
	git.LandStrategyName = func() (string, error) { return git.LandStrategyLocal, nil }
	startGate = func() *bddirect.Gate { return nil } // the suite fences bd: ungated unless a test installs a gate
	readLandHold = func() string { return "" }       // never the machine's land-pending file
	stampModes = func([]bd.Bead) {}                  // never the real Workspace config: snapshots change only when a test sets them
	rollupEvents = func() ([]eventlog.Event, error) { return nil, nil }
	readSessions = func() (map[string]session.Info, error) { return nil, nil }
	readLoop = func() (looplock.Status, error) { return looplock.Status{State: looplock.Off}, nil }
	commonDir = func() (string, error) { return "", errors.New("commonDir not stubbed") }
	dir, _ := os.MkdirTemp("", "recents")
	recentsPath = func() string { return filepath.Join(dir, "recents.json") } // every test's acts land in one throwaway file
	readRefs = func() (*git.EffortSet, map[string]string, error) { return nil, nil, nil }
	readLanded = func([]string) (map[string]string, error) { return nil, nil }
	recordClient = func() error { return nil }
	setBars = func(map[string]bool, map[string]string, map[string]session.Info) error { return nil }
	setTUIMouse = func(bool) error { return nil } // never the real tmux server
	loopVerb = func(...string) (string, error) { return "", errors.New("loopVerb not stubbed") }
	lockLaunch = func(string) (func(), error) { return func() {}, nil }              // never the real launch lock file
	startHost = func(*exec.Cmd) error { return errors.New("startHost not stubbed") } // no test forks tui.test
	startSession = func(bd.Bead, contract.AgentCommand) error { return errors.New("startSession not stubbed") }
	runRemnantDrop = func(string) (remnant.Result, error) {
		return remnant.Result{}, errors.New("runRemnantDrop not stubbed")
	}
	planWithdraw = func(string) (withdraw.Plan, error) { return withdraw.Plan{}, errors.New("planWithdraw not stubbed") }
	runWithdraw = func(string, bool) (withdraw.Result, error) {
		return withdraw.Result{}, errors.New("runWithdraw not stubbed")
	}
	requestRebase = func(string) (rebase.Outcome, error) { return rebase.Outcome{}, errors.New("requestRebase not stubbed") }
	planCancel = func(string, []string) (withdraw.Plan, error) {
		return withdraw.Plan{}, errors.New("planCancel not stubbed")
	}
	runCancel = func(string, string, []string, bool) (withdraw.Result, error) {
		return withdraw.Result{}, errors.New("runCancel not stubbed")
	}
	bd.PinActor(bdtest.Actor) // never bd's actor probe; the process exits, so the restore is dropped
	fenceTmux()
	guardDir, guardLog, restorePath := bdtest.FenceBd("tui")
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{} } // presses stamp the snapshot; keep it off the layered config
	restoreCore := bd.Use(bdtest.Floor())                                        // a test that seeds nothing reads nothing and fails on a write
	code := m.Run()
	var reading *instrReading
	if instrErr == nil {
		if r, err := instr.Read(); err != nil {
			instrErr = err
		} else {
			reading = &r
		}
		instr.Close()
	}
	cleanRepo()
	restoreCore()
	restorePath()
	logged, _ := os.ReadFile(guardLog)
	if msg := bdtest.LeakVerdict("tui", string(logged)); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		code = 1
	}
	cpu, cpuErr := cpuSeconds() // for the log only
	if cpuErr != nil {
		fmt.Fprintln(os.Stderr, "cpu seconds: getrusage failed:", cpuErr)
	}
	line, cause := cpuGuardVerdict(reading, instrErr, cpu, os.Getenv("MUGICREW_TUI_CPU_GUARD") == "1", raceBuild, os.Getenv("GOGC") != "")
	fmt.Fprintln(os.Stderr, line) // every run logs its reading, gate runs included
	if err := appendCPULine(os.Getenv(cpuLogEnv), line); err != nil {
		fmt.Fprintln(os.Stderr, "cpu log:", err)
	}
	if cause != "" {
		code = 1
	}
	os.RemoveAll(guardDir)
	os.RemoveAll(dir)
	os.Exit(code)
}

// fenceTmux keeps the package off every real tmux server: the address variables a
// crewmate inherits from the TUI's pane are dropped, and each seam bound to a
// session function that runs tmux gets a stub that touches nothing and succeeds.
// A test that wants a seam's behaviour (or its failure) stubs it itself; its
// cleanup restores these.
func fenceTmux() {
	for _, k := range []string{"TMUX", "TMUX_PANE", "MUGICREW_HITL_PANE"} {
		os.Unsetenv(k)
	}
	watchRun = func(string) error { return nil }
	switchSession = func(string) error { return nil }
	resumeSession = func(bd.Bead, session.Info, contract.Harness) error { return nil }
	dropSession = func(bd.Bead, session.Info) error { return nil }
	dropDrafts = func(bd.Bead, bd.Serializer) error { return nil }
	finishSession = func(bd.Bead) (bool, error) { return false, nil }
	dropOrphan = func(string) error { return nil }
	readPrefix2 = func() (string, error) { return "None", nil }
}

var (
	loopOff      = looplock.Status{State: looplock.Off}
	loopOn       = looplock.Status{State: looplock.On, Pid: 7}
	loopDraining = looplock.Status{State: looplock.Draining, Pid: 7, Inflight: []string{"Build the lock", "Wire the TUI toggle"}}
)

func fakeLoopVerb(t *testing.T) *[][]string {
	t.Helper()
	return fakeLoopVerbOut(t, "", nil)
}

// fakeLoopVerbOut is fakeLoopVerb returning out and err from every verb.
func fakeLoopVerbOut(t *testing.T, out string, err error) *[][]string {
	t.Helper()
	orig := loopVerb
	t.Cleanup(func() { loopVerb = orig })
	var calls [][]string
	loopVerb = func(args ...string) (string, error) { calls = append(calls, args); return out, err }
	return &calls
}

// settle runs a command's message back through Update, so a verb's Cmd lands.
func settle(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok { // a verb's write rides with its Recents save
		for _, c := range batch {
			m = settle(t, m, c)
		}
		return m
	}
	m, next := send(t, m, msg)
	if _, ok := msg.(pickLogKindMsg); ok { // the picker waits on the kinds read
		return settle(t, m, next)
	}
	if m.tabAt(tabLogs).(logsTab).scan.searching { // a filter scan streams until done
		return settle(t, m, next)
	}
	return m
}

func header(m Model) string { return lines(m.View())[0] }

// A load folds the sessions, beads and loop into the header's right side (FR6).
func TestHeaderCountsFromLoad(t *testing.T) {
	m := sized(t, 120, 30)
	if h := header(m); strings.Contains(h, "HITL") || strings.Contains(h, "AFK") || !strings.HasSuffix(strings.TrimRight(h, " "), "loop off") {
		t.Errorf("before any load: header = %q, want no crew counts and loop off", h)
	}
	sessions := map[string]session.Info{
		"a": {State: session.Alive},
		"b": {State: session.Alive, Waiting: session.WaitTurn},
		"c": {State: session.Exited},
	}
	beads := []bd.Bead{
		{ID: "a", Status: "in_progress"},
		{ID: "b", Status: "in_progress"},
		{ID: "p", Status: "open", Labels: []string{"paused:manual"}},
		{ID: "ev", Event: true, Labels: []string{"paused:manual"}},
	}
	m, _ = send(t, m, loadedMsg{beads: beads, sessions: sessions, live: map[string]bool{"a": true, "b": true, "c": false}, loop: looplock.Status{State: looplock.On, Pid: 7}})
	h := header(m)
	for _, want := range []string{"mugicrew", aliveSt.Render("2 HITL"), afkSt.Render("2 AFK"), "1 waiting", "1‖", "loop on"} {
		if !strings.Contains(h, want) {
			t.Errorf("header %q lacks %q", h, want)
		}
	}
	if lipgloss.Width(h) > 120 {
		t.Errorf("header %q is %d wide", h, lipgloss.Width(h))
	}
	m, _ = send(t, m, loadedMsg{beads: beads, sessions: sessions, loop: loopDraining})
	if h := header(m); !strings.Contains(h, "loop draining") {
		t.Errorf("draining header = %q", h)
	}
}

// A dead AFK verdict is not counted, and a narrow header drops both counts but keeps the loop.
func TestHeaderAFKCount(t *testing.T) {
	m := sized(t, 120, 30)
	m, _ = send(t, m, loadedMsg{live: map[string]bool{"a": true, "c": false}})
	if h := header(m); !strings.Contains(h, afkSt.Render("1 AFK")) || !strings.Contains(h, dimSt.Render("0 HITL")) {
		t.Errorf("header = %q, want 1 AFK and dim 0 HITL", h)
	}
	m = sized(t, floorCols, 30)
	st := loopDraining
	st.Rev = "abc1234def5678"
	m, _ = send(t, m, loadedMsg{live: map[string]bool{"a": true}, loop: st})
	if h := header(m); strings.Contains(h, "AFK") || strings.Contains(h, "HITL") || !strings.Contains(h, "loop draining") {
		t.Errorf("narrow header = %q, want no counts and the loop segment", h)
	}
}

// The header fits every width from the floor up, dropping detail before clipping.
func TestHeaderFitsNarrow(t *testing.T) {
	st := loopDraining
	st.Rev = "abc1234def5678"
	for w := floorCols; w <= 100; w++ {
		m := sized(t, w, 20)
		m, _ = send(t, m, loadedMsg{loop: st, sessions: map[string]session.Info{"a": {State: session.Alive}}})
		if got := lipgloss.Width(header(m)); got > w {
			t.Fatalf("w=%d: header is %d wide", w, got)
		}
	}
}

// A load error renders the notice in place of the frame, and a good load clears it (FR15).
func TestLoadErrorNotice(t *testing.T) {
	m := sized(t, 80, 24)
	m, _ = send(t, m, errMsg{errors.New("dolt down")})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "bd read failed: dolt down") || strings.Contains(v, "1 Ideate") || len(lines(v)) != 24 {
		t.Errorf("load error view:\n%s", v)
	}
	m, _ = send(t, m, loadedMsg{})
	if v := ansi.Strip(m.View()); strings.Contains(v, "bd read failed") || !strings.Contains(v, "1 Ideate") {
		t.Errorf("good load did not clear the notice:\n%s", v)
	}
}

// The status line shows the last action's result on the frame's fourth-from-last row (FR12).
func TestStatusLine(t *testing.T) {
	m := sized(t, 80, 24)
	m.status = "closed b1"
	ls := lines(m.View())
	if !strings.Contains(ls[len(ls)-2], "closed b1") {
		t.Errorf("status row = %q", ls[len(ls)-2])
	}
}

var (
	loopFromSource = looplock.Status{State: looplock.On, Pid: 7, Rev: "abc1234def5678"}
	loopRestart    = looplock.Status{State: looplock.Draining, Pid: 7, Rev: "abc1234def5678", RestartTo: "def5678abc1234", Inflight: []string{"A"}}
)

// o on any tab opens the Loop menu: the status text and the options for the
// loop's state, esc always last (ADR 0288 §4).
func TestOLoopMenuOptions(t *testing.T) {
	for _, c := range []struct {
		name     string
		st       looplock.Status
		starting bool
		want     string
		note     string
	}{
		{"off", loopOff, false, "s start · esc close", ""},
		{"on", loopFromSource, false, "r restart · s stop · esc close", ""},
		{"limited", looplock.Status{State: looplock.Limited, Pid: 7, Rev: "abc1234", ResetsAt: time.Now(), LimitSource: "usage"}, false, "r restart · s stop · esc close", ""},
		{"restarting", loopRestart, false, "s stop · esc close", ""},
		{"stop drain", loopDraining, false, "k keep on · f force stop · esc close", ""},
		{"installed", looplock.Status{State: looplock.On, Pid: 7, StorePath: "/usr/bin/mugicrew"}, false, "s stop · esc close", "not from source: stop and start it to change builds"},
		{"starting", loopOff, true, "esc close", "waiting for the loop to write its lock…"},
	} {
		for _, tab := range []string{"1", "$"} {
			m := sized(t, 100, 30)
			m, _ = send(t, m, runeKey(tab))
			m.loop, m.loopStarting = c.st, c.starting
			m, cmd := send(t, m, runeKey("o"))
			v := ansi.Strip(m.View())
			if cmd != nil || len(m.modals) != 1 {
				t.Fatalf("%s: o ran a verb or opened %d modals", c.name, len(m.modals))
			}
			for _, want := range []string{"Loop", c.st.State, c.want, c.note} {
				if !strings.Contains(v, want) {
					t.Errorf("%s: menu lacks %q:\n%s", c.name, want, v)
				}
			}
		}
	}
}

// The menu body is the loop status fields: dim labels, the state value colored as the
// tab bar colors its word, a blank row between sections, long values hanging under the
// value column (ADR 0295 §4).
func TestOLoopMenuStatusFields(t *testing.T) {
	store := "/nix/store/" + strings.Repeat("a", 70) + "/bin/mugicrew"
	for _, c := range []struct {
		name  string
		st    looplock.Status
		style lipgloss.Style
		state string
	}{
		{"off", loopOff, dimSt, "off"},
		{"on", looplock.Status{State: looplock.On, Pid: 7, Rev: "abc1234def5678", StorePath: store}, aliveSt, "on"},
		{"on stale", looplock.Status{State: looplock.On, Pid: 7, Rev: "abc1234def5678", StorePath: store, FailedRev: "def5678abc1234"}, warnSt, "on (stale)"},
		{"restart drain", loopRestart, warnSt, "draining"},
	} {
		m := sized(t, 100, 30)
		m.loop = c.st
		m, _ = send(t, m, runeKey("o"))
		raw := m.View()
		if want := softSt.Render("state: ") + c.style.Render(c.state); !strings.Contains(raw, want) {
			t.Errorf("%s: state row not styled as %q:\n%s", c.name, want, raw)
		}
		v := ansi.Strip(raw)
		if !strings.Contains(v, "state: "+c.state) {
			t.Errorf("%s: menu lacks the state field:\n%s", c.name, v)
		}
		if c.st.StorePath == "" {
			continue
		}
		ls := lines(v)
		i := slices.IndexFunc(ls, func(l string) bool { return strings.Contains(l, "pid: 7") })
		if i < 0 || !strings.Contains(ls[i+1], "│"+strings.Repeat(" ", 58)+"│") {
			t.Fatalf("%s: no blank row after the state section:\n%s", c.name, v)
		}
		j := slices.IndexFunc(ls, func(l string) bool { return strings.Contains(l, "store: /nix") })
		if j < 0 || !strings.Contains(ls[j+1], "│        aaaa") {
			t.Errorf("%s: store path not wrapped under the value column:\n%s", c.name, v)
		}
	}
}

// Each option closes the menu and runs its verb, watched when the TUI is.
func TestOLoopMenuRunsVerb(t *testing.T) {
	for _, c := range []struct {
		st    looplock.Status
		k     string
		verb  []string
		pend  string
		watch bool
	}{
		{loopOff, "s", []string{"start"}, startingLoop, false},
		{loopOff, "s", []string{"start", "--watch"}, startingLoop, true},
		{loopFromSource, "s", []string{"stop"}, stoppingLoop, false},
		{loopRestart, "s", []string{"stop"}, stoppingLoop, false},
		{loopFromSource, "r", []string{"restart"}, restartingLoop, true},
		{loopDraining, "k", []string{"start"}, resumingLoop, false},
		{loopDraining, "k", []string{"start", "--watch"}, resumingLoop, true},
		{loopDraining, "f", []string{"stop", "--force"}, stoppingLoop, false}, // f is its own confirmation
	} {
		calls := fakeLoopVerb(t)
		m := sized(t, 100, 30).WithWatch(c.watch)
		m.loop = c.st
		m, _ = send(t, m, runeKey("o"))
		m, cmd := send(t, m, runeKey(c.k))
		if len(m.modals) != 0 || cmd == nil || !strings.Contains(ansi.Strip(m.View()), c.pend) {
			t.Fatalf("%s %s: modals=%d cmd=%v status %q", c.st.State, c.k, len(m.modals), cmd != nil, m.status)
		}
		settle(t, m, cmd)
		if len(*calls) != 1 || !slices.Equal((*calls)[0], c.verb) {
			t.Errorf("%s %s: ran %v, want %v", c.st.State, c.k, *calls, c.verb)
		}
	}
	// a key the state does not offer, and esc, run nothing
	for _, c := range []struct {
		st looplock.Status
		k  tea.KeyMsg
	}{{loopOff, runeKey("r")}, {loopFromSource, runeKey("f")}, {loopDraining, runeKey("s")}, {loopOn, tea.KeyMsg{Type: tea.KeyEsc}}} {
		calls := fakeLoopVerb(t)
		m := sized(t, 100, 30)
		m.loop = c.st
		m, _ = send(t, m, runeKey("o"))
		m, cmd := send(t, m, c.k)
		if cmd != nil || len(*calls) != 0 {
			t.Errorf("%s %s ran a verb", c.st.State, c.k)
		}
		if esc := c.k.Type == tea.KeyEsc; esc != (len(m.modals) == 0) {
			t.Errorf("%s %s: modals=%d", c.st.State, c.k, len(m.modals))
		}
	}
}

// r shows the pending footer, then the verb's stdout on exit 0 and its error on exit 1.
func TestORestartFooter(t *testing.T) {
	for _, c := range []struct {
		out  string
		err  error
		want string
	}{
		{"loop is already on main abc1234\n", nil, "loop is already on main abc1234"},
		{"", errors.New("build of main def5678 failed (see build.failed in events)"), "build of main def5678 failed"},
	} {
		fakeLoopVerbOut(t, c.out, c.err)
		m := sized(t, 100, 30)
		m.loop = loopFromSource
		m, _ = send(t, m, runeKey("o"))
		m, cmd := send(t, m, runeKey("r"))
		if !strings.Contains(ansi.Strip(m.View()), restartingLoop) || !m.loopRestarting {
			t.Fatalf("no pending footer:\n%s", ansi.Strip(m.View()))
		}
		m = settle(t, m, cmd)
		v := ansi.Strip(m.View())
		if m.loopRestarting || strings.Contains(v, restartingLoop) || !strings.Contains(v, c.want) {
			t.Errorf("footer after %q/%v:\n%s", c.out, c.err, v)
		}
	}
	// other verbs flash only on failure
	fakeLoopVerbOut(t, "loop stopping\n", nil)
	m := sized(t, 100, 30)
	m.loop = loopFromSource
	m, _ = send(t, m, runeKey("o"))
	m, cmd := send(t, m, runeKey("s"))
	if m = settle(t, m, cmd); strings.Contains(ansi.Strip(m.View()), "loop stopping") {
		t.Error("stop flashed its stdout")
	}
}

// o while a restart is out shows the options dimmed under restart in progress, and
// its keys do nothing; the return clears it.
func TestOMenuMidRestart(t *testing.T) {
	calls := fakeLoopVerb(t)
	m := sized(t, 100, 30)
	m.loop = loopFromSource
	m, _ = send(t, m, runeKey("o"))
	m, cmd := send(t, m, runeKey("r"))
	m, _ = send(t, m, runeKey("o"))
	v := ansi.Strip(m.View())
	if len(m.modals) != 1 || !strings.Contains(v, "restart in progress") || !strings.Contains(v, "r restart · s stop · esc close") {
		t.Fatalf("mid-restart menu:\n%s", v)
	}
	m, cmd2 := send(t, m, runeKey("s"))
	if cmd2 != nil || len(m.modals) != 1 {
		t.Error("s acted during a restart")
	}
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = settle(t, m, cmd)
	if m.loopRestarting || len(*calls) != 1 {
		t.Errorf("restarting=%v calls=%v", m.loopRestarting, *calls)
	}
}

// f5 refreshes through the load seam.
func TestF5Refreshes(t *testing.T) {
	graph(t).Seed(bd.Bead{ID: "x", Status: "open"})
	m := sized(t, 80, 24)
	m, cmd := send(t, m, tea.KeyMsg{Type: tea.KeyF5})
	if cmd == nil {
		t.Fatal("f5 returned no command")
	}
	var got *loadedMsg
	for _, msg := range flatten(cmd()) {
		if l, ok := msg.(loadedMsg); ok {
			got = &l
		}
	}
	if got == nil || len(got.beads) != 1 {
		t.Fatalf("f5 did not load: %+v", got)
	}
	_ = m
}

// flatten runs a possibly batched command's messages (log reads included).
func flatten(msg tea.Msg) []tea.Msg {
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			if c != nil {
				out = append(out, flatten(c())...)
			}
		}
		return out
	}
	return []tea.Msg{msg}
}

// q with nothing in flight quits; with a pending write or a run-now effort it
// opens a dialog and the dialog decides (FR20, 25).
func TestQuitGuard(t *testing.T) {
	_, cmd := send(t, sized(t, 80, 24), runeKey("q"))
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q with nothing in flight did not quit")
	}
	inflight := map[string]Model{}
	pending := sized(t, 100, 30)
	pending.pending = map[string]string{"b1": "closing"}
	inflight["pending"] = pending
	for name, m := range inflight {
		for _, key := range []tea.KeyMsg{runeKey("q"), {Type: tea.KeyCtrlC}} {
			open, cmd := send(t, m, key)
			if cmd != nil || len(open.modals) != 1 {
				t.Fatalf("%s %s: no dialog (cmd=%v modals=%d)", name, key, cmd != nil, len(open.modals))
			}
			for _, no := range []tea.KeyMsg{runeKey("n"), {Type: tea.KeyEsc}} {
				if closed, cmd := send(t, open, no); cmd != nil || len(closed.modals) != 0 {
					t.Errorf("%s: %s did not cancel", name, no)
				}
			}
		}
	}
	open, _ := send(t, pending, runeKey("q"))
	if v := ansi.Strip(open.View()); strings.Contains(v, "run-now") || !strings.Contains(v, "1 write in flight: b1") {
		t.Errorf("quit dialog does not name the write:\n%s", v)
	}
	_, cmd = send(t, open, runeKey("y"))
	if cmd == nil {
		t.Fatal("y did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("y did not quit")
	}
}

// A run-now effort is a detached host once its press has returned: with nothing
// else in flight q and ctrl+c quit at once and write no pause (ADR 0332, FR 2, 4).
func TestQuitIgnoresRunNowHosts(t *testing.T) {
	g := graph(t)
	g.Seed(bd.Bead{ID: "mc-q", Status: "open"})
	for _, key := range []tea.KeyMsg{runeKey("q"), {Type: tea.KeyCtrlC}} {
		m, cmd := send(t, sized(t, 100, 30), key)
		if cmd == nil || len(m.modals) != 0 {
			t.Fatalf("%s: no immediate quit (modals=%d)", key, len(m.modals))
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s did not quit", key)
		}
	}
	if got := g.Bead("mc-q").Labels; len(got) != 0 {
		t.Errorf("quit wrote labels %v", got)
	}
}

// The press itself (reads, claim, spawn) is the pending "dispatching" key, which
// still guards quit.
func TestQuitGuardsARunNowPress(t *testing.T) {
	m := sized(t, 100, 30)
	m.pending = map[string]string{"b1": "dispatching"}
	m, cmd := send(t, m, runeKey("q"))
	if cmd != nil || len(m.modals) != 1 {
		t.Fatalf("no dialog for a run-now press in flight (modals=%d)", len(m.modals))
	}
}

func testConfirm(ran *bool) dialog {
	return confirmDialog("Drop session?", []string{"kills the session"}, "b1", func(m Model, d dialog) (Model, tea.Cmd) {
		*ran = d.id == "b1"
		return m, nil
	})
}

func testPicker(picked *string) dialog {
	return pickerDialog("Status", []string{"any", "open", "closed"}, "", func(m Model, d dialog) (Model, tea.Cmd) {
		*picked = d.items[d.cur]
		return m, nil
	})
}

// A confirm dialog runs its action on the pinned id only after y/enter (FR24).
func TestConfirmDialog(t *testing.T) {
	for _, c := range []struct {
		k   tea.KeyMsg
		run bool
	}{{runeKey("y"), true}, {tea.KeyMsg{Type: tea.KeyEnter}, true}, {runeKey("n"), false}, {tea.KeyMsg{Type: tea.KeyEsc}, false}, {runeKey("x"), false}} {
		var ran bool
		m := sized(t, 80, 24).push(testConfirm(&ran))
		if v := ansi.Strip(m.View()); !strings.Contains(v, "Drop session?") || !strings.Contains(v, "y/enter") || !strings.Contains(v, "n/esc") {
			t.Fatalf("dialog view:\n%s", v)
		}
		m, _ = send(t, m, c.k)
		if ran != c.run {
			t.Errorf("%s: ran=%v, want %v", c.k, ran, c.run)
		}
		if open := len(m.modals) == 1; open != (c.k.String() == "x") {
			t.Errorf("%s: dialog open=%v", c.k, open)
		}
	}
}

// An input dialog edits the focused field, tab moves between a form's two, enter
// submits both and esc cancels (FR21).
func TestInputDialog(t *testing.T) {
	var got []string
	d := inputDialog("File Rollback", []string{"title", "evidence"}, "c1", func(m Model, d dialog) (Model, tea.Cmd) {
		for _, in := range d.inputs {
			got = append(got, in.text)
		}
		return m, nil
	})
	m := sized(t, 80, 24).push(d)
	for _, k := range []tea.KeyMsg{runeKey("1"), runeKey("a"), {Type: tea.KeyTab}, runeKey("q"), runeKey("?")} {
		m, _ = send(t, m, k)
	}
	if m.tab != 0 || len(m.modals) != 1 {
		t.Fatalf("typing leaked to the shell: tab %d modals %d", m.tab, len(m.modals))
	}
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !slices.Equal(got, []string{"1a", "q?"}) || len(m.modals) != 0 {
		t.Errorf("submitted %q, modals %d", got, len(m.modals))
	}
	got = nil
	m = sized(t, 80, 24).push(d)
	m, _ = send(t, m, runeKey("z"))
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if got != nil || len(m.modals) != 0 {
		t.Errorf("esc submitted %q", got)
	}
}

// A picker moves with j/k, picks with enter and cancels with esc.
func TestPickerDialog(t *testing.T) {
	var picked string
	m := sized(t, 80, 24).push(testPicker(&picked))
	for _, k := range []tea.KeyMsg{runeKey("j"), runeKey("j"), runeKey("k")} {
		m, _ = send(t, m, k)
	}
	if _, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEsc}); picked != "" {
		t.Fatal("esc picked")
	}
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if picked != "open" || len(m.modals) != 0 {
		t.Errorf("picked %q, modals %d", picked, len(m.modals))
	}
}

// While a dialog or picker is open no digit or tab key reaches the shell (FR21).
func TestModalBlocksShellKeys(t *testing.T) {
	var ran bool
	var picked string
	for name, d := range map[string]dialog{"dialog": testConfirm(&ran), "picker": testPicker(&picked)} {
		m := sized(t, 80, 24).push(d)
		for _, k := range []tea.KeyMsg{runeKey("1"), runeKey("5"), runeKey("*"), {Type: tea.KeyTab}, {Type: tea.KeyShiftTab}, {Type: tea.KeyLeft}, {Type: tea.KeyRight}, runeKey("o"), runeKey("q"), runeKey("?"), {Type: tea.KeyF5}} {
			next, cmd := send(t, m, k)
			if next.tab != 0 || cmd != nil || len(next.modals) == 0 {
				t.Errorf("%s: %s reached the shell (tab %d)", name, k, next.tab)
			}
		}
	}
}

// A write that lands under an open modal is held: the modal stays untouched and
// the result shows once the stack empties (the flash waits, FR12).
func TestFlashWaitsBehindModal(t *testing.T) {
	var ran bool
	m := sized(t, 80, 24).push(testConfirm(&ran))
	m.pending = map[string]string{"b1": "closing"}
	m, _ = send(t, m, writeDoneMsg{key: "b1", apply: func(m Model) (tea.Model, tea.Cmd) {
		m.setStatus("closed b1")
		return m, nil
	}})
	if m.status == "closed b1" || len(m.modals) != 1 || len(m.pending) != 0 {
		t.Fatalf("flash showed under a modal: status %q modals %d pending %v", m.status, len(m.modals), m.pending)
	}
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.status != "closed b1" {
		t.Errorf("after the modal closed status = %q", m.status)
	}
}

// The ✕ close-failed flash seeds on the first read, then waits behind a modal
// rather than consuming itself under it; ✓ finished comes from the event log.
func TestFlashCloseFailedAndFinished(t *testing.T) {
	m := sized(t, 120, 30)
	closing := map[string]session.Info{"h1": {State: session.Alive, Closing: true}}
	m, _ = send(t, m, loadedMsg{sessions: closing})
	var ran bool
	m = m.push(testConfirm(&ran))
	m, _ = send(t, m, loadedMsg{sessions: map[string]session.Info{"h1": {State: session.Exited}}})
	if m.status != "" {
		t.Fatalf("flash fired under a modal: %q", m.status)
	}
	m, _ = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = send(t, m, loadedMsg{sessions: map[string]session.Info{"h1": {State: session.Exited}}})
	if want := "✕ h1 close failed — resume or drop"; m.status != want {
		t.Errorf("status = %q, want %q", m.status, want)
	}
	m.status = ""
	t0 := time.Unix(100, 0)
	seed := logsMsg{path: "p", changed: true, events: []eventlog.Event{{Msg: "hitl.exited", Bead: "old", Time: t0, Raw: map[string]any{}}}, digest: []eventlog.Event{{Msg: "hitl.exited", Bead: "old", Time: t0, Raw: map[string]any{}}}}
	m, _ = send(t, m, seed)
	if m.status != "" {
		t.Fatalf("history flashed: %q", m.status)
	}
	next := logsMsg{path: "p", changed: true, events: []eventlog.Event{{Msg: "hitl.exited", Bead: "old", Time: t0, Raw: map[string]any{}}, {Msg: "hitl.exited", Bead: "h2", Time: t0.Add(1), Raw: map[string]any{}}}, digest: []eventlog.Event{{Msg: "hitl.exited", Bead: "old", Time: t0, Raw: map[string]any{}}, {Msg: "hitl.exited", Bead: "h2", Time: t0.Add(1), Raw: map[string]any{}}}}
	m, _ = send(t, m, next)
	if m.status != "✓ h2 finished" {
		t.Errorf("status = %q, want ✓ h2 finished", m.status)
	}
	// hitl.continued is in the digest but never flashes finished (FR19).
	if !inDigest(eventlog.Event{Msg: "hitl.continued"}) {
		t.Error("hitl.continued not in the digest")
	}
	m.status = ""
	cont := eventlog.Event{Msg: "hitl.continued", Bead: "h3", Time: t0.Add(2), Raw: map[string]any{}}
	m, _ = send(t, m, logsMsg{path: "p", changed: true, events: []eventlog.Event{cont}, digest: []eventlog.Event{cont}})
	if m.status != "" {
		t.Errorf("hitl.continued flashed %q", m.status)
	}
}

// A second write on a key is refused, never queued (ADR 0098 §3).
func TestStartWriteRefusesSecond(t *testing.T) {
	m := sized(t, 80, 24)
	ran := 0
	run := func() writeDoneMsg { ran++; return writeDoneMsg{key: "b1"} }
	m1, cmd := m.startWrite("b1", "closing", run)
	if cmd == nil || m1.(Model).pending["b1"] != "closing" || m1.(Model).status != "closing b1…" {
		t.Fatalf("first write: %+v", m1.(Model).pending)
	}
	m2, cmd := m1.(Model).startWrite("b1", "closing", run)
	if cmd != nil || m2.(Model).status != "b1: write in flight, wait" {
		t.Errorf("second write: cmd=%v status %q", cmd != nil, m2.(Model).status)
	}
}

func openModes(t *testing.T) map[string]Model {
	t.Helper()
	var ran bool
	var picked string
	base := sized(t, 120, 30)
	return map[string]Model{
		"dialog": base.push(testConfirm(&ran)),
		"picker": base.push(testPicker(&picked)),
	}
}

// Bindings are the single source for the modals too: every bound key is handled,
// every handled key bound.
func TestModalBindingCoverage(t *testing.T) {
	for name, m := range openModes(t) {
		bound := map[string]bool{}
		for _, b := range m.modeBindings() {
			for _, k := range b.Keys() {
				bound[k] = true
			}
		}
		for _, k := range candidateKeys() {
			next, cmd := send(t, m, k)
			handled := cmd != nil || next.View() != m.View()
			if handled != bound[k.String()] {
				t.Errorf("%s: key %q handled=%v bound=%v", name, k, handled, bound[k.String()])
			}
			delete(bound, k.String())
		}
		if len(bound) > 0 {
			t.Errorf("%s: bound keys no candidate covers: %v", name, bound)
		}
	}
}

// Rendering a modal runs no subprocess (ADR 0101 §4).
func TestModalViewRunsNoSubprocess(t *testing.T) {
	log := fakeTools(t)
	modes := openModes(t)
	for name, m := range modes {
		m.View()
		if got, _ := os.ReadFile(log); len(got) > 0 {
			t.Fatalf("View of the %s started subprocesses:\n%s", name, got)
		}
	}
}

// Every modal frame fits the terminal, at the floor and above.
func TestModalFrameFits(t *testing.T) {
	var ran bool
	var picked string
	for _, sz := range [][2]int{{40, 12}, {80, 24}} {
		for _, d := range []dialog{testConfirm(&ran), testPicker(&picked), inputDialog("T", []string{"a", "b"}, "", nil)} {
			ls := lines(sized(t, sz[0], sz[1]).push(d).View())
			if len(ls) != sz[1] {
				t.Errorf("%v: %d lines", sz, len(ls))
			}
			for _, l := range ls {
				if lipgloss.Width(l) > sz[0] {
					t.Errorf("%v: %q too wide", sz, l)
				}
			}
		}
	}
}

// A binding with no help text is handled but never shown: no blank hint item.
func TestHintsHaveNoBlankItems(t *testing.T) {
	var picked string
	m := sized(t, 80, 24).push(testPicker(&picked))
	if v := ansi.Strip(m.View()); strings.Contains(v, "•   •") {
		t.Errorf("picker hints have a blank item:\n%s", v)
	}
	s, _ := settingsModel(t)
	for name, v := range map[string]string{"bar": s.View(), "ref": ansi.Strip(s.refView())} {
		if strings.Contains(ansi.Strip(v), "•   •") {
			t.Errorf("Settings %s has a blank item:\n%s", name, v)
		}
	}
}

// The tab bar's loop segment is one state word per state, watched or not; stale
// follows any on or limited loop with a failed rev; o stops a limited loop.
func TestLoopSegmentWord(t *testing.T) {
	rev, failed := "abc1234def5678abc1234def5678abc1234def56", "def5678abc1234def5678abc1234def5678abc12"
	for _, c := range []struct {
		name     string
		st       looplock.Status
		starting bool
		want     string
	}{
		{"off", looplock.Status{State: looplock.Off}, false, "loop off"},
		{"starting", looplock.Status{State: looplock.Off}, true, "loop starting…"},
		{"on", looplock.Status{State: looplock.On, Rev: rev, Inflight: []string{"a"}}, false, "loop on"},
		{"on stale unwatched", looplock.Status{State: looplock.On, FailedRev: failed}, false, "loop on stale"},
		{"on stale watched", looplock.Status{State: looplock.On, Watch: true, FailedRev: failed}, false, "loop on stale"},
		{"limited", looplock.Status{State: looplock.Limited, ResetsAt: time.Now()}, false, "loop limited"},
		{"limited stale", looplock.Status{State: looplock.Limited, FailedRev: failed}, false, "loop limited stale"},
		{"restarting unwatched", looplock.Status{State: looplock.Draining, RestartTo: failed, Rev: rev}, false, "loop restarting"},
		{"restarting watched", looplock.Status{State: looplock.Draining, Watch: true, RestartTo: failed}, false, "loop restarting"},
		{"stop drain", looplock.Status{State: looplock.Draining, Inflight: []string{"a", "b"}}, false, "loop draining"},
	} {
		for _, w := range []int{120, 30} {
			m := sized(t, w, 30)
			m.loop, m.loopStarting = c.st, c.starting
			if got := ansi.Strip(m.loopSegment()); got != c.want {
				t.Errorf("%s: segment = %q, want %q", c.name, got, c.want)
			}
			if got := ansi.Strip(m.headerRight(w)); !strings.Contains(got, c.want) {
				t.Errorf("%s at %d: header %q lacks %q", c.name, w, got, c.want)
			}
		}
	}
	if !stoppable(looplock.Status{State: looplock.Limited}) {
		t.Error("a limited loop must be stoppable from o")
	}
}

// The tick hands each alive session its bead's plain SBRN (no dot, no ANSI) as
// status-left; a discussion keeps its Robin form; a dead session gets nothing.
func TestBarStatesLeft(t *testing.T) {
	beads := []bd.Bead{
		{ID: "a", Kind: contract.KindErrand, Title: "Fix it", Status: "in_progress", Priority: 1},
		{ID: "d", Kind: contract.KindDiscussion, Title: "Why?", Status: "open"},
		{ID: "x", Kind: contract.KindErrand, Title: "Dead", Status: "open"},
	}
	sess := map[string]session.Info{"a": {State: session.Alive}, "d": {State: session.Alive}}
	_, left := barStates(beads, sess)
	want := map[string]string{"a": "◐ ERRAND P1 · Fix it · a", "d": "Why? · Robin discussion"}
	if !maps.Equal(left, want) {
		t.Errorf("left = %q, want %q", left, want)
	}
}

// An old log whose newest graph.push* line is graph.push_failed shows no warning and drops out of the digest.
func TestHeaderIgnoresOldGraphPushFailed(t *testing.T) {
	ev := eventlog.Event{Msg: "graph.push_failed", Time: time.Unix(1, 0), Raw: map[string]any{}}
	if inDigest(ev) {
		t.Error("graph.push_failed must not be in the digest")
	}
	m := sized(t, 160, 30)
	m.digest = []eventlog.Event{ev}
	if strings.Contains(header(m), "graph push failed") {
		t.Errorf("header %q warns of an old graph.push_failed", header(m))
	}
}

// The refresh reads bd ready's frontier, the open Containers' landed trailers (by Container id)
// and the walk ancestors the snapshot lacks, a closed parent outside the default set.
func TestLoadReadsFrontierLandedAndAncestors(t *testing.T) {
	m := sized(t, 100, 30)
	graph(t).Seed(
		bd.Bead{ID: "ch", Status: "in_progress", Kind: contract.KindChart},
		bd.Bead{ID: "cp", Status: "in_progress", Kind: contract.KindCheckpoint, Parent: "gone"},
		bd.Bead{ID: "ld", Status: "open", Kind: contract.KindBuild, Parent: "cp", Labels: []string{"paused:manual"}},
		bd.Bead{ID: "gone", Status: "closed"},
	)
	var lines []string
	seam(t, &readLanded, func(l []string) (map[string]string, error) {
		lines = l
		return map[string]string{"Chart: ch": "abc", "Checkpoint: cp": "def"}, nil
	})
	msg, ok := m.loadSlow()().(loadedMsg)
	if !ok {
		t.Fatal("load did not return a loadedMsg")
	}
	if !slices.Equal(idsOf(msg.frontier), []string{"ld"}) {
		t.Errorf("frontier = %v, want bd ready's result", idsOf(msg.frontier))
	}
	if want := map[string]string{"ch": "abc", "cp": "def"}; !maps.Equal(msg.landed, want) {
		t.Errorf("landed = %v, want %v", msg.landed, want)
	}
	if !slices.Equal(lines, []string{"Chart: ch", "Checkpoint: cp"}) {
		t.Errorf("trailer greps = %v, want one per open Chart and Checkpoint", lines)
	}
	if _, ok := msg.ancestors["gone"]; !ok {
		t.Errorf("ancestors = %v, want the missing hop resolved", msg.ancestors)
	}
	m, _ = send(t, m, msg)
	if g := m.gateData(); len(g.frontier) != 1 || g.landed["ch"] != "abc" || g.ancestors["gone"].ID != "gone" {
		t.Errorf("gateData lacks the new reads: %+v", g)
	}
}

func idsOf(bs []bd.Bead) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

// A deep descendant gets its effective level from an open Initiative above its Checkpoint:
// an unclosed ancestor is always in the load, so the walk finds it among the rows.
func TestLoadReadsOpenContainerAncestorForEffectivePriority(t *testing.T) {
	recents := filepath.Join(t.TempDir(), "recents.json") // absent: reads as empty, so no stale claim of ini
	seam(t, &recentsPath, func() string { return recents })
	m := sized(t, 100, 30)
	graph(t).Seed(
		bd.Bead{ID: "ini", Status: "open", Kind: contract.KindInitiative, Priority: 0},
		bd.Bead{ID: "cp", Status: "open", Kind: contract.KindCheckpoint, Priority: 2, Parent: "ini"},
		bd.Bead{ID: "b", Status: "open", Kind: contract.KindBuild, Priority: 3, Parent: "cp"},
	)
	msg, ok := m.loadSlow()().(loadedMsg)
	if !ok {
		t.Fatal("load did not return a loadedMsg")
	}
	m, _ = send(t, m, msg)
	g := m.gateData()
	if lvl, src := g.effectivePriority(g.beadByID("b")); lvl != 0 || src != "ini" {
		t.Errorf("effective = P%d from %q, want P0 from ini", lvl, src)
	}
}

// A doctor-stop reason read from the lock shows on the tab bar, the loop menu rows
// and the status line while the loop is off, and clears once the next loop writes
// its lock without it.
func TestLoopStoppedForShowsUntilNextStart(t *testing.T) {
	const why = "upgraded to 1.3.0 but its doctor tripped; run `mugicrew doctor fix`"
	m := sized(t, 200, 30)
	m.loop = looplock.Status{State: looplock.Off, StoppedFor: why}
	if got := ansi.Strip(m.loopSegment()); got != "loop stopped" {
		t.Errorf("segment = %q, want loop stopped", got)
	}
	if rows := ansi.Strip(strings.Join(loopStatusRows(m.loop, 100), "\n")); !strings.Contains(rows, "mugicrew doctor fix") {
		t.Errorf("loop rows %q lack the reason", rows)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, why) {
		t.Errorf("status line lacks the reason:\n%s", v)
	}
	m.status = "closed a bead"
	if v := ansi.Strip(m.View()); !strings.Contains(v, why) {
		t.Errorf("a later status message hid the reason:\n%s", v)
	}
	m.status = ""
	m.loop = looplock.Status{State: looplock.On, Pid: 1}
	if v := ansi.Strip(m.View()); strings.Contains(v, "doctor fix") {
		t.Errorf("reason still shown after the next loop start:\n%s", v)
	}
}

// readBehind captures the land sha of the container behind a Build's closed cross-Checkpoint
// blocker, and whether the Checkpoint tip holds it; the Build's own Checkpoint is skipped.
func TestReadBehindCapturesLandAndAncestry(t *testing.T) {
	oL, oC := readLanded, readContains
	t.Cleanup(func() { readLanded, readContains = oL, oC })
	readLanded = func(lines []string) (map[string]string, error) {
		return map[string]string{git.TrailerFor("checkpoint", "ocp"): "land1"}, nil
	}
	readContains = func(cp bd.Bead, tip, sha string) (bool, error) { return tip == "t2", nil }
	beads := []bd.Bead{
		{ID: "cp", Kind: contract.KindCheckpoint, Container: true, Status: "open"},
		{ID: "ocp", Kind: contract.KindCheckpoint, Container: true, Status: "closed"},
		{ID: "dep", Kind: contract.KindBuild, Parent: "ocp", Status: "closed"},
		{ID: "sib", Kind: contract.KindBuild, Parent: "cp", Status: "closed"},
		{ID: "b", Kind: contract.KindBuild, Parent: "cp", Status: "open", BlockedBy: []string{"dep", "sib"}},
	}
	landed, contains := readBehind(beads, nil, map[string]string{"cp": "t1"})
	if landed["ocp"] != "land1" || len(landed) != 1 || contains["land1@t1"] || len(contains) != 1 {
		t.Errorf("landed %v contains %v, want ocp→land1 and land1@t1 not on the tip", landed, contains)
	}
	if _, contains = readBehind(beads, nil, map[string]string{"cp": "t2"}); !contains["land1@t2"] {
		t.Errorf("contains %v, want land1@t2 on the tip", contains)
	}
}

// A closed blocker in a landed Checkpoint that the default closed set doesn't load is read
// by id with its parent, so readBehind still captures the land sha and ancestry.
func TestReadBehindBeadsFetchesUnloadedClosedBlocker(t *testing.T) {
	oL, oC := readLanded, readContains
	t.Cleanup(func() { readLanded, readContains = oL, oC })
	readLanded = func([]string) (map[string]string, error) {
		return map[string]string{git.TrailerFor("checkpoint", "ocp"): "land1"}, nil
	}
	readContains = func(bd.Bead, string, string) (bool, error) { return false, nil }
	graph(t).Seed(bd.Bead{ID: "dep", Kind: contract.KindBuild, Parent: "ocp", Status: "closed"},
		bd.Bead{ID: "ocp", Kind: contract.KindCheckpoint, Container: true, Status: "closed"})
	beads := []bd.Bead{
		{ID: "cp", Kind: contract.KindCheckpoint, Container: true, Status: "open"},
		{ID: "b", Kind: contract.KindBuild, Parent: "cp", Status: "open", BlockedBy: []string{"dep"}},
	}
	extra := readBehindBeads(beads)
	if len(extra) != 2 {
		t.Fatalf("extra %v, want dep and ocp", extra)
	}
	landed, contains := readBehind(beads, extra, map[string]string{"cp": "t1"})
	if landed["ocp"] != "land1" || contains["land1@t1"] || len(contains) != 1 {
		t.Errorf("landed %v contains %v, want ocp→land1 off the tip", landed, contains)
	}
}

// TestMainLeavesNoScratchRepo runs this test binary once more, matching no test, with its own TMPDIR:
// TestMain's scratch repo must be gone when the binary exits.
func TestMainLeavesNoScratchRepo(t *testing.T) {
	tmp := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestNoSuchTestExists$")
	cmd.Dir = srcDir
	cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "MUGICREW_TUI_CPU_GUARD=", cpuLogEnv+"=") // the child's reading is not the run's
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child test binary failed: %v\n%s", err, out)
	}
	left, _ := filepath.Glob(filepath.Join(tmp, "tui-test-*"))
	if len(left) != 0 {
		t.Errorf("a tui test run left scratch repos behind: %v", left)
	}
}

// A pair whose container landed in another repo than its Checkpoint is never read, and in the
// lenient reader one failed ancestry read leaves only that pair unread.
func TestReadBehindCrossRepoAndPerPairTolerance(t *testing.T) {
	oL, oC, oR := readLanded, readContains, repoOf
	t.Cleanup(func() { readLanded, readContains, repoOf = oL, oC, oR })
	readLanded = func([]string) (map[string]string, error) {
		return map[string]string{git.TrailerFor("checkpoint", "xcp"): "lx", git.TrailerFor("checkpoint", "ocp"): "lo"}, nil
	}
	repoOf = func(b bd.Bead) git.Repo {
		if b.ID == "xcp" {
			return "other"
		}
		return "main"
	}
	readContains = func(_ bd.Bead, _, sha string) (bool, error) {
		if sha == "lx" {
			return false, errors.New("unknown commit")
		}
		return true, nil
	}
	beads := []bd.Bead{
		{ID: "cp", Kind: contract.KindCheckpoint, Container: true, Status: "open"},
		{ID: "xcp", Kind: contract.KindCheckpoint, Container: true, Status: "closed"},
		{ID: "ocp", Kind: contract.KindCheckpoint, Container: true, Status: "closed"},
		{ID: "xd", Kind: contract.KindBuild, Parent: "xcp", Status: "closed"},
		{ID: "od", Kind: contract.KindBuild, Parent: "ocp", Status: "closed"},
		{ID: "b", Kind: contract.KindBuild, Parent: "cp", Status: "open", BlockedBy: []string{"xd", "od"}},
	}
	tips := map[string]string{"cp": "t1"}
	if _, contains, err := readBehindStrict(beads, nil, tips); err != nil || !contains["lo@t1"] || len(contains) != 1 {
		t.Errorf("strict: contains %v err %v, want only lo@t1 and no error", contains, err)
	}
	repoOf = func(bd.Bead) git.Repo { return "main" } // same repo: the failing read now counts
	if _, _, err := readBehindStrict(beads, nil, tips); err == nil {
		t.Error("strict: want the same-repo ancestry failure to be an error")
	}
	if _, contains := readBehind(beads, nil, tips); !contains["lo@t1"] || len(contains) != 1 {
		t.Errorf("lenient: contains %v, want the other pair's fact kept", contains)
	}
}
