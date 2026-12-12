package brook

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/jira"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/promptguard"
)

// stubHarness records the Invocation Launch composes, so the prompt is asserted
// without spawning claude. Mirrors sanji_test's stubHarness.
type stubHarness struct{ inv contract.Invocation }

func (h *stubHarness) Run(contract.Ctx, contract.Invocation) (contract.Result, error) {
	return contract.Result{}, nil
}
func (h *stubHarness) LaunchCommand(inv contract.Invocation) (contract.LaunchCommand, error) {
	h.inv = inv
	return contract.AgentCommand{Argv: []string{"claude", inv.Prompt}}, nil
}
func (h *stubHarness) ResumeCommand(string, bool) (contract.AgentCommand, error) {
	return contract.AgentCommand{}, nil
}

type stubCtx struct{ h contract.Harness }

func (c stubCtx) Harness() contract.Harness { return c.h }

// launch renders Brook's Errand session as the TUI does: through WithClosingLine.
func launch(t *testing.T, kind contract.Kind) (*stubHarness, error) {
	t.Helper()
	h := &stubHarness{}
	_, err := Brook{}.Launch(contract.WithClosingLine(stubCtx{h}), contract.Bead{ID: "ws-task", Kind: kind})
	return h, err
}

// Launch(errand) is one agent session anchored to the Errand (Spec D2).
func TestLaunchErrandComposesSession(t *testing.T) {
	h, err := launch(t, contract.KindErrand)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if h.inv.BeadID != "ws-task" {
		t.Errorf("Invocation must anchor to the Errand id, got %q", h.inv.BeadID)
	}
}

// Brook owns only errand: any other kind is a loud error, as in Franky.
func TestLaunchNonErrandIsLoudError(t *testing.T) {
	for _, k := range contract.Kinds {
		if k == contract.KindErrand {
			continue
		}
		if _, err := launch(t, k); err == nil {
			t.Errorf("Launch(%q) must be a loud error, got nil", k)
		}
	}
}

// Errand is HITL-only: the loop never runs one (FR19).
func TestRunIsLoudHITLError(t *testing.T) {
	if err := (Brook{}).Run(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-errand", Kind: contract.KindErrand}); err == nil {
		t.Fatal("Run of an Errand must return a loud error, got nil")
	}
}

// Spec D1: the guide closes an Errand completed, and an Errand Go already
// closed is done at resume (step 0) and at Done (re-read, no second close).
func TestErrandPromptClosesCompletedAndHandlesClosed(t *testing.T) {
	h, err := launch(t, contract.KindErrand)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	for _, want := range []string{
		"bd close ws-task --reason completed",
		"0. Run `bd show ws-task` first. If the Errand is already closed",
		"say no step needs walking, and end the session\n   without writing any record",
		"re-read it with `bd show ws-task`. If it is already closed, say\n   so, name its close reason",
		"do not close it again",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("Errand prompt missing %q", want)
		}
	}
}

// The rendered guide prompt pins the settled behaviour (Spec D3): the
// bead, the closing line, the three markers, the shell-agnostic hidden prompt,
// the pass/stuck/amended comment shapes and the never-record list (FR 32).
func TestErrandPromptPinsGuide(t *testing.T) {
	h, err := launch(t, contract.KindErrand)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	for _, want := range []string{
		"bd show ws-task",
		contract.ClosingLine(),
		"[irreversible]", "[elevated]", "[secret]",
		"bash -c '",
		`bd comments add ws-task "step N (<title>) passed: <check gist> → <value-free observation>"`,
		`bd comments add ws-task "step N (<title>) stuck: <what failed and what was tried>"`,
		`bd comments add ws-task "step N amended: <why>"`,
		"Never record a secret value, token, password, private key, credentialed URL or raw check output",
		"signal-filing.md",
		"filed with\n--order none",
		"bd close ws-task",
		"crew doc errand-body.md",
		"`r` on that Chart's or Checkpoint's row in the TUI",
		"Never run the mugicrew rebase verb yourself",
		"never merge or rebase a container branch by hand",
		"hand off to the Stuck exit",
		"merge a merge request on the Forge",
		contract.DraftInstruction("ws-task"),
		"mugicrew pivot raise ws-task",
		"the Checkpoint this Errand is bound to (a `checkpoint:<id>` label",
		"bound first, else held",
		"git diff main...checkpoint/<id>", "git show checkpoint/<id>:<path>",
		"unsure: Signal",
		"Raised by Errand ws-task, step N (<title>)", "Unblocks Errand ws-task step N",
		"*raise*", "*file an offshoot Signal instead*", "*neither*",
		"freezes the whole Checkpoint",
		"raised pivot <id> + Critique <id> on Checkpoint <id>, wait for Critique <id> to close",
		"never both",
		"bd dep list <cp> --direction=down -t blocks --json",
		"names the SAME FR", "--merge-into <pivot> <evidence-file> --critique <file>",
		"raised Critique <id> merged into pivot <id> on Checkpoint <id>, wait for Critique <id> to close",
		"enter on its row resumes it",
		"pivot <id> dismissed", "amended:",
		"`X` in the TUI, or `mugicrew withdraw ws-task`, never a hand\n`bd close`",
		"withdrawing the Errand releases that Checkpoint's land",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("Errand prompt missing %q", want)
		}
	}
	if strings.Contains(p, "read -p") && !strings.Contains(p, "bash -c 'read") {
		t.Error("a hidden prompt must be wrapped in bash -c, never a bare read -p (breaks under zsh)")
	}
	if strings.Count(p, contract.ClosingLine()) != 1 {
		t.Error("the closing line must appear exactly once")
	}
}

// Spec D6 over the rendered Errand prompt: no skill call, no ADR
// citation, no kind-prefixed title, every crew-doc reference resolves.
func TestErrandPromptSkillFree(t *testing.T) {
	got := errandPrompt(contract.Bead{ID: "mc-x", Kind: contract.KindErrand})
	promptguard.Check(t, "task", got)
	if refs := promptguard.CrewDocRefs(got); !slices.Contains(refs, "errand-body.md") {
		t.Errorf("Errand prompt reads no crew doc errand-body.md (refs %q)", refs)
	}
}

type pubCtx struct {
	stubCtx
	closed *[]string
}

func (p pubCtx) CloseOnPublish(r string)     { *p.closed = append(*p.closed, r) }
func (p pubCtx) EdgeOnPublish(contract.Edge) {}

// seedLatch seeds a per-test fake holding the latch ws-l (body, labels), plus an open
// bead waiting on it when openBlocked. It returns the fake.
func seedLatch(t *testing.T, body string, openBlocked bool, labels ...string) *bdtest.Fake {
	t.Helper()
	g := bdtest.New(t, bd.Bead{ID: "ws-l", Kind: contract.KindLatch, Status: "open", Title: "Jira ABC-1 is done", Description: body, Labels: labels})
	if openBlocked {
		g.Seed(bd.Bead{ID: "ws-w", Kind: contract.KindBuild, Status: "open", BlockedBy: []string{"ws-l"}})
	}
	return g
}

// installJira installs the Jira seams: the site and a read returning item, jerr, counting reads.
func installJira(t *testing.T, item jira.Item, jerr error) *int {
	t.Helper()
	reads := new(int)
	oSite, oRead := jiraSite, readJira
	t.Cleanup(func() { jiraSite, readJira = oSite, oRead })
	jiraSite = func() string { return "acme.atlassian.net" }
	readJira = func(key, site string) (jira.Item, error) { *reads++; return item, jerr }
	return reads
}

// latchRun seeds the latch graph and the Jira seams, then runs Brook over it: it returns the Run
// error, the Publisher closes, the fake and the Jira read count.
func latchRun(t *testing.T, body string, openBlocked bool, item jira.Item, jerr error) (err error, published []string, g *bdtest.Fake, reads int) {
	t.Helper()
	g = seedLatch(t, body, openBlocked)
	n := installJira(t, item, jerr)
	err = Brook{}.Run(pubCtx{closed: &published}, contract.Bead{ID: "ws-l", Kind: contract.KindLatch})
	return err, published, g, *n
}

// closedDirect is the reasons the latch was closed with directly through bd (no Publisher).
func closedDirect(g *bdtest.Fake) (reasons []string) {
	for _, b := range g.ClosedByRun() {
		reasons = append(reasons, b.CloseReason)
	}
	return
}

// writeCalls is the fake's label and close writes in order, without reads.
func writeCalls(g *bdtest.Fake) (out []string) {
	for _, c := range g.Calls() {
		if strings.HasPrefix(c, "AddLabels ") || strings.HasPrefix(c, "RemoveLabel ") || strings.HasPrefix(c, "Close ") {
			out = append(out, c)
		}
	}
	return
}

// labelsOf is the latch's sorted labels now.
func labelsOf(g *bdtest.Fake) []string {
	l := slices.Clone(g.Bead("ws-l").Labels)
	slices.Sort(l)
	return l
}

func sorted(l ...string) []string { slices.Sort(l); return l }

const watches = "Watches: jira ABC-1\nhttps://acme.atlassian.net/browse/ABC-1\n\nsummary"

func TestLatchOrphanClosesWithoutJiraRead(t *testing.T) {
	err, pub, _, reads := latchRun(t, watches, false, jira.Item{}, nil)
	if err != nil || reads != 0 || len(pub) != 1 || pub[0] != "orphaned: no open bead waits on jira ABC-1" {
		t.Fatalf("err=%v reads=%d published=%q", err, reads, pub)
	}
}

func TestLatchDoneClosesWithReason(t *testing.T) {
	err, pub, _, _ := latchRun(t, watches, true, jira.Item{Key: "ABC-1", Status: "Closed", Category: "done"}, nil)
	if err != nil || len(pub) != 1 || pub[0] != "completed: jira ABC-1 reached Closed (Done)" {
		t.Fatalf("err=%v published=%q", err, pub)
	}
}

func TestLatchNotDoneStaysOpen(t *testing.T) {
	err, pub, g, reads := latchRun(t, watches, true, jira.Item{Status: "In Progress", Category: "indeterminate"}, nil)
	direct := closedDirect(g)
	if err != nil || reads != 1 || len(pub)+len(direct) != 0 {
		t.Fatalf("err=%v reads=%d published=%q direct=%q", err, reads, pub, direct)
	}
}

func TestLatchReadErrorIsReturned(t *testing.T) {
	err, pub, g, _ := latchRun(t, watches, true, jira.Item{}, errors.New("boom"))
	direct := closedDirect(g)
	if err == nil || len(pub)+len(direct) != 0 {
		t.Fatalf("err=%v published=%q direct=%q", err, pub, direct)
	}
	for _, want := range []string{"jira ABC-1 could not be read", "boom", "gone", "forbidden", "unreachable", "mugicrew withdraw ws-l"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestLatchBadWatchesLineIsError(t *testing.T) {
	for _, body := range []string{"", "no watches here", "Watches: github ABC-1", "Watches: jira"} {
		if err, _, _, reads := latchRun(t, body, true, jira.Item{}, nil); err == nil || reads != 0 {
			t.Errorf("body %q: err=%v reads=%d", body, err, reads)
		}
	}
}

func TestLatchClosesDirectlyWithoutPublisher(t *testing.T) {
	g := seedLatch(t, watches, true)
	installJira(t, jira.Item{Status: "Done", Category: "done"}, nil)
	err := (Brook{}).Run(stubCtx{}, contract.Bead{ID: "ws-l", Kind: contract.KindLatch})
	if got := g.Bead("ws-l"); err != nil || got.Status != "closed" || got.CloseReason != "completed: jira ABC-1 reached Done (Done)" {
		t.Fatalf("err=%v latch %q %q", err, got.Status, got.CloseReason)
	}
}

func TestRunStillErrorsForOtherKinds(t *testing.T) {
	for _, k := range []contract.Kind{contract.KindErrand, contract.KindBuild} {
		if err := (Brook{}).Run(stubCtx{}, contract.Bead{ID: "x", Kind: k}); err == nil {
			t.Errorf("Run(%q) must error", k)
		}
	}
}

const mrWatches = "Watches: mr gitlab.com/grp/sub/proj!7\nhttps://gitlab.com/grp/sub/proj/-/merge_requests/7\n\ntitle"

// installMR installs the MR read; it counts reads and checks the project and iid.
func installMR(t *testing.T, state string, rerr error) *int {
	t.Helper()
	reads := new(int)
	oRead := readMR
	t.Cleanup(func() { readMR = oRead })
	readMR = func(p forge.Project, iid int) (*forge.MR, error) {
		*reads++
		if p.Path() != "grp/sub/proj" || iid != 7 {
			t.Fatalf("read %v!%d", p, iid)
		}
		return &forge.MR{State: state}, rerr
	}
	return reads
}

// mrRun seeds an MR latch carrying labels and the MR read, then runs Brook over it: it returns
// the Run error, the published closes, the fake and the MR read count.
func mrRun(t *testing.T, openBlocked bool, state string, rerr error, labels ...string) (err error, published []string, g *bdtest.Fake, reads int) {
	t.Helper()
	g = seedLatch(t, mrWatches, openBlocked, labels...)
	n := installMR(t, state, rerr)
	err = Brook{}.Run(pubCtx{closed: &published}, contract.Bead{ID: "ws-l", Kind: contract.KindLatch})
	return err, published, g, *n
}

func TestMRLatch(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name       string
		state      string
		rerr       error
		labels     []string
		wantErr    string
		wantClosed []string
		wantLabels []string
		wantOrder  []string // the latch's label writes in order, when the order is the subject
		wantCause  string   // cause= on the event
		wantEvent  string   // effort.paused / effort.resumed
		wantAttrs  []string
	}{
		{name: "merged", state: forge.StateMerged, wantClosed: []string{"completed: mr grp/sub/proj!7 merged"}},
		{name: "opened", state: forge.StateOpened},
		{name: "opened lifts unmet", state: forge.StateOpened, labels: []string{"paused:unmet", "unmet:mr"}, wantLabels: []string{}, wantCause: "unmet", wantEvent: "effort.resumed"},
		{name: "closed pauses unmet", state: forge.StateClosed, wantOrder: []string{"AddLabels ws-l", "AddLabels ws-l"}, wantLabels: []string{"paused:unmet", "unmet:mr"}, wantCause: "unmet", wantEvent: "effort.paused", wantAttrs: []string{"grp/sub/proj!7", "state=closed"}},
		{name: "not found pauses unmet", rerr: fmt.Errorf("get: %w", forge.ErrNotFound), wantLabels: []string{"paused:unmet", "unmet:mr"}, wantCause: "unmet", wantEvent: "effort.paused", wantAttrs: []string{"grp/sub/proj!7", "state=not-found"}},
		{name: "closed again keeps its case", state: forge.StateClosed, labels: []string{"paused:unmet", "unmet:mr"}, wantLabels: []string{"paused:unmet", "unmet:mr"}, wantCause: "unmet", wantEvent: "effort.paused"},
		{name: "closed replaces another case", state: forge.StateClosed, wantOrder: []string{"AddLabels ws-l", "RemoveLabel ws-l", "AddLabels ws-l"}, labels: []string{"paused:unmet", "unmet:environment"}, wantLabels: []string{"paused:unmet", "unmet:mr"}, wantCause: "unmet", wantEvent: "effort.paused"},
		{name: "other state", state: "locked", wantErr: "unexpected state"},
		{name: "other read error", rerr: boom, wantErr: "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evs := captureEvents(t)
			err, pub, g, _ := mrRun(t, true, tc.state, tc.rerr, tc.labels...)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err=%v, want %q", err, tc.wantErr)
			}
			if !slices.Equal(pub, tc.wantClosed) || !slices.Equal(labelsOf(g), sorted(tc.wantLabels...)) {
				t.Fatalf("closed=%q labels=%q, want %q %q", pub, labelsOf(g), tc.wantClosed, tc.wantLabels)
			}
			if tc.wantOrder != nil && !slices.Equal(writeCalls(g), tc.wantOrder) {
				t.Errorf("writes %q, want %q", writeCalls(g), tc.wantOrder)
			}
			if b := g.Bead("ws-l"); b.Status == "closed" {
				t.Errorf("latch closed directly (%q); the Publisher owns the close", b.CloseReason)
			}
			if tc.wantCause != "" && !strings.Contains(evs.String(), "cause="+tc.wantCause) {
				t.Errorf("events %q lack cause=%s", evs.String(), tc.wantCause)
			}
			if tc.wantEvent != "" && !strings.Contains(evs.String(), tc.wantEvent) {
				t.Errorf("events %q lack %s", evs.String(), tc.wantEvent)
			}
			for _, w := range tc.wantAttrs {
				if !strings.Contains(evs.String(), w) {
					t.Errorf("events %q lack %q", evs.String(), w)
				}
			}
		})
	}
	err, pub, _, reads := mrRun(t, false, forge.StateMerged, nil)
	if err != nil || reads != 0 || len(pub) != 1 || pub[0] != "orphaned: no open bead waits on mr grp/sub/proj!7" {
		t.Fatalf("orphan: %v %v %d", err, pub, reads)
	}
}

// captureEvents routes slog to the returned buffer for the test.
func captureEvents(t *testing.T) *strings.Builder {
	t.Helper()
	buf := &strings.Builder{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return buf
}

func TestWatchesParse(t *testing.T) {
	const mr = "gitlab.com/grp/sub/proj!7"
	cases := []struct {
		line, sys, item, cond, err string
	}{
		{"Watches: jira ABC-1", "jira", "ABC-1", "", ""},
		{"Watches: mr " + mr, "mr", mr, "", ""},
		{mrWatches, "mr", mr, "", ""},
		{"Watches: mr " + mr + " deployed:prod", "mr", mr, "deployed:prod", ""},
		{"Watches: mr " + mr + " merged", "", "", "", `latch watches unknown condition "merged"`},
		{"Watches: mr " + mr + " deployed:", "", "", "", `latch watches unknown condition "deployed:"`},
		{"Watches: mr " + mr + " bogus", "", "", "", `latch watches unknown condition "bogus"`},
		{"Watches: jira ABC-1 deployed:prod", "", "", "", `latch watches unknown condition "deployed:prod"`},
		{"Watches: mr " + mr + " deployed:prod extra", "", "", "", `latch watches unknown condition "extra"`},
		{"Watches: mr " + mr + " deployed:prod extra more", "", "", "", `latch watches unknown condition "extra"`},
		{"Watches: github ABC-1", "", "", "", `latch watches unknown system "github"`},
	}
	for _, c := range cases {
		s, i, cond, err := Watches(c.line)
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%q: err=%v, want %q", c.line, err, c.err)
			}
			continue
		}
		if err != nil || s != c.sys || i != c.item || cond != c.cond {
			t.Errorf("%q: %s %s %s %v", c.line, s, i, cond, err)
		}
	}
}

const drWatches = "Watches: mr gitlab.com/grp/sub/proj!7 deployed:prod\nEnvironment: 12\nhttps://gitlab.com/grp/sub/proj/-/merge_requests/7\n\ntitle"

// drFakes scripts the Forge reads of a deploy-reach check and counts them.
type drFakes struct {
	mr       *forge.MR
	mrErr    error
	unnamed  *forge.UnnamedLanding
	landErr  error
	deployed string
	depErr   error
	in       bool
	inErr    error
	reads    []string
}

// drRun seeds a deploy-reach latch carrying labels and scripts the Forge reads from f, then runs
// Brook over it: it returns the Run error, the published closes and the fake.
func drRun(t *testing.T, body string, openBlocked bool, f *drFakes, labels ...string) (err error, published []string, g *bdtest.Fake) {
	t.Helper()
	g = seedLatch(t, body, openBlocked, labels...)
	oRead, oLand, oDep, oIn := readMR, landedCommit, readDeployed, containsCommit
	t.Cleanup(func() { readMR, landedCommit, readDeployed, containsCommit = oRead, oLand, oDep, oIn })
	readMR = func(p forge.Project, iid int) (*forge.MR, error) {
		f.reads = append(f.reads, "mr")
		return f.mr, f.mrErr
	}
	landedCommit = func(p forge.Project, mr *forge.MR) (string, *forge.UnnamedLanding, error) {
		f.reads = append(f.reads, "landed")
		return "land1", f.unnamed, f.landErr
	}
	readDeployed = func(p forge.Project, id int) (string, error) {
		f.reads = append(f.reads, fmt.Sprintf("env%d", id))
		return f.deployed, f.depErr
	}
	containsCommit = func(p forge.Project, landed, deployed string) (bool, error) {
		f.reads = append(f.reads, "contains")
		if landed != "land1" || deployed != f.deployed {
			t.Errorf("contains(%q, %q)", landed, deployed)
		}
		return f.in, f.inErr
	}
	err = Brook{}.Run(pubCtx{closed: &published}, contract.Bead{ID: "ws-l", Kind: contract.KindLatch})
	return
}

func TestDeployReachLatch(t *testing.T) {
	boom := errors.New("boom")
	merged := &forge.MR{State: forge.StateMerged}
	notFound := fmt.Errorf("get: %w", forge.ErrNotFound)
	for _, tc := range []struct {
		name       string
		f          drFakes
		labels     []string
		wantErr    string
		wantClosed []string
		wantLabels []string
		wantEvents []string
		wantReads  string
	}{
		{name: "mr 404", f: drFakes{mrErr: notFound}, wantLabels: []string{"paused:unmet", "unmet:mr"}, wantEvents: []string{"effort.paused", "state=not-found"}, wantReads: "mr"},
		{name: "mr closed", f: drFakes{mr: &forge.MR{State: forge.StateClosed}}, wantLabels: []string{"paused:unmet", "unmet:mr"}, wantEvents: []string{"state=closed"}, wantReads: "mr"},
		{name: "mr opened waits", f: drFakes{mr: &forge.MR{State: forge.StateOpened}}, wantReads: "mr"},
		{name: "mr opened lifts unmet", f: drFakes{mr: &forge.MR{State: forge.StateOpened}}, labels: []string{"paused:unmet", "unmet:mr"}, wantLabels: []string{}, wantEvents: []string{"effort.resumed"}, wantReads: "mr"},
		{name: "mr read error", f: drFakes{mrErr: boom}, wantErr: "boom", wantReads: "mr"},
		{name: "unnameable", f: drFakes{mr: &forge.MR{State: forge.StateMerged}, unnamed: &forge.UnnamedLanding{HeadSHA: "0123456789abcdef", TargetBranch: "main"}},
			wantLabels: []string{"paused:unmet", "unmet:landed-commit"}, wantReads: "mr landed",
			wantEvents: []string{"effort.paused", "sha=01234567", "target=main", "mr grp/sub/proj!7 was fast-forward merged without a squash or merge commit, and its head 01234567 is not on main: mugicrew can't tell which commit it landed; withdraw this Latch"}},
		{name: "verification read error", f: drFakes{mr: merged, landErr: fmt.Errorf("x: %w", forge.ErrNotFound)}, wantErr: "not found", wantReads: "mr landed"},
		{name: "verification read 404 is an error, not unmet", f: drFakes{mr: merged, landErr: fmt.Errorf("x: %w", forge.ErrNoCommonAncestor)}, wantErr: "no common ancestor", wantReads: "mr landed"},
		{name: "environment 404", f: drFakes{mr: merged, depErr: notFound}, wantLabels: []string{"paused:unmet", "unmet:environment"}, wantEvents: []string{"state=environment-gone"}, wantReads: "mr landed env12"},
		{name: "environment read error", f: drFakes{mr: merged, depErr: boom}, wantErr: "boom", wantReads: "mr landed env12"},
		{name: "no successful deployment", f: drFakes{mr: merged}, wantReads: "mr landed env12"},
		{name: "no deployment lifts unmet", f: drFakes{mr: merged}, labels: []string{"paused:unmet", "unmet:environment"}, wantLabels: []string{}, wantReads: "mr landed env12"},
		{name: "contained", f: drFakes{mr: merged, deployed: "dep1", in: true}, wantClosed: []string{"completed: mr grp/sub/proj!7 reached prod"}, wantReads: "mr landed env12 contains"},
		{name: "contained lifts unmet", f: drFakes{mr: merged, deployed: "dep1", in: true}, labels: []string{"paused:unmet", "unmet:landed-commit"}, wantLabels: []string{}, wantEvents: []string{"effort.resumed"}, wantClosed: []string{"completed: mr grp/sub/proj!7 reached prod"}, wantReads: "mr landed env12 contains"},
		{name: "not contained", f: drFakes{mr: merged, deployed: "dep1"}, wantReads: "mr landed env12 contains"},
		{name: "not contained lifts unmet", f: drFakes{mr: merged, deployed: "dep1"}, labels: []string{"paused:unmet", "unmet:mr"}, wantLabels: []string{}, wantReads: "mr landed env12 contains"},
		{name: "environment 404 replaces mr case", f: drFakes{mr: merged, depErr: notFound}, labels: []string{"paused:unmet", "unmet:mr"}, wantLabels: []string{"paused:unmet", "unmet:environment"}, wantReads: "mr landed env12"},
		{name: "merge base 404 is an error", f: drFakes{mr: merged, deployed: "dep1", inErr: forge.ErrNoCommonAncestor}, wantErr: "no common ancestor", wantReads: "mr landed env12 contains"},
		{name: "contains read error", f: drFakes{mr: merged, deployed: "dep1", inErr: boom}, wantErr: "boom", wantReads: "mr landed env12 contains"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evs := captureEvents(t)
			f := tc.f
			err, pub, g := drRun(t, drWatches, true, &f, tc.labels...)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err=%v, want %q", err, tc.wantErr)
			}
			if !slices.Equal(pub, tc.wantClosed) || !slices.Equal(labelsOf(g), sorted(tc.wantLabels...)) {
				t.Fatalf("closed=%q labels=%q, want %q %q", pub, labelsOf(g), tc.wantClosed, tc.wantLabels)
			}
			if got := strings.Join(f.reads, " "); got != tc.wantReads {
				t.Errorf("reads %q, want %q", got, tc.wantReads)
			}
			for _, w := range tc.wantEvents {
				if !strings.Contains(evs.String(), w) {
					t.Errorf("events %q lack %q", evs.String(), w)
				}
			}
		})
	}
}

func TestDeployReachBadEnvironmentLine(t *testing.T) {
	for name, env := range map[string]string{"missing": "", "malformed": "Environment: prod\n", "zero": "Environment: 0\n"} {
		t.Run(name, func(t *testing.T) {
			f := &drFakes{mr: &forge.MR{State: forge.StateMerged}}
			body := "Watches: mr gitlab.com/grp/sub/proj!7 deployed:prod\n" + env + "https://x\n\ntitle"
			err, pub, g := drRun(t, body, true, f)
			if err == nil || !strings.Contains(err.Error(), "withdraw") || !strings.Contains(err.Error(), "re-file") {
				t.Fatalf("err=%v", err)
			}
			if len(pub)+len(writeCalls(g))+len(f.reads) != 0 {
				t.Errorf("pub=%q writes=%q reads=%q", pub, writeCalls(g), f.reads)
			}
		})
	}
}

func TestDeployReachRechecksVerificationEveryCheck(t *testing.T) {
	f := &drFakes{mr: &forge.MR{State: forge.StateMerged}}
	for i := 0; i < 2; i++ {
		if err, _, _ := drRun(t, drWatches, true, f); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(f.reads, " "); got != "mr landed env12 mr landed env12" {
		t.Errorf("reads %q", got)
	}
}

func TestDeployReachOrphanClosesWithoutItsCondition(t *testing.T) {
	body := "Watches: mr gitlab.com/grp/sub/proj!7 deployed:prod\n\ntitle"
	f := &drFakes{}
	err, pub, _ := drRun(t, body, false, f)
	if err != nil || len(f.reads) != 0 || len(pub) != 1 || pub[0] != "orphaned: no open bead waits on mr grp/sub/proj!7" {
		t.Fatalf("err=%v pub=%q reads=%q", err, pub, f.reads)
	}
}

// A bound Errand's prompt names the tree Go cut and the commit it was cut at, says the
// Steps run there and that the guide commits and checks out nothing, and keeps the
// no-worktree, no-commit, no-integrate rule; an unbound Errand's prompt is unchanged.
func TestErrandPromptNamesABoundTree(t *testing.T) {
	bound := &stubHarness{}
	if _, err := (Brook{}).Launch(contract.WithClosingLine(stubCtx{bound}), contract.Bead{ID: "ws-task", Kind: contract.KindErrand, Tree: "/tmp/mugicrew-wt-9/wt", Sha: "0123abc"}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := bound.inv.Prompt
	for _, want := range []string{
		"/tmp/mugicrew-wt-9/wt", "0123abc",
		"Run every Step's commands in the\ntree at",
		"make no\ncommits in it, and never check a branch out from it",
		"you make no worktree, no commits and no integrate",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("bound prompt missing %q", want)
		}
	}
	unbound, err := launch(t, contract.KindErrand)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if strings.Contains(unbound.inv.Prompt, "Where the Steps run") {
		t.Error("unbound prompt carries the bound-tree section")
	}
	if got, want := strings.Replace(p, "## Where the Steps run", "", 1), unbound.inv.Prompt; len(got) <= len(want) {
		t.Error("bound prompt is not an addition to the unbound one")
	}
}

// A landed binding's prompt carries the one note: the Checkpoint landed and the Errand
// runs at the repo root against mainline; it names no tree.
func TestErrandPromptNotesALandedBinding(t *testing.T) {
	h := &stubHarness{}
	if _, err := (Brook{}).Launch(contract.WithClosingLine(stubCtx{h}), contract.Bead{ID: "ws-task", Kind: contract.KindErrand, Landed: "cp-1"}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	if strings.Count(p, "has landed") != 1 || !strings.Contains(p, "cp-1") || !strings.Contains(p, "against mainline") {
		t.Errorf("landed prompt lacks the one note:\n%s", p)
	}
	if strings.Contains(p, "tree at") {
		t.Error("landed prompt names a tree")
	}
}
