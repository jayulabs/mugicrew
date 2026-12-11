package luffy

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/approvalmode"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/promptguard"
	"jayulabs.org/mugicrew/registry"
)

// stubHarness records the Invocation the Launch path composes so we can assert
// the prompt without spawning claude. Mirrors sanji_test's stubHarness.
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

// Launch(approval) → one agent-variety command anchored to the bead, whose prompt
// carries the decision-packet assembly (diff + clean-review evidence + critique
// history), the advisory HEAD-vs-pin staleness note, and the approve-only close
// contract. Pinned so an edit can't silently drop a leg of the contract.
func TestLaunchApprovalComposesSession(t *testing.T) {
	stubGraph(t, "", nil)
	h := &stubHarness{}
	lc, err := Luffy{}.Launch(stubCtx{h}, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if _, ok := lc.(contract.AgentCommand); !ok {
		t.Fatalf("Launch must return the agent variety, got %T", lc)
	}
	if h.inv.BeadID != "ws-appr" {
		t.Errorf("Invocation must anchor to the approval id, got %q", h.inv.BeadID)
	}
	p := h.inv.Prompt
	for _, want := range []string{
		"ws-appr",                               // anchored to the bead
		"git diff main...checkpoint/",           // the diff leg of the packet (FR32)
		"kind:review",                           // clean-review evidence (FR32)
		"kind:critique",                         // critique history / rework trail (FR32)
		"Commit:",                               // the inherited pin the packet is about
		"crew doc approval-body.md",             // the Decision Packet template
		"HEAD advanced since this was reviewed", // advisory staleness, no gate (FR35)
		"bd close ws-appr --reason=approved",    // approve-only close (FR34/FR36)
		"explicit",                              // ... only on the human's explicit OK (FR34)
		"open",                                  // decline = leave it open, fail-safe (FR36)
	} {
		if !strings.Contains(p, want) {
			t.Errorf("approval prompt missing %q", want)
		}
	}
	// The pin is read-only: the prompt must never author a re-pin.
	if strings.Contains(p, "CommitPin") || strings.Contains(p, "--notes") {
		t.Errorf("approval prompt must not alter the inherited pin: %q", p)
	}
}

// Spec FR10: the description Luffy writes keeps the Commit: pin line verbatim
// and first, then a blank line, then the Decision Packet, in one bd update.
func TestApprovalPromptWritesPinFirstThenPacket(t *testing.T) {
	p := approvalPrompt("ws-appr", false, false, nil, false, false)
	for _, want := range []string{"bd update ws-appr --body-file <body-file>", "Commit: <sha>", "verbatim", "blank line", "Decision Packet"} {
		if !strings.Contains(p, want) {
			t.Errorf("approval prompt missing %q", want)
		}
	}
	if i, j := strings.Index(p, "Commit: <sha> line"), strings.Index(p, "blank line"); i < 0 || j < i {
		t.Errorf("prompt must put the Commit: line before the blank line and packet")
	}
}

// Spec mc-dbxb FR1, FR7, FR9, FR10: the approval prompt shows the packet in a
// sibling doc pane and degrades to inline-only.
func TestApprovalPromptShowsPacketInGlowPane(t *testing.T) {
	p := approvalPrompt("ws-appr", false, false, nil, false, false)
	if strings.Contains(p, "%!") || strings.Contains(p, "--description") {
		t.Errorf("approval prompt has a format artifact or the inline --description:\n%s", p)
	}
	p = strings.Join(strings.Fields(p), " ")
	for _, want := range []string{
		`tmux -S "${MUGICREW_HITL_PANE%%,*}" split-window -t "${MUGICREW_HITL_PANE#*,}" -h -l 40% -P -F '#{pane_id}' "${MUGICREW_MD_RENDERER:-mugicrew doc-pane} '<body-file>'"`,
		`tmux -S "${MUGICREW_HITL_PANE%%,*}" respawn-pane -k -t <doc-pane-id> "${MUGICREW_MD_RENDERER:-mugicrew doc-pane} '<body-file>'"`,
		"split again as on first presentation",
		"If MUGICREW_HITL_PANE is empty or unset, run no tmux at all",
		"If the renderer is not on PATH, skip the pane and say so in one line naming the renderer you looked for",
		"continue inline-only",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("approval prompt missing %q", want)
		}
	}
}

// Spec slice 3: on a Workspace whose trunk is not main, the packet's
// diff commands name the detected mainline, and no {{…}} token is left unfilled.
func TestLaunchApprovalNamesDetectedMainline(t *testing.T) {
	t.Chdir(t.TempDir())
	stubGraph(t, "", nil)
	for _, args := range [][]string{{"init", "-q"}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	h := &stubHarness{}
	if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	for _, want := range []string{"git diff --stat trunk...checkpoint/", "git diff trunk...checkpoint/"} {
		if !strings.Contains(p, want) {
			t.Errorf("approval prompt missing %q", want)
		}
	}
	if strings.Contains(p, "main...") || strings.Contains(p, "{{") {
		t.Errorf("approval prompt names main or keeps a token:\n%s", p)
	}
}

// A non-approval kind is not launchable — Launch is a loud error, mirroring
// Sanji's Launch default arm.
func TestLaunchNonApprovalIsLoudError(t *testing.T) {
	if _, err := (Luffy{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "x", Kind: contract.KindReview}); err == nil {
		t.Fatal("Launch of a non-approval kind must return a loud error, got nil")
	}
}

// Any kind but a Signal or an Approval is no Run kind: a loud error.
func TestRunOtherKindIsLoudError(t *testing.T) {
	if err := (Luffy{}).Run(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-rev", Kind: contract.KindReview}); err == nil {
		t.Fatal("Run of an unowned kind must return a loud error, got nil")
	}
}

const (
	afkPin  = "0123abc"
	afkLine = "auto-approved (AFK, Workspace auto-approve on)"
)

// afkPacket is a written Decision Packet: the pin first, then the sections.
func afkPacket(pin, history string) string {
	return git.CommitPin(pin) + "\n\n## Summary\nbody\n\n### Approval History\nFirst Approval.\n" + history + "\n"
}

// afkRun is the bdtest graph and harness an Approval Run drives: the Approval starts
// open and claimed with only its pin (or initial); the session "writes" body, returns out
// and fails with err.
type afkRun struct {
	f       *bdtest.Fake
	initial string // the Approval description before the session; "" is the bare pin
	body    string // the Approval description after the session
	out     string
	err     error
	closed  bool // the Approval is closed before Run
	swept   bool // the Approval is closed once the session has run
	runs    []contract.Invocation
	closes  []string // the Approval's close, id+" "+reason, once runAFK has returned
}

func stubAFK(t *testing.T, r *afkRun) {
	t.Helper()
	r.f = stubGraph(t, "ws-spec", nil)
	swap(t, &ResolveApproval, fakeDecision(AutoApprove{On: true, Source: "config.toml"}))
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyLocal, nil })
	r.f.Mutate("ws-appr", func(b *bd.Bead) {
		b.Description = git.CommitPin(afkPin)
		if r.initial != "" {
			b.Description = r.initial
		}
		if r.closed {
			b.Status = "closed"
		}
	})
}

// closesOf is how the Approval was closed by the publish: id+" "+reason, nil when it was not.
func closesOf(f *bdtest.Fake) []string {
	if b := f.Bead("ws-appr"); b.Status == "closed" && b.CloseReason == bd.ApprovedReason {
		return []string{b.ID + " " + b.CloseReason}
	}
	return nil
}

type afkHarness struct{ r *afkRun }

func (h afkHarness) Run(_ contract.Ctx, inv contract.Invocation) (contract.Result, error) {
	h.r.runs = append(h.r.runs, inv)
	h.r.f.Mutate("ws-appr", func(b *bd.Bead) {
		b.Description = h.r.body
		if h.r.swept {
			b.Status, b.CloseReason = "closed", "swept"
		}
	})
	return contract.Result{Output: h.r.out}, h.r.err
}
func (afkHarness) LaunchCommand(contract.Invocation) (contract.LaunchCommand, error) { return nil, nil }
func (afkHarness) ResumeCommand(string, bool) (contract.AgentCommand, error) {
	return contract.AgentCommand{}, nil
}

func runAFK(r *afkRun) error {
	stubCtxH := stubCtx{afkHarness{r}}
	err := (Luffy{}).Run(stubCtxH, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval})
	r.closes = closesOf(r.f)
	return err
}

func TestRunApprovalAlreadyClosedDoesNothing(t *testing.T) {
	r := &afkRun{closed: true}
	stubAFK(t, r)
	if err := runAFK(r); err != nil || len(r.runs) != 0 || len(r.closes) != 0 {
		t.Errorf("closed Approval: err %v, runs %d, closes %v; want nothing", err, len(r.runs), r.closes)
	}
}

func TestRunApprovalSweptDuringRunIsDone(t *testing.T) {
	r := &afkRun{swept: true, err: errors.New("killed")}
	stubAFK(t, r)
	if err := runAFK(r); err != nil || len(r.closes) != 0 {
		t.Errorf("swept Approval: err %v, closes %v; want done, nothing closed", err, r.closes)
	}
}

func TestRunApprovalGoodSessionClosesApproved(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "writing\nApproved: ships the footer tint\n\n"}
	stubAFK(t, r)
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(r.runs) != 1 || r.runs[0].BeadID != "ws-appr" || !strings.Contains(r.runs[0].Prompt, "--body-file") {
		t.Errorf("want one AFK session anchored to the Approval, got %+v", r.runs)
	}
	if len(r.closes) != 1 || r.closes[0] != "ws-appr approved" {
		t.Errorf("closes = %v, want [ws-appr approved]", r.closes)
	}
}

func TestRunApprovalBadSessionErrorsWithoutClose(t *testing.T) {
	good := afkPacket(afkPin, afkLine)
	cases := map[string]afkRun{
		"no outcome line":       {body: good, out: "all done"},
		"empty output":          {body: good},
		"outcome not last":      {body: good, out: "Approved: x\nthanks"},
		"moved pin":             {body: afkPacket("deadbee", afkLine), out: "Approved: x"},
		"pin not first":         {body: "intro\n" + good, out: "Approved: x"},
		"packet unwritten":      {body: git.CommitPin(afkPin), out: "Approved: x"},
		"no history line":       {body: afkPacket(afkPin, "nothing"), out: "Approved: x"},
		"history line not last": {body: good + "### Next\nmore\n", out: "Approved: x"},
		"harness error":         {body: good, out: "Approved: x", err: errors.New("boom")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := c
			stubAFK(t, &r)
			if err := runAFK(&r); err == nil {
				t.Error("want an error")
			}
			if len(r.closes) != 0 {
				t.Errorf("closes = %v, want none", r.closes)
			}
		})
	}
}

// The AFK prompt takes no claim, opens no pane, has no human gate, never reworks
// or closes; it ends the History and the session on fixed lines.
func TestApprovalPromptAFK(t *testing.T) {
	p := approvalPromptAFK("ws-appr", false, true, nil, afkLine)
	for _, want := range []string{
		"Commit:", "git diff main", "HEAD advanced since this was reviewed",
		afkLine, "bd update ws-appr --body-file", "Approved: <one-line gist>",
		contract.DraftInstruction("ws-appr"), "--order",
	} {
		if want == "git diff main" {
			want = "git diff {{MAINLINE}}"
		}
		if !strings.Contains(p, want) {
			t.Errorf("AFK prompt missing %q", want)
		}
	}
	for _, bad := range []string{"--claim", "pane", "bd close", "rework", "explicit", "%!", "%["} {
		if strings.Contains(p, bad) {
			t.Errorf("AFK prompt has %q:\n%s", bad, p)
		}
	}
	promptguard.Check(t, "approval-afk", p)
}

// The HITL prompt renders as it did before the core/tail split.
func TestApprovalPromptHITLUnchanged(t *testing.T) {
	for file, got := range map[string]string{
		"testdata/approval_plain.txt":   approvalPrompt("ws-appr", false, false, nil, false, false),
		"testdata/approval_surgery.txt": approvalPrompt("ws-appr", false, true, []bd.Bead{{ID: "s1", Title: "T"}}, false, false),
	} {
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s: HITL approval prompt changed", file)
		}
	}
}

// Run on a Signal is the reconcile verb's re-entry: it re-reads the bead and
// reconciles it, spawning the one Chart.
func TestRunSignalReconciles(t *testing.T) {
	g := stubSignalSeams(t)
	if err := (Luffy{}).Run(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-sig", Kind: contract.KindSignal}); err != nil {
		t.Fatalf("Run of a Signal: %v", err)
	}
	if n := len(g.spawned()); g.spawnedOf(contract.KindChart).ID == "" || n != 2 { // the Chart and its Survey
		t.Errorf("Run of a Signal spawned %d beads, want the one Chart and its Survey", n)
	}
}

// Run reconciles through its receiver, so reconcile --context reaches the Chart.
func TestRunCarriesContextToChart(t *testing.T) {
	declare(t, map[string]string{"api": "apps/api/"})
	g := stubSignalSeams(t)
	if err := (Luffy{Context: "api"}).Run(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-sig", Kind: contract.KindSignal}); err != nil {
		t.Fatal(err)
	}
	if got := bd.ContextOf(g.spawnedOf(contract.KindChart)); got != "api" {
		t.Errorf("Chart context = %q, want api", got)
	}
}

// The prompt renders with the bead id and carries no stray % that fmt.Sprintf
// would turn into %!(...) — guards a broken embed or a literal %.
func TestPromptRenders(t *testing.T) {
	p := approvalPrompt("ws-appr", false, false, nil, false, false)
	if !strings.Contains(p, "ws-appr") {
		t.Errorf("approval prompt missing the bead id")
	}
	if strings.Contains(p, "%!") {
		t.Errorf("approval prompt has a stray %%: %q", p)
	}
}

// Spec D6 over the approval prompt as rendered: no skill call, no ADR
// citation, every crew-doc reference resolves, and none of the shared stance the
// Crewmate preamble now carries is repeated.
func TestApprovalPromptSkillFree(t *testing.T) {
	p := approvalPrompt("ws-appr", false, false, nil, false, false)
	promptguard.Check(t, "approval", p)
	for _, dup := range []string{"by their title", "bare id", "authorization, not authorship"} {
		if strings.Contains(p, dup) {
			t.Errorf("approval prompt repeats preamble text %q", dup)
		}
	}
}

// stubGraph seeds the bdtest graph Launch reads: the Approval ws-appr (open, claimed) under
// ws-cp, which is caused-by a Spec (if spec is non-empty) and holds the given Surgeries.
func stubGraph(t *testing.T, spec string, surgeries []bd.Bead) *bdtest.Fake {
	t.Helper()
	cp := bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open", Container: true}
	f := bdtest.New(t, cp, bdtest.Claimed(bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Parent: "ws-cp", Description: git.CommitPin(afkPin)}))
	if spec != "" {
		f.Seed(bd.Bead{ID: spec, Kind: contract.KindSpec, Status: "closed"})
		f.Mutate("ws-cp", func(b *bd.Bead) { b.CausedBy = spec })
	}
	for _, s := range surgeries {
		s.Kind, s.Parent, s.Status = contract.KindSurgery, "ws-cp", "open"
		f.Seed(s)
	}
	return f
}

// Spec D7 (FR 38): the packet carries one Surgery line per Surgery, in filing
// order; none leaves it unchanged.
func TestLaunchApprovalNamesSurgeries(t *testing.T) {
	one := []bd.Bead{{ID: "ws-s1", Title: "tint the footer"}}
	two := append(one, bd.Bead{ID: "ws-s2", Title: "widen the gutter"})
	launch := func(spec string, surgeries []bd.Bead) string {
		stubGraph(t, spec, surgeries)
		h := &stubHarness{}
		if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval}); err != nil {
			t.Fatalf("Launch: %v", err)
		}
		return h.inv.Prompt
	}
	l1, l2 := "Surgery: ws-s1 — tint the footer", "Surgery: ws-s2 — widen the gutter"

	if p := launch("", one); !strings.Contains(p, "open the packet with") || !strings.Contains(p, l1) {
		t.Errorf("surgery Checkpoint, one Surgery: want the line opening the packet:\n%s", p)
	}
	p := launch("", two)
	if i, j := strings.Index(p, l1), strings.Index(p, l2); i < 0 || j < i {
		t.Errorf("surgery Checkpoint, two Surgeries: want both lines in filing order:\n%s", p)
	}
	p = launch("ws-spec", two)
	h, i, j := strings.Index(p, "Surgeries on this Checkpoint:"), strings.Index(p, l1), strings.Index(p, l2)
	if h < 0 || i < h || j < i {
		t.Errorf("Spec'd Checkpoint: want the lines under the heading in order:\n%s", p)
	}
	if strings.Contains(p, "open the packet with") {
		t.Errorf("Spec'd Checkpoint: lines follow the Spec, they do not open the packet:\n%s", p)
	}
	for _, spec := range []string{"", "ws-spec"} {
		if p := launch(spec, nil); strings.Contains(p, "so an approver who did not dictate the code reads its intent.") || strings.Contains(p, "%!") {
			t.Errorf("no Surgeries (spec %q) must leave the packet unchanged:\n%s", spec, p)
		}
	}
}

// Launch on an Initiative routes to the cut session (Spec D8, FR20–28): read the
// drained phase against Done when; on the human's "done" close it, final; else
// file the next member Signal as a Draft child drafted-by the Initiative, with an
// explicit yes for a phase outside Done when; mark Phases, add Notes; name the
// owning Chart on an early cut; never parent defog to it nor edit a Chart.
func TestLaunchInitiativeComposesCutSession(t *testing.T) {
	stubInitiativeBody(t, "## Done when\n- x\n")
	h := &stubHarness{}
	if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-ini", Kind: contract.KindInitiative}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	if h.inv.BeadID != "ws-ini" {
		t.Errorf("Invocation must anchor to the Initiative, got %q", h.inv.BeadID)
	}
	for _, want := range []string{
		"cut session",
		"## Done when",
		`"done"`,
		"bd close ws-ini",
		"never reopened",
		"crew doc signal-filing.md",
		"Initiative member form",
		"explicit yes",
		"## Phases",
		"## Notes",
		"early cut",
		"owns",
		"Never parent a defog bead",
		"Never edit a Chart",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("cut-session prompt missing %q", want)
		}
	}
	for _, bad := range append(firstBodyAnchors, "one line at a time") {
		if strings.Contains(p, bad) {
			t.Errorf("bodied cut prompt carries %q", bad)
		}
	}
	promptguard.Check(t, "cut", p)
	if strings.Contains(p, "%!") {
		t.Errorf("cut-session prompt has a stray %%:\n%s", p)
	}
}

var firstBodyAnchors = []string{"no body yet", "cancelled: <why>", "write nothing"}

func stubInitiativeBody(t *testing.T, body string) {
	bdtest.New(t, bd.Bead{ID: "ws-ini", Kind: contract.KindInitiative, Status: "open", Description: body})
}

// A bodyless Initiative's cut session settles Done when, Phases, Notes, writes
// the body before any member, then offers phase 1.
func TestLaunchBodylessInitiativeSettlesBodyFirst(t *testing.T) {
	stubInitiativeBody(t, "just a seed")
	h := &stubHarness{}
	if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-ini", Kind: contract.KindInitiative}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	for _, want := range firstBodyAnchors {
		if !strings.Contains(p, want) {
			t.Errorf("first-body prompt missing %q", want)
		}
	}
	first := strings.Index(p, "no body yet")
	done, phases, notes := strings.Index(p[first:], "Done when"), strings.Index(p[first:], "Phases"), strings.Index(p[first:], "Notes")
	if !(0 <= done && done < phases && phases < notes) {
		t.Errorf("order must be Done when, Phases, Notes: %d %d %d", done, phases, notes)
	}
	if body, drained := strings.Index(p, "before filing any member"), strings.Index(p, "## Read the drained"); body < 0 || body > drained {
		t.Errorf("body write must precede members, inside the first-body block")
	}
	if !strings.Contains(p, "bd update ws-ini --description") {
		t.Error("body write must name the id before the --description flag")
	}
	if strings.Contains(p, "one line at a time") {
		t.Error("cut prompt still says one line at a time")
	}
	if !strings.Contains(p, "offer phase 1") {
		t.Error("first-body prompt must offer phase 1 after the body")
	}
	promptguard.Check(t, "cut", p)
	if strings.Contains(p, "%!") {
		t.Errorf("stray %%:\n%s", p)
	}
}

func TestLaunchInitiativeFailsOnShowError(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "ws-ini", Kind: contract.KindInitiative})
	f.FailOn("Show", "ws-ini", errors.New("read failed"))
	if _, err := (Luffy{}).Launch(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-ini", Kind: contract.KindInitiative}); err == nil {
		t.Error("a failed body read must fail the launch")
	}
}

// Approval's focus line is the labelled Checkpoint's alone; a no-context
// Workspace reads the container only once, for its kind (a Chart's Approval takes the
// Chart core), and never for the focus line (ADR 0157).
func TestLaunchApprovalFocus(t *testing.T) {
	launch := func(label string, noShow bool) string {
		f := stubGraph(t, "", nil)
		if !noShow {
			f.Mutate("ws-cp", func(b *bd.Bead) { b.Labels = []string{label} })
		}
		h := &stubHarness{}
		if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval}); err != nil {
			t.Fatal(err)
		}
		if n := slices.Index(f.Calls(), "Show ws-cp"); noShow && n >= 0 && slices.Index(f.Calls()[n+1:], "Show ws-cp") >= 0 {
			t.Fatal("bd show for the container's focus on a no-context Workspace")
		}
		return h.inv.Prompt
	}
	repo := func(cfg string) {
		d := t.TempDir()
		exec.Command("git", "init", "-q", d).Run()
		os.MkdirAll(d+"/.mugicrew", 0o755)
		os.WriteFile(d+"/.mugicrew/config.toml", []byte(cfg), 0o644)
		t.Chdir(d)
	}
	repo("")
	plain := launch("context:a", true)
	repo("[context.a]\npath = \"apps/a\"\n")
	if got := launch("kind:checkpoint", false); got != plain {
		t.Error("unlabelled container changed the prompt")
	}
	if got := launch("context:a", false); got != plain+"\n\n"+contexts.FocusLine(map[string]string{"a": "apps/a"}, bd.Bead{Labels: []string{"context:a"}}) {
		t.Errorf("labelled prompt is not old + focus line")
	}
}

// Spec FR11, FR12: the Approval may raise an offshoot Signal through
// the crew doc, and rework goes only through the verb.
func TestApprovalPromptRaisesSignalThroughCrewDoc(t *testing.T) {
	p := strings.Join(strings.Fields(approvalPrompt("ws-appr", false, false, nil, false, false)), " ")
	for _, want := range []string{"signal-filing.md", "discovered-from the Approval", "except raising an offshoot Signal on the human's yes", "mugicrew approval rework"} {
		if !strings.Contains(p, want) {
			t.Errorf("approval prompt missing %q", want)
		}
	}
}

func TestCutPromptCrossRepoSplit(t *testing.T) {
	swap(t, &repoContexts, func() map[string]string { return nil })
	if got, want := cutPrompt("mc-x", false), fmt.Sprintf(cutTmpl, "mc-x", contract.DraftInstruction("mc-x"), "", ""); !strings.HasPrefix(got, want) || strings.Contains(got, "Cross-repo") || got != want+placingMembers("mc-x") {
		t.Fatal("cut prompt with no repo contexts must carry no split slot")
	}
	swap(t, &repoContexts, func() map[string]string { return map[string]string{"api": "proj-a"} })
	got := cutPrompt("mc-x", false)
	for _, w := range []string{crossRepoSplit, "no edge between Charts"} {
		if !strings.Contains(got, w) {
			t.Errorf("cut prompt with repo contexts lacks %q", w)
		}
	}
}

// Spec D7: the appended section is present with or without a body or repo contexts.
func TestCutPromptPlacingMembers(t *testing.T) {
	for _, ctxs := range []map[string]string{nil, {"api": "proj-a"}} {
		swap(t, &repoContexts, func() map[string]string { return ctxs })
		for _, bodyless := range []bool{false, true} {
			got := strings.Join(strings.Fields(cutPrompt("mc-x", bodyless)), " ")
			for _, w := range []string{"## Placing members", "bd list --parent mc-x --all", "each adopted unclosed Chart, Spec or Checkpoint head into an under-way phase line, never a later one", "later: <title> (from <signal>)", "fresh member Signal", "cites the closed Signal", "Never reopen the closed Signal"} {
				if !strings.Contains(got, w) {
					t.Errorf("cut prompt (bodyless=%v, contexts=%v) lacks %q", bodyless, ctxs, w)
				}
			}
		}
	}
}

// A Workspace with no repo = contexts pays no git read for the cut prompt (ADR 0157).
func TestRepoContextsNoReposNoGitCall(t *testing.T) {
	swap(t, &git.RepoRoot, func() (string, error) { t.Error("git.RepoRoot called"); return "", nil })
	if got := repoContexts(); got != nil {
		t.Fatalf("repoContexts() = %v, want nil", got)
	}
}

// Spec D9 / ADR 0341: a HITL Approval that fell back from AFK auto-approve tells
// Luffy to record it in Approval History; an unmarked one is unchanged.
func TestLaunchApprovalCarriesFallbackLineOnlyWhenMarked(t *testing.T) {
	const line = "auto-approve failed (AFK, 3 attempts); resolved HITL"
	launch := func(labels ...string) string {
		f := stubGraph(t, "", nil)
		f.Mutate("ws-appr", func(b *bd.Bead) { b.Labels = labels })
		h := &stubHarness{}
		if _, err := (Luffy{}).Launch(stubCtx{h}, contract.Bead{ID: "ws-appr", Kind: contract.KindApproval}); err != nil {
			t.Fatalf("Launch: %v", err)
		}
		return h.inv.Prompt
	}
	if p := launch(registry.AutoApproveFailedLabel); !strings.Contains(p, line) {
		t.Errorf("marked Approval prompt lacks %q", line)
	}
	if p := launch(); strings.Contains(p, line) || strings.Contains(p, "fell back") {
		t.Errorf("unmarked Approval prompt carries the fallback line")
	}
}

// The unattended prompt has no human to answer, and its core joins the tail with
// a blank line.
func TestApprovalPromptAFKHasNoHumanReferenceAndJoinsWithBlankLine(t *testing.T) {
	p := approvalPromptAFK("ws-appr", false, true, nil, afkLine)
	if strings.Contains(p, "the human asks") {
		t.Error("AFK prompt still tells the session to answer the human")
	}
	if !strings.Contains(p, "then the Decision Packet.\n\nKeep one body file") {
		t.Errorf("AFK prompt core/tail join lacks a blank line:\n%s", p)
	}
}

// AutoApprove is a faked auto-approve read for fakeDecision.
type AutoApprove struct {
	On     bool
	Source string
}

// fakeDecision is a fallthrough Decision for an auto-approve read.
func fakeDecision(a AutoApprove) func(bd.Bead, bd.Bead) approvalmode.Decision {
	return func(bd.Bead, bd.Bead) approvalmode.Decision {
		m := registry.HITL
		if a.On {
			m = registry.AFK
		}
		return approvalmode.Decision{Mode: m, Reason: approvalmode.Fallthrough, Source: a.Source}
	}
}

// ruleDecision is a rule-decided Decision.
func ruleDecision(m registry.Mode) approvalmode.Decision {
	return approvalmode.Decision{Mode: m, Reason: approvalmode.Rule, Index: 3, Layer: "local", Label: "**/*.rs"}
}

// The closing line is a function of the run-start Decision (FR 21–23); the three
// fallthrough lines are today's, byte for byte.
func TestAFKHistoryLine(t *testing.T) {
	hitlRule := approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Rule, Index: 2, Layer: "config.toml", Label: "**/*.rs"}
	for name, c := range map[string]struct {
		in   approvalmode.Decision
		want string
	}{
		"local on":                 {fakeDecision(AutoApprove{On: true, Source: "local"})(bd.Bead{}, bd.Bead{}), "auto-approved (AFK, machine-local auto-approve on)"},
		"shared on":                {fakeDecision(AutoApprove{On: true, Source: "config.toml"})(bd.Bead{}, bd.Bead{}), "auto-approved (AFK, Workspace auto-approve on)"},
		"off":                      {fakeDecision(AutoApprove{Source: "default"})(bd.Bead{}, bd.Bead{}), "auto-approved (AFK, auto-approve off at run start)"},
		"local off over shared on": {fakeDecision(AutoApprove{Source: "local"})(bd.Bead{}, bd.Bead{}), "auto-approved (AFK, auto-approve off at run start)"},
		"rule afk":                 {ruleDecision(registry.AFK), "auto-approved (AFK, rule 3 local (**/*.rs))"},
		"rule says hitl":           {hitlRule, "auto-approved (AFK, rule 2 config.toml (**/*.rs) says HITL at run start)"},
		"rules unusable":           {approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Unusable}, "auto-approved (AFK, rules unusable at run start)"},
		"paths unreadable":         {approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.PathsUnreadable}, "auto-approved (AFK, paths unreadable at run start)"},
		"long label whole":         {approvalmode.Decision{Mode: registry.AFK, Reason: approvalmode.Rule, Index: 1, Layer: "local", Label: "context mugicrew · priority P0,P1"}, "auto-approved (AFK, rule 1 local (context mugicrew · priority P0,P1))"},
	} {
		if got := afkHistoryLine(c.in); got != c.want {
			t.Errorf("%s: line = %q, want %q", name, got, c.want)
		}
	}
}

// Run reads the setting once: the prompt carries the faked source's line and the
// check demands it, so another layer's line is refused.
func TestRunApprovalLineFollowsSource(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, localHistoryLine), out: "Approved: x"}
	stubAFK(t, r)
	reads := 0
	swap(t, &ResolveApproval, func(bd.Bead, bd.Bead) approvalmode.Decision {
		reads++
		return fakeDecision(AutoApprove{On: true, Source: "local"})(bd.Bead{}, bd.Bead{})
	})
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reads != 1 {
		t.Errorf("setting read %d times, want 1", reads)
	}
	if p := r.runs[0].Prompt; !strings.Contains(p, localHistoryLine) || strings.Contains(p, workspaceHistoryLine) {
		t.Errorf("prompt does not carry only the machine-local line:\n%s", p)
	}
	w := &afkRun{body: afkPacket(afkPin, workspaceHistoryLine), out: "Approved: x"}
	stubAFK(t, w)
	swap(t, &ResolveApproval, fakeDecision(AutoApprove{On: true, Source: "local"}))
	err := runAFK(w)
	if err == nil || !strings.Contains(err.Error(), localHistoryLine) || len(w.closes) != 0 {
		t.Errorf("Workspace line under a local run: err %v, closes %v; want a refusal naming %q", err, w.closes, localHistoryLine)
	}
}

// Under gitlab with auto-approve on, the MR opens ready (not Draft) for the container
// and the Approval, then the Approval closes approved; local never opens one.
func TestRunApprovalGitlabAutoApproveOpensTheMRThenCloses(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	var opened []string
	swap(t, &ApprovalMR.Open, func(c, a bd.Bead, draft bool) error {
		opened = append(opened, fmt.Sprintf("%s %s draft=%v closes=%d", c.ID, a.ID, draft, len(r.closes)))
		return nil
	})
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"ws-cp ws-appr draft=false closes=0"}; !slices.Equal(opened, want) {
		t.Errorf("opens = %v, want %v", opened, want)
	}
	if len(r.closes) != 1 || r.closes[0] != "ws-appr approved" {
		t.Errorf("closes = %v, want [ws-appr approved]", r.closes)
	}
}

// A failed MR open leaves the Approval open for the next dispatch.
func TestRunApprovalGitlabMROpenFailureClosesNothing(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { return errors.New("forge down") })
	if err := runAFK(r); err == nil || len(r.closes) != 0 {
		t.Errorf("err %v closes %v, want an error and no close", err, r.closes)
	}
}

// The local strategy opens no MR.
func TestRunApprovalLocalOpensNoMR(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { t.Error("MR opened under local"); return nil })
	if err := runAFK(r); err != nil || len(r.closes) != 1 {
		t.Errorf("err %v closes %v", err, r.closes)
	}
}

// Under gitlab with auto-approve off the session writes no History ending: the MR opens
// as a GitLab Draft and the Approval stays open through the no-close publish.
func TestRunApprovalGitlabAutoApproveOffOpensDraftMRAndWaits(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, ""), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &ResolveApproval, fakeDecision(AutoApprove{Source: "default"}))
	var opened []string
	swap(t, &ApprovalMR.Open, func(c, a bd.Bead, draft bool) error {
		opened = append(opened, fmt.Sprintf("%s %s draft=%v", c.ID, a.ID, draft))
		return nil
	})
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"ws-cp ws-appr draft=true"}; !slices.Equal(opened, want) {
		t.Errorf("opens = %v, want %v", opened, want)
	}
	if b := r.f.Bead("ws-appr"); len(r.closes) != 0 || !b.Open() {
		t.Errorf("closes %v, Approval status %q, want no close: the Approval stays open", r.closes, b.Status)
	}
	if p := r.runs[0].Prompt; strings.Contains(p, "auto-approved (") || strings.Contains(p, "auto-approve on") {
		t.Errorf("wait prompt carries an auto-approved ending:\n%s", p)
	}
}

// Under gitlab a rule-HITL Decision opens a Draft MR and waits; a rule-AFK Decision
// opens a ready MR and the Approval closes, whatever the bool says.
func TestRunApprovalGitlabRuleDecisionChoosesDraftOrReady(t *testing.T) {
	for name, c := range map[string]struct {
		d     approvalmode.Decision
		body  string
		draft bool
	}{
		"rule hitl": {ruleDecision(registry.HITL), afkPacket(afkPin, ""), true},
		"rule afk":  {ruleDecision(registry.AFK), afkPacket(afkPin, "auto-approved (AFK, rule 3 local (**/*.rs))"), false},
	} {
		t.Run(name, func(t *testing.T) {
			r := &afkRun{body: c.body, out: "Approved: x"}
			stubAFK(t, r)
			swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
			swap(t, &ResolveApproval, func(bd.Bead, bd.Bead) approvalmode.Decision { return c.d })
			var drafts []bool
			swap(t, &ApprovalMR.Open, func(_, _ bd.Bead, draft bool) error { drafts = append(drafts, draft); return nil })
			if err := runAFK(r); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !slices.Equal(drafts, []bool{c.draft}) {
				t.Errorf("draft opens = %v, want [%v]", drafts, c.draft)
			}
		})
	}
}

// The wait variant refuses an auto-approved ending (only auto-approve may write it) and
// an unwritten Packet.
func TestRunApprovalGitlabWaitVariantChecksPacket(t *testing.T) {
	for name, body := range map[string]string{
		"auto ending":      afkPacket(afkPin, afkLine),
		"packet unwritten": git.CommitPin(afkPin),
		"moved pin":        afkPacket("deadbee", ""),
	} {
		t.Run(name, func(t *testing.T) {
			r := &afkRun{body: body, out: "Approved: x"}
			stubAFK(t, r)
			swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
			swap(t, &ResolveApproval, fakeDecision(AutoApprove{Source: "default"}))
			swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { t.Error("MR opened"); return nil })
			if err := runAFK(r); err == nil || len(r.closes) != 0 {
				t.Errorf("err %v closes %v, want an error and no close", err, r.closes)
			}
		})
	}
}

// reapprovalRun drives a gitlab, auto-approve-off Approval whose MR is open and un-drafted
// (draft=false) or Draft, over the container's other Approvals and gate pivots.
// openedBody is the Description of the Approval the last reapprovalRun handed OpenApprovalMR.
var openedBody string

func reapprovalRun(t *testing.T, draft bool, approvals, pivots []bd.Bead) (r *afkRun, opened, bodies []string) {
	t.Helper()
	r = &afkRun{body: afkPacket(afkPin, ""), out: "Approved: x"}
	stubAFK(t, r)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	swap(t, &ResolveApproval, fakeDecision(AutoApprove{Source: "default"}))
	swap(t, &ApprovalMR.Draft, func(bd.Bead) (bool, bool, error) { return true, draft, nil })
	for _, a := range approvals {
		a.Parent = "ws-cp"
		r.f.Seed(a)
	}
	for _, p := range pivots {
		r.f.Seed(p)
		r.f.Mutate("ws-cp", func(cp *bd.Bead) { cp.BlockedBy = append(cp.BlockedBy, p.ID) })
	}
	swap(t, &ApprovalMR.Open, func(c, a bd.Bead, d bool) error {
		opened = append(opened, fmt.Sprintf("draft=%v", d))
		openedBody = a.Description
		return nil
	})
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// bodies is the History-appended body the handler wrote over the session's packet.
	if got := r.f.Bead("ws-appr").Description; got != r.body {
		bodies = append(bodies, got)
	}
	return r, opened, bodies
}

func priorApproval(reason, body string, created time.Time) bd.Bead {
	return bd.Bead{ID: "ws-old", Kind: contract.KindApproval, Status: "closed", CloseReason: reason, Description: body, Created: created}
}

func gatePivot(reason string, closed time.Time) bd.Bead {
	return bd.Bead{ID: "ws-pv", Title: "FR 3: wrong", Kind: contract.KindPivot, Status: "closed", CloseReason: reason, Closed: closed}
}

var cutoffAt = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

func TestReapprovalUndraftedMRSpecUnchangedSkips(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	r, opened, bodies := reapprovalRun(t, false, []bd.Bead{prior}, nil)
	if len(opened) != 0 || !slices.Equal(r.closes, []string{"ws-appr approved"}) {
		t.Errorf("opened %v closes %v, want a skip close", opened, r.closes)
	}
	if len(bodies) != 1 || !strings.HasSuffix(bodies[0], "approved (MR already un-drafted, Spec unchanged)\n") {
		t.Errorf("bodies = %q", bodies)
	}
}

func TestReapprovalDismissedPivotSkips(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	r, _, _ := reapprovalRun(t, false, []bd.Bead{prior}, []bd.Bead{gatePivot("dismissed: no", cutoffAt.Add(time.Hour))})
	if !slices.Equal(r.closes, []string{"ws-appr approved"}) {
		t.Errorf("closes = %v, want a skip", r.closes)
	}
}

func TestReapprovalAmendedPivotAtCutoffRedrafts(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	r, opened, bodies := reapprovalRun(t, false, []bd.Bead{prior}, []bd.Bead{gatePivot("amended: FR 3", cutoffAt)}) // a tie counts
	if len(r.closes) != 0 || !slices.Equal(opened, []string{"draft=true"}) {
		t.Errorf("closes %v opened %v, want a re-draft and no close", r.closes, opened)
	}
	if len(bodies) != 1 || !strings.HasSuffix(bodies[0], "re-drafted (Spec changed by pivot FR 3: wrong)\n") {
		t.Errorf("bodies = %q", bodies)
	}
}

func TestReapprovalRedraftHandsOpenApprovalMRTheBodyWithItsHistoryLine(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	_, _, bodies := reapprovalRun(t, false, []bd.Bead{prior}, []bd.Bead{gatePivot("amended: FR 3", cutoffAt)})
	if len(bodies) != 1 || openedBody != bodies[0] {
		t.Errorf("OpenApprovalMR saw body %q, want the History-appended body %q", openedBody, bodies)
	}
}

func TestReapprovalAmendedPivotBeforeCutoffSkips(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	r, _, _ := reapprovalRun(t, false, []bd.Bead{prior}, []bd.Bead{gatePivot("amended: FR 3", cutoffAt.Add(-time.Second))})
	if !slices.Equal(r.closes, []string{"ws-appr approved"}) {
		t.Errorf("closes = %v, want a skip", r.closes)
	}
}

func TestReapprovalNoApprovedApprovalRedrafts(t *testing.T) {
	prior := priorApproval("rework: x", afkPacket(afkPin, ""), cutoffAt)
	r, opened, bodies := reapprovalRun(t, false, []bd.Bead{prior}, nil)
	if len(r.closes) != 0 || !slices.Equal(opened, []string{"draft=true"}) || len(bodies) != 0 {
		t.Errorf("closes %v opened %v bodies %q, want a silent re-draft", r.closes, opened, bodies)
	}
}

func TestReapprovalAutoApprovedCutoffRedrafts(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, afkLine), cutoffAt)
	r, opened, _ := reapprovalRun(t, false, []bd.Bead{prior}, nil)
	if len(r.closes) != 0 || !slices.Equal(opened, []string{"draft=true"}) {
		t.Errorf("closes %v opened %v, want a re-draft", r.closes, opened)
	}
}

// The real auto-approve flow appends MR: lines after the History's auto-approved ending.
func TestReapprovalAutoApprovedCutoffWithMRLinesRedrafts(t *testing.T) {
	body := afkPacket(afkPin, afkLine) + "MR: !7\nMR link: https://gitlab.example/p/-/merge_requests/7\n"
	prior := priorApproval("approved", body, cutoffAt)
	r, opened, _ := reapprovalRun(t, false, []bd.Bead{prior}, nil)
	if len(r.closes) != 0 || !slices.Equal(opened, []string{"draft=true"}) {
		t.Errorf("closes %v opened %v, want a re-draft", r.closes, opened)
	}
}

// A Draft MR (the human re-drafted it, or it is the first open) takes the plain wait path.
func TestReapprovalDraftMRWaits(t *testing.T) {
	prior := priorApproval("approved", afkPacket(afkPin, ""), cutoffAt)
	r, opened, bodies := reapprovalRun(t, true, []bd.Bead{prior}, nil)
	if len(r.closes) != 0 || !slices.Equal(opened, []string{"draft=true"}) || len(bodies) != 0 {
		t.Errorf("closes %v opened %v bodies %q, want the plain wait", r.closes, opened, bodies)
	}
}

func TestApprovalPromptHITLGitlabWritesThePacketInsteadOfClosing(t *testing.T) {
	p := approvalPrompt("ws-appr", false, false, nil, true, true)
	if strings.Contains(p, "bd close ws-appr --reason=approved") || !strings.Contains(p, "GitLab Draft") {
		t.Errorf("gitlab HITL prompt still closes approved or omits the Draft:\n%s", p)
	}
	if local := approvalPrompt("ws-appr", false, false, nil, true, false); !strings.Contains(local, "bd close ws-appr --reason=approved") {
		t.Errorf("local HITL prompt lost its close:\n%s", local)
	}
}

func TestOpenFallbackMR(t *testing.T) {
	packet := afkPacket(afkPin, "")
	cases := map[string]struct {
		strategy string
		labels   []string
		body     string
		want     []string
	}{
		"gitlab fallback opens a Draft": {git.LandStrategyGitlab, []string{registry.AutoApproveFailedLabel}, packet, []string{"ws-cp ws-appr draft=true"}},
		"local does nothing":            {git.LandStrategyLocal, []string{registry.AutoApproveFailedLabel}, packet, nil},
		"no fallback marker":            {git.LandStrategyGitlab, nil, packet, nil},
		"packet never written":          {git.LandStrategyGitlab, []string{registry.AutoApproveFailedLabel}, git.CommitPin(afkPin), nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			swap(t, &git.LandStrategyName, func() (string, error) { return c.strategy, nil })
			bdtest.New(t, bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "open"},
				bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Parent: "ws-cp", Labels: c.labels, Description: c.body})
			var opened []string
			swap(t, &ApprovalMR.Open, func(cp, a bd.Bead, draft bool) error {
				opened = append(opened, fmt.Sprintf("%s %s draft=%v", cp.ID, a.ID, draft))
				return nil
			})
			if err := OpenFallbackMR("ws-appr"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(opened, c.want) {
				t.Errorf("opens = %v, want %v", opened, c.want)
			}
		})
	}
}

// chartParent makes the graph's ws-cp a Chart, so the Approval under it is a Chart's.
func chartParent(t *testing.T, f *bdtest.Fake) {
	t.Helper()
	f.Mutate("ws-cp", func(b *bd.Bead) { b.Kind = contract.KindChart })
}

const chartPatch = "deadbeef42"

func chartApprovalBody(packet string) string {
	return git.CommitPin(afkPin) + "\n" + git.PatchIDPin(chartPatch) + "\n\n" + packet
}

// A Chart's prompts swap only the core (and the HITL rework step); the heads and tails stay one text.
func TestChartApprovalPromptsUseTheChartCore(t *testing.T) {
	cp, ch := approvalPrompt("ws-appr", false, true, nil, false, false), approvalPrompt("ws-appr", true, false, nil, false, false)
	for _, want := range []string{"Chart Packet", "Patch-id: <id>", "chart/<chart-id>", "HEAD advanced since this was reviewed", "--grilling <file>", "--research <file>"} {
		if !strings.Contains(ch, want) {
			t.Errorf("Chart HITL prompt lacks %q", want)
		}
	}
	if strings.Contains(ch, "--critique") || strings.Contains(ch, "Surgery") {
		t.Errorf("Chart HITL prompt carries Checkpoint wording:\n%s", ch)
	}
	if strings.Contains(cp, "Chart Packet") || !strings.Contains(cp, "--critique <file>") {
		t.Errorf("Checkpoint HITL prompt changed")
	}
	for name, p := range map[string]string{"afk": approvalPromptAFK("ws-appr", true, false, nil, afkLine), "wait": approvalPromptAFKWait("ws-appr", true, false, nil)} {
		if !strings.Contains(p, "chart/<chart-id>") || !strings.Contains(p, "You are Luffy") {
			t.Errorf("%s Chart prompt lacks the Chart core within the shared head", name)
		}
	}
}

func TestCheckPacketKeepsThePatchIDLine(t *testing.T) {
	ok := chartApprovalBody("## Background\nx\n")
	for name, tc := range map[string]struct {
		body string
		ok   bool
	}{
		"kept":    {ok, true},
		"dropped": {git.CommitPin(afkPin) + "\n\n## Background\nx\n", false},
		"altered": {git.CommitPin(afkPin) + "\n" + git.PatchIDPin("other") + "\n\n## Background\nx\n", false},
		"moved":   {git.CommitPin(afkPin) + "\n\n" + git.PatchIDPin(chartPatch) + "\n## Background\nx\n", false},
		"no body": {git.CommitPin(afkPin) + "\n" + git.PatchIDPin(chartPatch) + "\n", false},
	} {
		err := checkPacket(tc.body, afkPin, chartPatch, "")
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, tc.ok)
		}
	}
	if err := checkPacket(afkPacket(afkPin, ""), afkPin, "", ""); err != nil {
		t.Errorf("a Checkpoint packet (no patch-id) refused: %v", err)
	}
}

func stubChartAFK(t *testing.T, r *afkRun, auto bool) {
	t.Helper()
	r.initial = chartApprovalBody("") // the Approval carries its patch-id before the run
	stubAFK(t, r)
	chartParent(t, r.f)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyGitlab, nil })
	if !auto {
		swap(t, &ResolveApproval, fakeDecision(AutoApprove{Source: "default"}))
	}
}

func TestRunChartApprovalGitlabAutoOffOpensDraftMRAndWaits(t *testing.T) {
	r := &afkRun{body: chartApprovalBody("## Background\nx\n\n### Approval History\nFirst Approval.\n"), out: "Approved: x"}
	stubChartAFK(t, r, false)
	var opened []string
	swap(t, &ApprovalMR.Open, func(c, a bd.Bead, draft bool) error {
		opened = append(opened, fmt.Sprintf("%s %s draft=%v", c.ID, a.ID, draft))
		return nil
	})
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Equal(opened, []string{"ws-cp ws-appr draft=true"}) || len(r.closes) != 0 || !r.f.Bead("ws-appr").Open() {
		t.Errorf("opened %v closes %v, want the Draft MR and the Approval left open", opened, r.closes)
	}
	if !strings.Contains(r.runs[0].Prompt, "chart/<chart-id>") {
		t.Errorf("session did not get the Chart core")
	}
}

func TestRunChartApprovalAutoOnOpensReadyMRAndCloses(t *testing.T) {
	r := &afkRun{body: chartApprovalBody("## Background\nx\n\n### Approval History\nFirst Approval.\n" + afkLine + "\n"), out: "Approved: x"}
	stubChartAFK(t, r, true)
	var opened []string
	swap(t, &ApprovalMR.Open, func(c, a bd.Bead, draft bool) error { opened = append(opened, fmt.Sprint(draft)); return nil })
	if err := runAFK(r); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Equal(opened, []string{"false"}) || len(r.closes) != 1 || r.closes[0] != "ws-appr approved" {
		t.Errorf("opened %v closes %v", opened, r.closes)
	}
}

func TestRunChartApprovalDroppedPatchIDErrorsWithoutOpeningMR(t *testing.T) {
	r := &afkRun{body: afkPacket(afkPin, afkLine), out: "Approved: x"}
	stubChartAFK(t, r, true)
	swap(t, &ApprovalMR.Open, func(bd.Bead, bd.Bead, bool) error { t.Error("MR opened"); return nil })
	if err := runAFK(r); err == nil || len(r.closes) != 0 {
		t.Errorf("err %v closes %v, want an error and no close", err, r.closes)
	}
}

func TestRunChartApprovalLocalAutoOnCloses(t *testing.T) {
	r := &afkRun{body: chartApprovalBody("## Background\nx\n\n### Approval History\nFirst Approval.\n" + afkLine + "\n"), out: "Approved: x"}
	stubChartAFK(t, r, true)
	swap(t, &git.LandStrategyName, func() (string, error) { return git.LandStrategyLocal, nil })
	if err := runAFK(r); err != nil || len(r.closes) != 1 {
		t.Errorf("err %v closes %v", err, r.closes)
	}
}

// The re-approval History line is a SetDescription under the Approval's claim: it lands on the
// claimed Approval's description, and the fake refuses it once the claim is not held.
func TestAppendHistoryWritesUnderTheApprovalsClaim(t *testing.T) {
	f := bdtest.New(t, bdtest.Claimed(bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Description: afkPacket(afkPin, "")}))
	body, err := appendHistory(f.Bead("ws-appr"), "re-drafted (Spec changed)")
	if err != nil {
		t.Fatalf("appendHistory: %v", err)
	}
	if got := f.Bead("ws-appr").Description; got != body || !strings.HasSuffix(got, "re-drafted (Spec changed)\n") {
		t.Errorf("description = %q, want the History line ending %q", got, body)
	}

	ft := &faultT{TB: t}
	u := bdtest.New(ft, bd.Bead{ID: "ws-appr", Kind: contract.KindApproval, Status: "open", Description: afkPacket(afkPin, "")})
	if _, err := appendHistory(u.Bead("ws-appr"), "re-drafted (Spec changed)"); err == nil || len(ft.errs) == 0 {
		t.Errorf("unclaimed Approval: err %v, violations %v, want the write refused", err, ft.errs)
	}
	if got := u.Bead("ws-appr").Description; got != afkPacket(afkPin, "") {
		t.Errorf("refused write changed the description: %q", got)
	}
}
