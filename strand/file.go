// Package strand is the stranded work of a landed container: the children, range and
// Kept: lines Jinbe's Landing and Nami's reconcile file onto its Remnant. It sits below
// both so neither imports the other (ADR 0434).
package strand

import (
	"fmt"
	"slices"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// FileSeams are the git reads and the Hold Errand test the filer takes from its caller,
// so Jinbe's Landing and Nami's reconcile each run it over their own legs (the
// nami.FlagStalePin precedent); the graph legs it runs on bd directly.
type FileSeams struct {
	LandedTip  func(sha string) (string, bool)  // the landed squash's Tip:
	Head       func(ref string) (string, error) // a ref's sha
	IsAncestor func(a, b string) bool           // a is an ancestor of b
	Kept       func(bd.Bead) (string, error)    // a child's Kept: line, "" when it keeps no branch
	IsHold     func(errandBody string) bool     // a Hold Errand keeps clearing through ClearHolds
}

// Title is the title of the Remnant filed for the landed container cp.
func Title(cp bd.Bead) string { return "Remnant of " + cp.Title }

// File files the one Remnant of a gitlab container that landed with work stranded, and
// keeps it current. Stranded is the branch head past the landed squash's Tip:, an open
// pivot, or an open child other than a Landing, MR Watch or (for a Checkpoint) Approval
// awaiting undraft; a Checkpoint's before-land Errand is stranded too. A Chart's open
// Approval, Forge Review and chart-conflict are children, so they are swept as Child:
// lines, while a blocker of a Chart (Errand or Latch) is a gate on the Spec, not stranded
// work: it files no Remnant and no Errand: line. With nothing stranded (and no Remnant
// yet) it files nothing, so an on-time land is untouched. Each leg is idempotent, in an
// order a crash converges from: spawn the Remnant, hold it on each running child and open
// pivot, list then force-close each unstarted child, record a before-land Errand, and
// hold each Errand an unstarted Build blocks on the Remnant (an after-build Errand:
// line, then the Remnant's blocks edge). A Chart whose Remnant is closed (dropped or
// offshoot) is left alone. claim serializes the spawn: the dispatched bead's (the
// Landing's on Jinbe's Landing leg).
func File(cp bd.Bead, branch, sha string, landing bd.Bead, hasLanding bool, claim bd.Serializer, g FileSeams) error {
	rem, have, err := bd.RemnantOf(cp.ID)
	if err != nil {
		return err
	}
	if have && cp.Kind == contract.KindChart && !rem.Open() {
		return nil
	}
	rng, err := strandedRange(branch, sha, g)
	if err != nil {
		return err
	}
	kids, err := StrandedChildren(bd.OpenChildBeads, cp)
	if err != nil {
		return err
	}
	pivots, err := bd.OpenPivots(cp.ID)
	if err != nil {
		return err
	}
	var errands []bd.Bead // before-land Errands; Hold Errands keep clearing through ClearHolds
	if cp.Kind != contract.KindChart {
		held, err := bd.OpenBlockers(cp.ID)
		if err != nil {
			return err
		}
		for _, e := range held {
			if e.Kind == contract.KindErrand && !g.IsHold(e.Description) {
				errands = append(errands, e)
			}
		}
	}
	if !have && rng.line == "" && len(kids) == 0 && len(pivots) == 0 && len(errands) == 0 { // an open pivot or before-land Errand is stranded work too
		return nil
	}
	if !have {
		raiser := ""
		if hasLanding {
			raiser = landing.ID
		}
		if rem, _, err = bd.SpawnRemnantIfAbsent(cp, Title(cp), header(cp, sha, rng), raiser, claim); err != nil {
			return err
		}
	}
	for _, k := range kids {
		if Running(k) { // running: it holds the Remnant until it closes
			if err := bd.Blocks(rem.ID, k.ID); err != nil {
				return err
			}
		}
	}
	if err := HoldAfterBuildErrands(rem.ID, kids, errands, g.IsHold); err != nil { // before the force-close, so a crash converges
		return err
	}
	if _, err := SweepUnstarted(bd.AppendLines, bd.ForceCloseAll, g.Kept, rem.ID, kids); err != nil {
		return err
	}
	for _, p := range pivots {
		if err := bd.Blocks(rem.ID, p.ID); err != nil {
			return err
		}
	}
	for _, e := range errands {
		if err := bd.AppendLines(rem.ID, bd.FormatBeforeLandErrand(e.ID, e.Title)); err != nil {
			return err
		}
	}
	return nil
}

// HoldAfterBuildErrands holds on the Remnant each open Errand an unstarted Build kid
// blocks, ahead of the sweep that force-closes that Build: an after-build Errand: line
// (skipped for a before-land Errand, which is recorded as such), then the Remnant's
// blocks edge. Every sweep of unstarted kids (File's and a Remnant exit's) calls it
// first, so no Errand is released by a Build closed obsolete. It is idempotent.
func HoldAfterBuildErrands(remnantID string, kids, beforeLand []bd.Bead, isHold func(string) bool) error {
	afterBuild, err := afterBuildErrands(kids, isHold)
	if err != nil {
		return err
	}
	for _, e := range afterBuild {
		if !slices.ContainsFunc(beforeLand, func(b bd.Bead) bool { return b.ID == e.ID }) {
			if err := bd.AppendLines(remnantID, bd.FormatAfterBuildErrand(e.ID, e.Title)); err != nil {
				return err
			}
		}
		if err := bd.Blocks(e.ID, remnantID); err != nil {
			return err
		}
	}
	return nil
}

// afterBuildErrands is the open Errands blocked by an unstarted Build kid, Hold Errands
// excluded, each once: they wait on a Build the sweep is about to close unbuilt.
func afterBuildErrands(kids []bd.Bead, isHold func(string) bool) ([]bd.Bead, error) {
	var out []bd.Bead
	for _, k := range kids {
		if k.Kind != contract.KindBuild || Running(k) {
			continue
		}
		deps, err := bd.OpenBlockedBy(k.ID, contract.KindErrand)
		if err != nil {
			return nil, err
		}
		for _, e := range deps {
			if !isHold(e.Description) && !slices.ContainsFunc(out, func(b bd.Bead) bool { return b.ID == e.ID }) {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// strandedRangeInfo is the landed Tip: and the body line naming what the branch holds
// past it ("" when nothing, or the branch is gone).
type strandedRangeInfo struct{ tip, line string }

// strandedRange reads the landed squash's Tip: against the container branch's head.
// No Tip: records the range unknown (only once something else stranded: it files
// nothing alone); a Tip: that is not an ancestor of the head means the branch was
// rewritten after the pin, so the body points at git range-diff.
func strandedRange(branch, sha string, g FileSeams) (strandedRangeInfo, error) {
	tip, ok := g.LandedTip(sha)
	if !ok {
		return strandedRangeInfo{}, nil
	}
	h, err := g.Head("refs/heads/" + branch)
	if git.MissingRef(err) || (err == nil && h == tip) {
		return strandedRangeInfo{tip: tip}, nil
	}
	if err != nil {
		return strandedRangeInfo{}, err
	}
	if g.IsAncestor(tip, h) {
		return strandedRangeInfo{tip, fmt.Sprintf("Stranded: %s..%s", tip, h)}, nil
	}
	return strandedRangeInfo{tip, fmt.Sprintf("Stranded: branch rewritten after the landed pin; see git range-diff %s...%s", tip, h)}, nil
}

// header is the Remnant's first lines: which container landed where and at what Tip:,
// then the stranded range (unknown when the squash carries no Tip:).
func header(cp bd.Bead, sha string, rng strandedRangeInfo) string {
	tip, line := rng.tip, rng.line
	if tip == "" {
		tip, line = "unknown", "Stranded: unknown (the landed squash carries no Tip:)"
	}
	return bd.FormatRemnantHeader(cp.ID, sha, tip, line)
}

// StrandedChildren is the landed container's open children bar the Landings, MR
// Watches and, for a Checkpoint, Approvals awaiting undraft (closeLanded closes those
// itself). It never counts a Remnant: a Chart's Remnant is its own child (ADR 0434
// point 1), and a Chart's open Approval is stranded work for the Remnant to sweep.
func StrandedChildren(open func(string) ([]bd.Bead, error), container bd.Bead) ([]bd.Bead, error) {
	kids, err := open(container.ID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(kids, func(k bd.Bead) bool {
		return k.Kind == contract.KindLanding || k.Kind == contract.KindMRWatch || k.Kind == contract.KindRemnant ||
			(container.Kind != contract.KindChart && k.Kind == contract.KindApproval && bd.AwaitingUndraft(k))
	}), nil
}

// DraftMark ends a Child: line whose child was an unpublished Draft (status deferred)
// when it was swept; respin skips such a child (FR 45).
const DraftMark = " [draft]"

// ChildLine is the Remnant body's one line for a stranded child.
func ChildLine(k bd.Bead, reason string) string {
	l := bd.FormatChildLine(fmt.Sprintf("%s %s %s — %s", k.ID, k.Kind, k.Title, reason))
	if k.Status == "deferred" {
		l += DraftMark
	}
	return l
}

// Running reports whether a child is being worked, so it is the Remnant's blocker, not
// its to sweep. A paused child counts: dispatch unclaims it when its effort ends, but
// its effort/<id> is kept and must be listed and adopted, not swept as unstarted.
func Running(k bd.Bead) bool {
	return k.Status == "in_progress" || k.Assignee != "" || bd.Paused(k)
}

// KeptLine is b's "Kept: effort/<id> <cut>..<head>" Remnant line, from its cut ref so
// it matches what Integrate would replay. An effort cut before the cut ref existed
// still lists its branch as "Kept: effort/<id> <head> (no cut ref)", so drop and offshoot
// see it and respin falls back to a cherry-pick note; "" only when the branch is gone
// too. head reads a ref's sha.
func KeptLine(head func(ref string) (string, error), b bd.Bead) (string, error) {
	branch := git.EffortBranch(b.ID)
	cut, err := head(git.CutRef(b.ID))
	noCut := git.MissingRef(err)
	if err != nil && !noCut {
		return "", err
	}
	tip, err := head("refs/heads/" + branch)
	if noCut && git.MissingRef(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if noCut {
		return bd.FormatKeptNoCutLine(branch, tip), nil
	}
	return bd.FormatKeptLine(branch, cut, tip), nil
}

// KeptLiner is KeptLine bound to a head reader, for the seams that each carry one.
func KeptLiner(head func(ref string) (string, error)) func(bd.Bead) (string, error) {
	return func(b bd.Bead) (string, error) { return KeptLine(head, b) }
}

// ChildLines is the lines to append for a stranded child: its Kept: line first when kept
// yields one, then its Child: line.
func ChildLines(k bd.Bead, reason string, kept func(bd.Bead) (string, error)) ([]string, error) {
	lines := []string{ChildLine(k, reason)}
	kl, err := kept(k)
	if err != nil {
		return nil, err
	}
	if kl != "" {
		lines = append([]string{kl}, lines...)
	}
	return lines, nil
}

// SweepUnstarted lists each not-running kid on the Remnant, its Kept: line first when
// it holds a kept effort branch (kept reads it), and then force-closes them all
// obsolete: container landed; carried by <remnant>, returning their ids. Listing
// comes first, so a crash re-lists nothing new.
func SweepUnstarted(appendLines func(id string, lines ...string) error, forceCloseAll func(ids []string, reason string) error, kept func(bd.Bead) (string, error), remnantID string, kids []bd.Bead) ([]string, error) {
	reason := bd.CarriedByReason(remnantID)
	var swept []string
	for _, k := range kids {
		if Running(k) {
			continue
		}
		lines, err := ChildLines(k, reason, kept)
		if err != nil {
			return swept, err
		}
		if err := appendLines(remnantID, lines...); err != nil {
			return swept, err
		}
		swept = append(swept, k.ID)
	}
	if len(swept) == 0 {
		return nil, nil
	}
	return swept, forceCloseAll(swept, reason)
}
