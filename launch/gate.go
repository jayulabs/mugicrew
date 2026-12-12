// Package launch is the launch gate of a bead's HITL session: one pure function
// from the facts about a bead to a verdict. It prompts for nothing, reads nothing
// and never imports tui; each caller words the verdict and asks its own confirm.
package launch

import (
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

// Action is what a launch does to a bead that may go ahead.
type Action int

const (
	// Start launches a fresh session.
	Start Action = iota + 1
	// Resume resumes an exited session in its kept worktree.
	Resume
	// Reattach attaches to an alive session.
	Reattach
)

// Refusal is why a bead is not launched, typed rather than worded.
type Refusal int

const (
	// RefuseClosing is an alive session whose close is running.
	RefuseClosing Refusal = iota + 1
	// RefuseClosed is a closed bead with no session.
	RefuseClosed
	// RefuseDraft is an unpublished Draft.
	RefuseDraft
	// RefuseClaimedElsewhere is another actor's claim; Verdict.Holder names them.
	RefuseClaimedElsewhere
	// RefuseStranded is this actor's (or nobody's) claim with no session.
	RefuseStranded
	// RefuseNotHITL is a container (an Initiative head aside) or a bead that is not HITL.
	RefuseNotHITL
)

// Facts is what the gate needs to know about a bead.
type Facts struct {
	Bead    bd.Bead
	Session session.Info
	// Blockers are the open blockers holding the bead, from Blockers.
	Blockers []bd.Bead
	// PausedAncestor is the nearest paused ancestor's id, "" for none.
	PausedAncestor string
}

// Hold is a blocked and/or paused bead that would otherwise start. Blockers is
// empty when the bead is marked blocked by hand.
type Hold struct {
	Blocked        bool
	Blockers       []bd.Bead
	Causes         []string // the bead's own pause causes
	PausedAncestor string
}

// Paused reports whether the hold includes a pause.
func (h Hold) Paused() bool { return len(h.Causes) > 0 || h.PausedAncestor != "" }

// Verdict is the gate's answer: a Refusal, else an Action, with a Hold on a Start
// that is blocked or paused.
type Verdict struct {
	Action  Action
	Refusal Refusal
	Holder  string // the claim's holder, with RefuseClaimedElsewhere
	Hold    *Hold
}

// Decide is the launch gate. A session wins whatever the bead: alive reattaches,
// exited resumes, ahead of the closed, stranded and mode tests and with no hold.
func Decide(f Facts) Verdict {
	b := f.Bead
	s := f.Session
	switch {
	case s.State == session.Alive && s.Closing:
		return Verdict{Refusal: RefuseClosing}
	case s.State == session.Alive:
		return Verdict{Action: Reattach}
	case s.State == session.Exited:
		return Verdict{Action: Resume}
	case b.Status == "closed":
		return Verdict{Refusal: RefuseClosed}
	case b.Draft():
		return Verdict{Refusal: RefuseDraft}
	case Strandable(b):
		if bd.ClaimedElsewhere(b.Assignee) {
			return Verdict{Refusal: RefuseClaimedElsewhere, Holder: b.Assignee}
		}
		return Verdict{Refusal: RefuseStranded}
	case (b.Container && b.Kind != contract.KindInitiative) || !IsHITL(b):
		return Verdict{Refusal: RefuseNotHITL}
	}
	h := Hold{Blocked: b.Status == "blocked" || (b.Unclosed() && len(f.Blockers) > 0)}
	if h.Blocked {
		h.Blockers = f.Blockers
	}
	h.Causes = bd.PausedCauses(b)
	if b.Unclosed() {
		h.PausedAncestor = f.PausedAncestor
	}
	if !h.Blocked && !h.Paused() {
		return Verdict{Action: Start}
	}
	return Verdict{Action: Start, Hold: &h}
}

// IsHITL reports whether a bead is human-in-the-loop; the registry is the one
// AFK/HITL source, read from the snapshot's kind and labels.
func IsHITL(b bd.Bead) bool { return registry.IsMode(b.ID, b.Kind, b.Labels, registry.HITL) }

// Strandable is whether b is an in_progress HITL bead whose claim may be
// stranded: not one of the RestsClaimed kinds, which keep their at-rest handling.
func Strandable(b bd.Bead) bool {
	return b.Status == "in_progress" && IsHITL(b) && !RestsClaimed(b.Kind)
}

// RestsClaimed is whether an idle in_progress bead of kind k is at rest, not
// stranded: a Surgery keeps its filing claim and an Errand waits claimed.
func RestsClaimed(k contract.Kind) bool {
	return k == contract.KindSurgery || k == contract.KindErrand || k == contract.KindDiscussion || k == contract.KindCheckup
}

// ClaimedElsewhereLine is the refusal for another actor's claim (ADR 0240 §2).
func ClaimedElsewhereLine(id, holder string) string {
	return id + " is claimed by " + holder + " — not yours to launch; bd unclaim " + id + " --force once " + holder + " is gone"
}

// StrandedLine is the refusal for this actor's claim with no session (ADR 0240 §3).
func StrandedLine(id string) string {
	return id + "'s claim has no session here — x recovers it if it's stranded"
}

// Blockers is b's own open blockers plus the open blockers of its nearest
// ancestor container that holds a freezing hold: a Chart with any open blocker, or
// a Checkpoint with one whose kind does not admit a land-only hold. get resolves
// an id to its bead; a bead it cannot find counts as closed, and an ancestor it
// cannot find ends the walk.
func Blockers(b bd.Bead, get func(id string) (bd.Bead, bool)) []bd.Bead {
	open := func(x bd.Bead) []bd.Bead {
		var out []bd.Bead
		for _, id := range x.BlockedBy {
			if o, ok := get(id); ok && o.Unclosed() {
				out = append(out, o)
			}
		}
		return out
	}
	out := open(b)
	seen := map[string]bool{b.ID: true}
	for id := b.Parent; id != "" && !seen[id]; {
		seen[id] = true
		anc, _ := get(id)
		if anc.Unclosed() {
			for _, h := range open(anc) {
				if anc.Kind == contract.KindChart || (anc.Kind == contract.KindCheckpoint && !h.Kind.AdmitsLandOnlyHold()) {
					return append(out, h)
				}
			}
		}
		id = anc.Parent
	}
	return out
}
