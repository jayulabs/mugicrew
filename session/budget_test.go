package session

import (
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/claudecode"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/luffy"
	"jayulabs.org/mugicrew/nami"
	"jayulabs.org/mugicrew/sanji"
	"jayulabs.org/mugicrew/zoro"
)

type harnessCtx struct{ h contract.Harness }

func (c harnessCtx) Harness() contract.Harness { return c.h }

// Spec D6.3, as superseded by mc-gr9l: every HITL kind's real tmux new-session
// command — the crewmate's Launch through the claude backend, wrapped by
// paneArgs/launchArgs — stays within the 14 KiB budget, 2 KiB under tmux's
// ~16 KiB "command too long", and carries none of the agent argv (the prompt,
// closing line, settings), which reaches hitl-run by file. Long paths
// and a long title stand in for a worst realistic launch.
func TestHITLLaunchByteBudget(t *testing.T) {
	// Zoro's pivot Launch resolves its Checkpoint and Spec through bd.
	g := bdtest.New(t,
		bd.Bead{ID: "ws-rwch", Kind: contract.KindCheckpoint, Status: "open"},
		bd.Bead{ID: "ws-te9o", Kind: contract.KindSpec, Status: "open"},
		bd.Bead{ID: "ws-rwch.12", Kind: contract.KindPivot, Status: "open"})
	if err := g.AddEdge("ws-rwch", "ws-rwch.12", "blocks"); err != nil {
		t.Fatal(err)
	}
	if err := g.AddEdge("ws-rwch.12", "ws-te9o", "related"); err != nil {
		t.Fatal(err)
	}

	home := "/home/" + strings.Repeat("u", 32)
	wt := home + "/src/" + strings.Repeat("w", 40) + "/.git/mugicrew/worktrees/ws-rwch.12"
	title := strings.Repeat("A long bead title naming what the session settles ", 3)
	ctx := contract.WithClosingLine(harnessCtx{claudecode.New("claude-opus-5-5")})

	for _, c := range []struct {
		crew contract.Crewmate
		kind contract.Kind
	}{
		{luffy.Luffy{}, contract.KindSignal},
		{nami.Nami{}, contract.KindGrilling},
		{zoro.Zoro{}, contract.KindPivot},
		{sanji.Sanji{}, contract.KindPrototype},
		{luffy.Luffy{}, contract.KindApproval},
	} {
		b := bd.Bead{ID: "ws-rwch.12", Parent: "ws-rwch", Kind: c.kind, Title: title}
		lc, err := c.crew.Launch(ctx, contract.Bead{ID: b.ID, Kind: c.kind})
		if err != nil {
			t.Fatalf("%s Launch: %v", c.kind, err)
		}
		ac := lc.(contract.AgentCommand)
		tags := sessionTags{b, ac.SessionID, wt, ""}
		args := launchArgs(tmuxName(b.ID), wt, paneArgs(home+"/.nix-profile/bin/mugicrew", tags, home+"/.cache/mugicrew/argv-1234567890", home+"/.cache/mugicrew/env-1234567890"), tags)
		n := len("tmux -S " + home + "/.cache/mugicrew/tmux-sock")
		for _, a := range args {
			n += len(a) + 1
		}
		t.Logf("%s: %d bytes", c.kind, n)
		if n > 14*1024 {
			t.Errorf("%s launch command is %d bytes, over the 14 KiB budget", c.kind, n)
		}
		joined := strings.Join(args, " ")
		for _, a := range ac.Argv {
			// Short elements (the binary, flags, the session and bead ids) legitimately recur in tags.
			if len(a) > 40 && strings.Contains(joined, a) {
				t.Errorf("%s: agent argv element %.60q leaked into the tmux command", c.kind, a)
			}
		}
	}
}
