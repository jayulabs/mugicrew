package robin

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/promptguard"
)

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

func launch(t *testing.T, kind contract.Kind) (*stubHarness, error) {
	return launchBody(t, kind, "plain topic", nil)
}

const stampTitle = "Discussion 2026-11-17 09:30"

func launchBody(t *testing.T, kind contract.Kind, body string, showErr error) (*stubHarness, error) {
	return launchTitled(t, kind, stampTitle, body, showErr)
}

func launchTitled(t *testing.T, kind contract.Kind, title, body string, showErr error) (*stubHarness, error) {
	f := bdtest.New(t, bd.Bead{ID: "ws-disc", Title: title, Description: body})
	if showErr != nil {
		f.FailOn("Show", "ws-disc", showErr)
	}
	h := &stubHarness{}
	_, err := Robin{}.Launch(contract.WithClosingLine(stubCtx{h}), contract.Bead{ID: "ws-disc", Kind: kind})
	return h, err
}

func TestRunIsLoudHITLError(t *testing.T) {
	if err := (Robin{}).Run(stubCtx{&stubHarness{}}, contract.Bead{ID: "ws-disc", Kind: contract.KindDiscussion}); err == nil {
		t.Fatal("Run must return a loud error, got nil")
	}
}

func TestLaunchNonDiscussionIsLoudError(t *testing.T) {
	for _, k := range contract.Kinds {
		if k == contract.KindDiscussion {
			continue
		}
		if _, err := launch(t, k); err == nil {
			t.Errorf("Launch(%q) must be a loud error, got nil", k)
		}
	}
}

func TestLaunchDiscussionComposesReadOnlySession(t *testing.T) {
	h, err := launch(t, contract.KindDiscussion)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	p := h.inv.Prompt
	if !h.inv.ReadOnly || h.inv.BeadID != "ws-disc" {
		t.Errorf("Invocation = {ReadOnly %v, BeadID %q}, want read-only on ws-disc", h.inv.ReadOnly, h.inv.BeadID)
	}
	pre, _, _ := strings.Cut(p, "\n\n---\n\n")
	if pre == "" || !strings.HasPrefix(p, pre) || strings.HasPrefix(pre, "You are Robin") {
		t.Error("prompt must open with the CREWMATE preamble")
	}
	for _, want := range []string{
		"bd show ws-disc",
		contract.DraftInstruction("ws-disc"),
		"drafted-by:ws-disc",
		"signal-filing.md",
		"Use only access that is already set up",
		"bd update ws-disc --title",
		"Without asking, on a bead labelled drafted-by:ws-disc: bd update --title,\n--description and --notes, and bd delete <id> --force",
		"rewrite the survivor",
		"combine their Sources lines",
		"bd delete <id> --force on the rest",
		"Report every edit, merge and discard in chat, naming the Draft by title",
		"At the end, update and close your own bead.",
		"File a new Signal Draft only on the human's explicit yes",
		"changing a Draft's status or labels",
		"priority, type or edges",
		"writing to any bead not labelled drafted-by:ws-disc except those doors on an eligible Signal",
		"bd close ws-disc --reason completed",
		contract.ClosingLine(),
		"propose Signals and Initiatives and, on the human's yes, fix eligible Signals",
		"Eligible: kind:signal, status open, no drafted-by label",
		"an in_progress Signal",
		"another session's Draft",
		"a numbered list, one row per change",
		"The yes covers exactly the rows shown",
		"a subset yes",
		"a row you alter afterwards is re-shown and needs its own yes",
		`bd close <signal> --reason "rejected: <why>"`,
		"mugicrew duplicate <dup> <original>",
		"bd update <signal> --title, --description or --priority",
		"never a raw bd close",
		"Merged from: <titles>",
		"The survivor is an eligible Signal, never your own Draft",
		"list every change made in the Discussion",
		"You create no bead kind but a Signal or an Initiative.",
		"bd create --type epic -s deferred --no-inherit-labels -l kind:initiative,drafted-by:ws-disc --deps discovered-from:ws-disc",
		"Create an Initiative only on the human's explicit yes",
		"one Initiative per yes",
		"never a ## heading",
		"a ## Done when heading would skip Luffy's first-body step",
		"never a raw --parent",
		"Never your own Signal Drafts as members",
		"never a bare release out of an Initiative",
		"mugicrew initiative adopt <signal> <initiative>",
		"the Initiative it moves from, if any",
		"dropping the Discussion deletes it and leaves the Signal open in no Initiative, not back in the one it moved from",
		"and your chat report names them",
		"never file a member Signal into it",
		"never cut phases",
		"plainly a read",
		"Never query at launch",
		"Show each query you ran",
		"run only on the human's explicit yes",
		"Never ask\nfor a secret",
		"WebFetch and\nWebSearch for any URL (cite each web claim by URL)",
		"then the code and live\nstate (what actually runs), then git log",
		"then the web last",
		"Workspace wins; show the drift",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	for _, gone := range []string{"You create no bead kind but a Signal.", "only on the human's yes", "propose\nthe edit in chat", "propose\nSignals, nothing else", "propose Signals, nothing else", "propose\nSignals and Initiatives, nothing else.", "No adoption", "never --parent a Signal to it", "builds, tests, the web", "preload nothing:"} {
		if strings.Contains(p, gone) {
			t.Errorf("prompt still contains %q", gone)
		}
	}
	if n := len(p); n > promptguard.StaticPromptBudget {
		t.Errorf("prompt is %d bytes, over the static prompt budget", n)
	}
}

func TestDiscussionPromptSkillFree(t *testing.T) {
	promptguard.Check(t, "discussion", discussionPrompt("mc-x", true))
	promptguard.Check(t, "discussion-keep-title", discussionPrompt("mc-x", false))
}

func TestLaunchPlainBodyIsTheDiscussionPrompt(t *testing.T) {
	for _, body := range []string{"plain topic", "> Target: abc\nSpine: a b"} {
		h, err := launchBody(t, contract.KindDiscussion, body, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, rest, _ := strings.Cut(h.inv.Prompt, "\n\n---\n\n"); rest != discussionPrompt("ws-disc", true)+"\n\n"+contract.ClosingLine() || strings.Contains(rest, "Retrospective framing") {
			t.Errorf("body %q: want the plain discussion prompt", body)
		}
	}
	if !strings.Contains(discussionPrompt("x", true), "bd list, bd dep list and bd search") {
		t.Error("discussion prompt must name bd search")
	}
}

func TestLaunchRetrospectiveFramesTheDiscussion(t *testing.T) {
	h, err := launchTitled(t, contract.KindDiscussion, "Retrospective X", "why\nTarget: mc-a\nSpine: mc-a mc-b", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := h.inv.Prompt
	_, rest, _ := strings.Cut(p, "\n\n---\n\n")
	if !strings.HasPrefix(rest, retrospectiveTmpl+"\n"+discussionPrompt("ws-disc", false)) {
		t.Errorf("prompt must be framing + discussion prompt after the preamble:\n%s", p)
	}
	for _, want := range []string{"bd show", "wc -c", "40 %", "bd search", "Seen once:", "Already on the graph:", "bd close ws-disc --reason completed", "Eligible: kind:signal, status open"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if n := len(p); n > promptguard.StaticPromptBudget {
		t.Errorf("composed prompt is %d bytes, over the static prompt budget", n)
	}
}

func TestLaunchRetrospectiveWithoutSpineIsLoud(t *testing.T) {
	for _, body := range []string{"Target: mc-a", "Target: mc-a\nSpine:", "Target: mc-a\nSpine:   "} {
		if _, err := launchBody(t, contract.KindDiscussion, body, nil); err == nil {
			t.Errorf("body %q: want a loud error", body)
		}
	}
	if _, err := launchBody(t, contract.KindDiscussion, "", errors.New("bd down")); err == nil {
		t.Error("failed body read must be a loud error")
	}
}

func TestRetrospectiveFramingSkillFree(t *testing.T) {
	promptguard.Check(t, "retrospective", retrospectiveTmpl)
}

func TestRetrospectiveFramingDoesNotAskToSaveOutput(t *testing.T) {
	f := retrospectiveTmpl
	for _, bad := range []string{"saving", "save each", "write each"} {
		if strings.Contains(f, bad) {
			t.Errorf("framing must not tell Robin to write output (read-only): contains %q", bad)
		}
	}
	if !strings.Contains(f, "| wc -c") {
		t.Error("framing must measure by piping each render to wc -c")
	}
}

func TestDiscussionDoneClosesCompletedAfterRetitle(t *testing.T) {
	p := discussionPrompt("ws-disc", true)
	note := strings.Index(p, "bd update ws-disc --title")
	closeAt := strings.Index(p, "bd close ws-disc --reason completed")
	if note < 0 || closeAt < 0 || note > closeAt {
		t.Errorf("retitle-and-note must precede the completed close (note %d, close %d)", note, closeAt)
	}
}

func TestLaunchTypedTitleGetsNotesOnlyDone(t *testing.T) {
	h, err := launchTitled(t, contract.KindDiscussion, "Why is the loop slow", "plain topic", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := h.inv.Prompt
	if strings.Contains(p, "bd update ws-disc --title") || strings.Contains(p, "retitle") {
		t.Error("typed title: Done step must not carry --title")
	}
	for _, want := range []string{`bd update ws-disc --notes "<short summary`, "Keep\nthe bead's title", "bd close ws-disc --reason completed"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
}

func TestLaunchTimestampTitleGetsRetitleDone(t *testing.T) {
	h, err := launchTitled(t, contract.KindDiscussion, stampTitle, "plain topic", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.inv.Prompt, `bd update ws-disc --title "<the topic>" --notes`) {
		t.Error("timestamp title: Done step must retitle")
	}
	for _, title := range []string{"Discussion 2026-11-17 09:30 api", "x Discussion 2026-11-17 09:30", "Discussion"} {
		h, err := launchTitled(t, contract.KindDiscussion, title, "plain topic", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(h.inv.Prompt, "bd update ws-disc --title") {
			t.Errorf("title %q is not the whole timestamp title: want notes only", title)
		}
	}
}

func TestLaunchRetrospectiveGetsNotesOnlyDone(t *testing.T) {
	h, err := launchTitled(t, contract.KindDiscussion, "Retrospective X", "Target: mc-a\nSpine: mc-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h.inv.Prompt, "bd update ws-disc --title") || !strings.Contains(h.inv.Prompt, "bd update ws-disc --notes") {
		t.Error("retrospective: want notes-only Done step")
	}
}
