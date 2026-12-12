package history

// The History tab's land classification and the Rollback refusal table (FR45–48), shared by
// the TUI's History tab and `mugicrew history undo` so the two apply one table.

import (
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// LandKind is what a mainline commit is.
type LandKind int

const (
	KindLand   LandKind = iota // a land: Checkpoint, Chart or Spec trailer
	KindRevert                 // a revert: Reverts-Checkpoint: <id>
	KindPlain                  // any other commit
)

// The Rollback badges, in precedence order.
const (
	BadgeRolledBack   = "rolled back"
	BadgeFixedForward = "fixed forward"
	BadgePending      = "rollback pending"
)

// Class is one mainline commit classified: its kind, the bead it landed or reverted, the
// landed kind (KindLand only) and the Rollback badge of a Checkpoint land.
type Class struct {
	Kind  LandKind
	ID    string
	Land  string // KindLand: the land trailer's kind
	Badge string // KindLand of a Checkpoint: its Rollback state, "" for none
}

// Classify classifies c: a land, else a revert, else a plain commit. badges is Badges' result.
func Classify(c git.MainlineCommit, badges map[string]string) Class {
	switch {
	case c.Kind != "":
		cl := Class{Kind: KindLand, ID: c.Lands, Land: c.Kind}
		if c.Kind == string(contract.KindCheckpoint) {
			cl.Badge = badges[c.Lands]
		}
		return cl
	case c.Reverts != "":
		return Class{Kind: KindRevert, ID: c.Reverts}
	}
	return Class{Kind: KindPlain, ID: c.Lands}
}

// Badges is each Checkpoint's Rollback badge: rolled back when the window holds its
// revert, else fixed forward when a related Rollback closed "fix-forward:…", else
// rollback pending when a related Rollback is still open. A land trailer names a Checkpoint
// even once its bead has aged out of beads, so an open Rollback of it still resolves.
func Badges(cs []git.MainlineCommit, beads []bd.Bead) map[string]string {
	kinds := map[string]contract.Kind{}
	for _, b := range beads {
		kinds[b.ID] = b.Kind
	}
	for _, c := range cs {
		if _, ok := kinds[c.Lands]; !ok && c.Kind == string(contract.KindCheckpoint) {
			kinds[c.Lands] = contract.KindCheckpoint
		}
	}
	badges := map[string]string{}
	for _, b := range beads {
		target, ok := bd.RollbackTargetIn(b, kinds)
		if b.Kind != contract.KindRollback || !ok {
			continue
		}
		switch {
		case b.Status == "closed" && strings.HasPrefix(b.CloseReason, bd.FixForwardReason):
			badges[target] = BadgeFixedForward
		case b.Unclosed() && badges[target] == "": // any non-closed status, blocked included
			badges[target] = BadgePending
		}
	}
	for _, c := range cs {
		if c.Reverts != "" {
			badges[c.Reverts] = BadgeRolledBack
		}
	}
	return badges
}

// RollbackRefusal is why cl cannot be rolled back, "" when it can. ok is false when there
// is no commit at all.
func RollbackRefusal(cl Class, ok bool) string {
	switch {
	case !ok:
		return "nothing to roll back"
	case cl.Kind == KindPlain:
		return "not a land"
	case cl.Kind == KindRevert:
		return "a revert can't be rolled back"
	case cl.Land == string(contract.KindChart):
		return "a Chart land can't be rolled back"
	case cl.Land == string(contract.KindSpec):
		return "a Spec anchor can't be rolled back"
	case cl.Badge == BadgePending:
		return cl.ID + ": rollback pending"
	case cl.Badge != "":
		return cl.ID + ": already " + cl.Badge
	}
	return ""
}

// FindLand is the newest land of bead id in cs (newest first): the commit whose land trailer
// names id.
func FindLand(cs []git.MainlineCommit, id string) (git.MainlineCommit, bool) {
	for _, c := range cs {
		if c.Kind != "" && c.Lands == id {
			return c, true
		}
	}
	return git.MainlineCommit{}, false
}
