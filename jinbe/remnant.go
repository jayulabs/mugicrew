package jinbe

import (
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/strand"
)

// Seams of the Remnant leg (fileRemnant).
var (
	keptLine = strand.KeptLiner(func(ref string) (string, error) { return branchHead(ref) }) // late-bound, so tests can stub branchHead
)

// RemnantTitle is the title of the Remnant filed for the landed container cp.
func RemnantTitle(cp bd.Bead) string { return strand.Title(cp) }

// fileRemnant is strand.File over Jinbe's legs. A nested container keeps its
// stale-pin Signal (Out of Scope: nested respins), so it files nothing. Its spawns are
// serialized by the claim on claimID, the dispatched bead's.
func fileRemnant(cp bd.Bead, branch, sha string, landing bd.Bead, hasLanding bool, claimID string, lg legs) error {
	if lg.repo != "" {
		return nil
	}
	return strand.File(cp, branch, sha, landing, hasLanding, bd.UnderClaim(claimID), strand.FileSeams{
		LandedTip:  func(sha string) (string, bool) { return landedTip(lg.repo, sha) },
		Head:       lg.head,
		IsAncestor: contexts.AncestorIn(lg.repo, isAncestor),
		// late-bound, so a test stubbing keptLine is seen
		Kept:   func(b bd.Bead) (string, error) { return keptLine(b) },
		IsHold: func(body string) bool { _, hold := holdKeyLine(body); return hold },
	})
}
