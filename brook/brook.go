// Package brook holds Brook, the crewmate whose domain is the external world:
// everything outside the bead graph and the code (ADR 0115). He owns the one
// kind `errand`, a HITL bead (a direct Initiative child when ordered against a
// member, else outside) whose body is a numbered ## Steps list (ADR 0116). Errand is
// HITL, so the loop never dispatches it: Launch composes the in-session guide a
// human starts with l/b (ADR 0114), and Run is a loud error. The Errand body is
// never read by Go; the guide does. He also owns kind:latch, an
// AFK leaf Run checks in-process with no session: Go reads a latch's Watches:
// line and the Jira status. Both run at RepoRoot (route's default): no worktree,
// commits or integrate. An Errand bound to an open Checkpoint instead runs its guide
// in a tree Go cut detached at that Checkpoint's tip, told its path and sha (never
// committed in, never integrated).
package brook

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/jira"
)

// Seams over the Jira and Forge legs of the latch check, swapped by the brook test.
var (
	readJira       = jira.View
	readMR         = forge.GetMR
	landedCommit   = forge.LandedCommit
	readDeployed   = forge.DeployedSHA
	containsCommit = forge.Contains
	jiraSite       = func() string {
		root, err := git.RepoRoot()
		if err != nil {
			return ""
		}
		site, _ := cfglayer.JiraSite(root)
		return site
	}
)

// Brook is the concrete external-world crewmate. It carries no state; the
// harness arrives on the ctx (spec §4), mirroring Sanji.
type Brook struct{}

// Brook satisfies the crewmate contract.
var _ contract.Crewmate = Brook{}

// Run is the AFK path the loop dispatches: a latch is checked in-process. An Errand
// runs only when a human is there to do real-world steps (Spec FR19), so it is
// opened via Launch and Run on it (or any other kind) is a loud error.
func (Brook) Run(ctx contract.Ctx, bead contract.Bead) error {
	switch bead.Kind {
	case contract.KindLatch:
		return checkLatch(ctx, bead.ID)
	}
	return fmt.Errorf("brook.Run: kind %q is HITL (errand), not a loop kind — open it via Launch", bead.Kind)
}

// checkLatch closes the latch orphaned when nothing open waits on it, else closes
// it once what it watches is done: a Jira ticket Done, a GitLab MR merged, or an MR's
// landed commit deployed to an environment. Still waiting returns nil: the loop's
// release leaves it open. Errors count toward the loop's failure pause; only a
// definite "will not hold" pauses (unmet): a watched MR closed unmerged or missing, a
// deploy-reach environment gone, or a landed commit that cannot be named.
func checkLatch(ctx contract.Ctx, id string) error {
	b, err := bd.Show(id)
	if err != nil {
		return err
	}
	system, item, cond, werr := Watches(b.Description)
	open, err := bd.OpenBlocked(id)
	if err != nil {
		return err
	}
	if !open {
		if werr != nil {
			return closeLatch(ctx, id, "orphaned: no open bead waits on this latch")
		}
		if system == "mr" {
			// ponytail: a malformed mr value falls through to the check, which errors
			if p, iid, perr := forge.ParseMRCanonical(item); perr == nil {
				return closeLatch(ctx, id, fmt.Sprintf("orphaned: no open bead waits on mr %s!%d", p.Path(), iid))
			}
		}
		return closeLatch(ctx, id, "orphaned: no open bead waits on "+system+" "+item)
	}
	if werr != nil {
		return werr
	}
	if system == "mr" {
		if env, ok := strings.CutPrefix(cond, "deployed:"); ok {
			return checkDeployReach(ctx, b, item, env)
		}
		return checkMR(ctx, b, item)
	}
	it, err := readJira(item, jiraSite())
	if err != nil {
		// acli prints one line for a deleted, forbidden or unreachable ticket, so this
		// stays an error (the loop's failing count) and only names the way out.
		return fmt.Errorf("jira %s could not be read: %w; it may be gone, forbidden or unreachable — if it is gone, withdraw this latch (mugicrew withdraw %s)", item, err, id)
	}
	if !it.Done() {
		return nil
	}
	return closeLatch(ctx, id, fmt.Sprintf("completed: jira %s reached %s (Done)", item, it.Status))
}

// checkMR closes the latch once the merge request named by its canonical
// <host>/<path>!<iid> value is merged. Opened is still waiting and lifts paused:unmet
// off b. Closed unmerged, or a read that is ErrNotFound, pauses the latch unmet and
// returns nil: a definite "will not hold as things stand", never a failure or a close.
func checkMR(ctx contract.Ctx, b bd.Bead, canonical string) error {
	p, iid, err := forge.ParseMRCanonical(canonical)
	if err != nil {
		return err
	}
	disp := fmt.Sprintf("%s!%d", p.Path(), iid)
	mr, err := readMR(p, iid)
	if errors.Is(err, forge.ErrNotFound) {
		return pauseUnmet(b, disp, "not-found")
	}
	if err != nil {
		return err
	}
	switch mr.State {
	case forge.StateMerged:
		return closeLatch(ctx, b.ID, "completed: mr "+disp+" merged")
	case forge.StateOpened:
		return liftUnmet(b)
	case forge.StateClosed:
		return pauseUnmet(b, disp, "closed")
	}
	return fmt.Errorf("mr %s is in unexpected state %q", disp, mr.State)
}

// liftUnmet removes paused:unmet from b when it carries it: a re-read found the
// watched fact holding or still pending.
func liftUnmet(b bd.Bead) error {
	if !bd.PausedBy(b, bd.PausedUnmet) {
		return nil
	}
	if err := bd.Unpause(b.ID, bd.PausedUnmet); err != nil {
		return err
	}
	for _, l := range bd.UnmetLabels(b) {
		if err := bd.RemoveLabel(b.ID, l); err != nil {
			return err
		}
	}
	slog.Info("effort.resumed", append(eventlog.BeadAttrs(b), "cause", bd.PausedUnmet)...)
	return nil
}

// environmentID is the id on a deploy-reach latch's "Environment: <id>" line (body
// line 2, ADR 0432), a positive integer written at filing. Brook never re-resolves the name or rewrites the body.
func environmentID(b bd.Bead) (int, error) {
	lines := strings.SplitN(b.Description, "\n", 3)
	if len(lines) > 1 {
		if v, ok := strings.CutPrefix(lines[1], "Environment:"); ok {
			if id, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && id > 0 {
				return id, nil
			}
			return 0, fmt.Errorf("latch %s has a malformed Environment line %q: withdraw this latch (mugicrew withdraw %s) and re-file it", b.ID, lines[1], b.ID)
		}
	}
	return 0, fmt.Errorf("latch %s has no Environment line: withdraw this latch (mugicrew withdraw %s) and re-file it", b.ID, b.ID)
}

// checkDeployReach closes the latch once the named environment's latest successful
// deployment contains the MR's landed commit (ADR 0432, 0433). Everything is read
// every check; nothing is recorded between checks. An MR closed or missing, an
// environment gone, and a landed commit that cannot be named pause unmet at once;
// every other failed read is an error. Waiting lifts paused:unmet.
func checkDeployReach(ctx contract.Ctx, b bd.Bead, canonical, env string) error {
	p, iid, err := forge.ParseMRCanonical(canonical)
	if err != nil {
		return err
	}
	envID, err := environmentID(b)
	if err != nil {
		return err
	}
	disp := fmt.Sprintf("%s!%d", p.Path(), iid)
	mr, err := readMR(p, iid)
	if errors.Is(err, forge.ErrNotFound) {
		return pauseUnmet(b, disp, "not-found")
	}
	if err != nil {
		return err
	}
	switch mr.State {
	case forge.StateOpened:
		return liftUnmet(b)
	case forge.StateClosed:
		return pauseUnmet(b, disp, "closed")
	case forge.StateMerged:
	default:
		return fmt.Errorf("mr %s is in unexpected state %q", disp, mr.State)
	}
	landed, unnamed, err := landedCommit(p, mr)
	if err != nil {
		return err
	}
	if unnamed != nil {
		return pauseUnmet(b, disp, "unnameable", "sha", forge.ShortSHA(unnamed.HeadSHA), "target", unnamed.TargetBranch, "note", UnnamedNote(disp, unnamed.HeadSHA, unnamed.TargetBranch))
	}
	deployed, err := readDeployed(p, envID)
	if errors.Is(err, forge.ErrNotFound) {
		return pauseUnmet(b, disp, "environment-gone", "environment", env)
	}
	if err != nil {
		return err
	}
	if deployed != "" {
		in, err := containsCommit(p, landed, deployed)
		if err != nil {
			return err
		}
		if in {
			if err := liftUnmet(b); err != nil {
				return err
			}
			return closeLatch(ctx, b.ID, fmt.Sprintf("completed: mr %s reached %s", disp, env))
		}
	}
	return liftUnmet(b)
}

// UnnamedNote is the unmet note for a merged MR whose landed commit cannot be named.
func UnnamedNote(disp, headSHA, target string) string {
	return forge.UnnamedLanding{HeadSHA: headSHA, TargetBranch: target}.Note(disp) + "; withdraw this Latch"
}

// unmetCase maps pauseUnmet's why to the unmet:<case> label it writes.
var unmetCase = map[string]string{
	"not-found":        bd.UnmetMR,
	"closed":           bd.UnmetMR,
	"environment-gone": bd.UnmetEnvironment,
	"unnameable":       bd.UnmetLandedCommit,
}

// markUnmetCase writes unmet:<c> on b and removes any other unmet:* label it carries.
func markUnmetCase(b bd.Bead, c string) error {
	want := bd.UnmetLabel(c)
	for _, l := range bd.UnmetLabels(b) {
		if l != want {
			if err := bd.RemoveLabel(b.ID, l); err != nil {
				return err
			}
		}
	}
	if b.HasLabel(want) {
		return nil
	}
	return bd.AddLabel(b.ID, want)
}

// pauseUnmet writes paused:unmet on b directly (not through the Publisher batch) and
// logs effort.paused naming the MR and why.
func pauseUnmet(b bd.Bead, disp, why string, extra ...any) error {
	if err := bd.Pause(b.ID, bd.PausedUnmet); err != nil {
		return err
	}
	if err := markUnmetCase(b, unmetCase[why]); err != nil {
		return err
	}
	attrs := append(eventlog.BeadAttrs(b), "cause", bd.PausedUnmet, "mr", disp, "state", why)
	slog.Warn("effort.paused", append(attrs, extra...)...)
	return nil
}

// Watches parses the body's leading "Watches: <system> <item> [<condition>]" line
// (ADR 0432). The closed set of built-in watch types is jira <KEY>, mr <canon> and
// mr <canon> deployed:<env>; the condition is "" for the first two. Any other
// shape is an error, so an unknown line is never read as "merged". The loop reads
// the system to pick the latch's poll interval.
func Watches(body string) (system, item, condition string, err error) {
	line, _, _ := strings.Cut(body, "\n")
	f := strings.Fields(strings.TrimSpace(line))
	if len(f) < 3 || f[0] != "Watches:" {
		return "", "", "", fmt.Errorf("latch body must start with 'Watches: <jira|mr> <item> [<condition>]', got %q", line)
	}
	if f[1] != "jira" && f[1] != "mr" {
		return "", "", "", fmt.Errorf("latch watches unknown system %q", f[1])
	}
	if len(f) == 3 {
		return f[1], f[2], "", nil
	}
	if len(f) >= 5 {
		return "", "", "", fmt.Errorf("latch watches unknown condition %q", f[4])
	}
	if env, ok := strings.CutPrefix(f[3], "deployed:"); f[1] == "mr" && ok && env != "" {
		return f[1], f[2], f[3], nil
	}
	return "", "", "", fmt.Errorf("latch watches unknown condition %q", f[3])
}

// closeLatch hands the close to the effort's publish batch when the ctx carries a
// Publisher, else closes the bead itself.
func closeLatch(ctx contract.Ctx, id, reason string) error {
	if p, ok := ctx.(contract.Publisher); ok {
		p.CloseOnPublish(reason)
		return nil
	}
	return bd.Close(id, reason)
}

// Launch composes the one HITL command a human opens for an Errand: an
// AgentCommand wrapping errandPrompt. A non-errand kind is a loud error, as in Franky.
func (Brook) Launch(ctx contract.Ctx, bead contract.Bead) (contract.LaunchCommand, error) {
	if bead.Kind != contract.KindErrand {
		return nil, fmt.Errorf("brook.Launch: kind %q is not a launchable HITL kind", bead.Kind)
	}
	inv, err := contract.NewInvocation(bead.ID, errandPrompt(bead))
	if err != nil {
		return nil, err
	}
	return ctx.Harness().LaunchCommand(inv)
}

//go:embed prompts/errand.md
var errandTmpl string

// errandPrompt is the guide's procedure over one Errand (Spec D3): resume
// by re-checking, walk each step by its markers, record value-free passes,
// amend on approval, exit stuck or close only after a final all-checks pass.
// Pure — asserted through the Launch seam test.
func errandPrompt(b contract.Bead) string {
	p := fmt.Sprintf(errandTmpl, b.ID, contract.DraftInstruction(b.ID))
	var note string
	switch {
	case b.Landed != "": // a bound Errand whose Checkpoint landed: no tree, mainline carries its work
		note = fmt.Sprintf(landedNote, b.Landed)
	case b.Tree != "": // Go cut a tree at the Checkpoint's tip and the guide is told where
		note = fmt.Sprintf(boundNote, b.Tree, b.Sha)
	default:
		return p
	}
	return strings.Replace(p, "## 1. Resume first", note+"\n## 1. Resume first", 1)
}

// boundNote is the guide's addendum for an Errand bound to an open Checkpoint: its
// working tree, cut by Go (path, then the commit it was cut at).
const boundNote = `## Where the Steps run

This Errand is bound to an open Checkpoint. Run every Step's commands in the
tree at %[1]s, a detached checkout of the Checkpoint's branch cut at commit
%[2]s, so you can build and run what the Checkpoint has integrated. Go cut it
and removes it when this session ends. It is still not yours to change: make no
commits in it, and never check a branch out from it.
`

// landedNote is the guide's addendum for an Errand bound to a Checkpoint that has
// since landed: it runs at the repo root, where mainline now carries that work.
const landedNote = `## Where the Steps run

This Errand was bound to Checkpoint %s, which has landed. There is no tree to
use: run the Steps here at the repo root, against mainline, which now carries
that work.
`
