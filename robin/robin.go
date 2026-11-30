// Package robin holds Robin, the crewmate who explains the Workspace read-only
// and drafts Signals and bodyless Initiatives from what a conversation finds
// (ADR 0193, ADR 0194, ADR 0381 (robin-may-draft-a-bodyless-initiative…)). She
// owns the one kind `discussion`, a free-standing HITL bead: the loop never
// dispatches it, a human launches it, and Run is a loud error. Her session runs
// at RepoRoot (route's default): no worktree, commits or integrate. Launch
// primes her prompt with the Workspace layout (names and paths of the declared
// Contexts, appended after the rendered prompt; layout.go), and her prompt
// governs live-service queries (plain reads on her own, writes on the
// human's yes) and the web. Launch marks
// the invocation read-only from the registry row, the one source of truth
// launch and resume both read (ADR 0191).
package robin

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/registry"
)

// Robin is the concrete discussion crewmate. It carries no state; the harness
// arrives on the ctx, mirroring Brook.
type Robin struct{}

// Robin satisfies the crewmate contract.
var _ contract.Crewmate = Robin{}

// Run is the AFK path, never reached: a discussion needs a human in the room.
func (Robin) Run(_ contract.Ctx, bead contract.Bead) error {
	return fmt.Errorf("robin.Run: kind %q is HITL (discussion), not a loop kind — open it via Launch", bead.Kind)
}

// Launch composes the one HITL command a human opens for a discussion. A
// non-discussion kind is a loud error, as in Brook.
func (Robin) Launch(ctx contract.Ctx, bead contract.Bead) (contract.LaunchCommand, error) {
	if bead.Kind != contract.KindDiscussion {
		return nil, fmt.Errorf("robin.Launch: kind %q is not a launchable HITL kind", bead.Kind)
	}
	e, err := registry.Lookup(bead.Kind)
	if err != nil {
		return nil, err
	}
	prompt, err := launchPrompt(bead.ID)
	if err != nil {
		return nil, err
	}
	inv, err := contract.NewInvocation(bead.ID, prompt)
	if err != nil {
		return nil, err
	}
	inv.ReadOnly = e.ReadOnly
	return ctx.Harness().LaunchCommand(inv)
}

//go:embed prompts/discussion.md
var discussionTmpl string

// discussionPrompt is Robin's procedure over one discussion bead (Spec D11).
// Pure — asserted through the Launch seam test.
func discussionPrompt(id string, retitle bool) string {
	return fmt.Sprintf(discussionTmpl, id, contract.DraftInstruction(id), doneStep(id, retitle))
}

// timestampTitle is a Discussion's unnamed title in its entirety: "Discussion "
// then YYYY-MM-DD HH:MM. A title the human typed in exactly this form counts as
// unnamed and is renamed (accepted).
var timestampTitle = regexp.MustCompile(`^Discussion \d{4}-\d{2}-\d{2} \d{2}:\d{2}$`)

// doneStep is the Done paragraph: the timestamp title is renamed to the topic;
// any other title (a typed one, a Retrospective's) is kept, notes only.
func doneStep(id string, retitle bool) string {
	if retitle {
		return fmt.Sprintf(`Only when the human says they are finished: retitle and note your bead, then
close it.

    bd update %[1]s --title "<the topic>" --notes "<short summary, incl. the Signals and Initiatives drafted and the changes made to Signals>"
    bd close %[1]s --reason completed`, id)
	}
	return fmt.Sprintf(`Only when the human says they are finished: note your bead, then close it. Keep
the bead's title: it is not the Discussion timestamp title, so never pass --title.

    bd update %[1]s --notes "<short summary, incl. the Signals and Initiatives drafted and the changes made to Signals>"
    bd close %[1]s --reason completed`, id)
}

// retrospectiveTmpl is the retrospective section placed before the
// discussion prompt (ADR 0280). It carries no ids: Robin reads Target: and
// Spine: from her own bead, so prompt size is independent of spine size.
//
//go:embed prompts/retrospective.md
var retrospectiveTmpl string

// launchPrompt reads the bead body: no Target: line is the plain discussion
// prompt; Target: with a Spine: line is the framing in front of it. Target:
// without a Spine:, or a failed read, is a loud error, never a fallback. A
// quoted "> Target:" never starts a line with the key, so it never matches.
func launchPrompt(id string) (string, error) {
	b, err := bd.Show(id)
	if err != nil {
		return "", fmt.Errorf("robin.Launch: read %s: %w", id, err)
	}
	retitle := timestampTitle.MatchString(b.Title)
	if _, ok := git.ParseLine(b.Description, "Target:"); !ok {
		return withLayout(discussionPrompt(id, retitle)), nil
	}
	if spine, _ := git.ParseLine(b.Description, "Spine:"); strings.TrimSpace(spine) == "" {
		return "", fmt.Errorf("robin.Launch: retrospective %s has a Target: line but no Spine: line", id)
	}
	return withLayout(retrospectiveTmpl + "\n" + discussionPrompt(id, retitle)), nil
}

// withLayout appends the Workspace layout to a rendered prompt, or returns it
// as is when no Context is usable.
func withLayout(prompt string) string {
	if l := layout(workspaceContexts()); l != "" {
		return prompt + "\n\n" + l
	}
	return prompt
}
