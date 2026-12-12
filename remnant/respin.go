package remnant

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

// RespinSeams are Respin's git reads and writes beyond an exit's own, a field set so
// tests fake them. Respin reaches bd only through the bd helpers, called inline.
type RespinSeams struct {
	Seams
	Mainline  func() (string, error)
	Replay    func(tip, mainline, head string) (git.Replay, error)
	Seed      func(mainline, tree, subject string, trailers ...string) (string, error)
	Cut       func(name, base string) (bool, error)
	Adopt     func(old, new string) error
	CopyRef   func(src, dst string) error         // create-only ref copy
	Head      func(branch string) (string, error) // a branch's live tip
	MergeBase func(a, b string) (string, error)   // the cut a respin branch kept from mainline
}

// RealRespin is RespinSeams over the cwd's repo.
var RealRespin = RespinSeams{
	Seams: Real,
	Mainline: func() (string, error) {
		return git.FetchMainline(git.Repo("").ForgeRemote())
	},
	Replay:    git.Repo("").ReplayOnto,
	Seed:      git.Repo("").SeedCommit,
	Cut:       git.CutBranch,
	Adopt:     git.Repo("").AdoptEffort,
	CopyRef:   git.Repo("").CopyRefIfAbsent,
	Head:      func(b string) (string, error) { return git.Repo("").Head("refs/heads/" + b) },
	MergeBase: git.Repo("").MergeBase,
}

// copyNotes sets new's notes to old's under the Remnant's claim (ADR 0469 §3, row 22); a
// bead with none leaves new untouched. SetField replaces the whole field, so a re-run
// after a crash leaves the notes as they were, never a second copy.
func copyNotes(rem, old, new string) error {
	b, err := bd.Show(old)
	if err != nil || strings.TrimSpace(b.Notes) == "" {
		return err
	}
	// a Source: key line in the old notes would mark the re-file as a filed grilling
	return bd.SetField(new, bd.Notes, dropSourceLines(b.Notes), bd.UnderClaim(rem))
}

// HasRespin reports whether the Remnant's landed container already has a respin.
func HasRespin(remnant string) (bool, error) {
	_, ok, err := respinOf(remnant)
	return ok, err
}

// respinOf is the respin the Remnant's landed container already has, of the kind that
// container's respin takes: a Chart's is a Chart, a Checkpoint's a Checkpoint.
func respinOf(remnant string) (string, bool, error) {
	kind, err := respinKind(remnant)
	if err != nil {
		return "", false, err
	}
	return bd.SuccessorOf(remnant, kind)
}

// respinKind is the kind of the respin the Remnant's landed container takes. A Remnant
// with no landed container yet reads as a Checkpoint's.
func respinKind(remnant string) (contract.Kind, error) {
	id, ok, err := bd.RemnantLanded(remnant)
	if err != nil || !ok {
		return contract.KindCheckpoint, err
	}
	landed, err := bd.Show(id)
	if err != nil {
		return "", err
	}
	if landed.Kind == contract.KindChart {
		return contract.KindChart, nil
	}
	return contract.KindCheckpoint, nil
}

// publishChartRespin publishes the Remnant's Drafts (the respin Chart and its Drafts),
// and in the same batch closes the Remnant, then retires the landed Chart: closed
// respun: <respin> with a supersedes edge to the respin Chart, the shape a pivot uses.
// bd accepts closing the Remnant and then its parent Chart in one batch; the landed
// Chart's own open blocker does not refuse it either.
func publishChartRespin(remnant, landed, reason string) error {
	closings := []bd.Closing{{ID: remnant, Reason: reason}}
	var edges []bd.Edge
	if b, err := bd.Show(landed); err != nil {
		return err
	} else if b.Unclosed() {
		closings = append(closings, bd.Closing{ID: landed, Reason: reason})
	}
	respin := strings.TrimPrefix(reason, "respun: ")
	edges = append(edges, bd.Edge{From: landed, To: respin, Type: "supersedes"})
	_, err := bd.PublishAll(remnant, edges, closings)
	return err
}

func spawnRespin(remnant string, s bd.Successor) (string, error) {
	id, _, err := bd.SpawnSuccessorIfAbsent(remnant, s)
	return id, err
}

// publishRespin publishes the Remnant's Drafts (the respin) with the Remnant's close as
// the batch's closing: the one atomic commit point.
func publishRespin(remnant, reason string) error {
	_, err := bd.Publish(remnant, nil, &bd.Closing{ID: remnant, Reason: reason})
	return err
}

// RespinResult is what a respin did, for the caller to print.
type RespinResult struct {
	Result
	Checkpoint string   // the respin's id
	Title      string   // the respin's title
	Conflict   string   // the replay Conflict's title, "" when the replay was clean
	Refiled    []string // new member ids
}

// RespinTitle is the title of the respin of the landed Checkpoint.
func RespinTitle(landed bd.Bead) string { return "Respin of " + landed.Title }

// respinBody is the respin's body (Spec FR 36): never a Base:/Tip: line.
func respinBody(rem, landed bd.Bead, sha, spec, tip, strandedLine string) string {
	lines := []string{fmt.Sprintf("Respin of %s, which a Forge merge landed at %s; Remnant %s.", landed.ID, sha, rem.ID)}
	if spec != "" {
		lines = append(lines, "Spec: "+spec)
	}
	lines = append(lines, bd.FormatTipLines(tip, strandedLine)...)
	return strings.Join(lines, "\n")
}

// Respin cuts a new Checkpoint for the landed Checkpoint's Spec from fresh mainline,
// seeds it with the stranded range replayed three-way, re-files the Remnant's Builds
// and Critiques as its members, carries a before-land Errand's hold, and publishes the
// respin Draft with the Remnant's close respun: <checkpoint>. Each leg is skip-if-done
// so a re-run converges; that publish, with its closing, is the commit point. A
// conflicting replay cuts with no seed and files a replay Conflict that blocks every
// re-filed member until Franky's seed integrates.
func Respin(s RespinSeams, id string) (RespinResult, error) {
	// the Renumber hold is checked before take, which sweeps late children: a refused
	// respin has no side effects
	if cpID, ok, err := bd.RemnantLanded(id); err != nil {
		return RespinResult{}, err
	} else if ok {
		renumbers, err := bd.RenumberCheckpointsOf(cpID)
		if err != nil {
			return RespinResult{}, err
		}
		for _, c := range renumbers {
			if c.Unclosed() { // the respin goes second (ADR 0408 §1)
				return RespinResult{}, fmt.Errorf("respin of Remnant %s waits on Renumber Checkpoint %s; it holds until that closes", id, c.Title)
			}
		}
	}
	rem, landed, swept, err := takeFor(s.Seams, id, false)
	res := RespinResult{Result: Result{Swept: swept}}
	if err != nil {
		return res, err
	}
	isChart := landed.Kind == contract.KindChart
	kind := contract.KindCheckpoint
	if isChart {
		kind = contract.KindChart
	}
	renumbers, err := bd.RenumberCheckpointsOf(landed.ID)
	if err != nil {
		return res, err
	}
	moves, err := landedRenumberMoves(s, renumbers)
	if err != nil {
		return res, err
	}
	rb := bd.ParseRemnantBody(rem.Description)
	tip := rb.LandedTip()
	if tip == "" || tip == "unknown" {
		return res, fmt.Errorf("Remnant %s has no Landed-tip: there is no merge base to replay from; drop or offshoot it", rem.Title)
	}
	head, strandedLine, sha := rb.StrandedHead(), rb.StrandedLine(), rb.LandedSHA()
	// the old children a Chart's respin re-files, known before the body is built so the
	// body drops the Decisions-so-far lines citing them and the stamp rule can read them
	var refiled []bd.Bead
	if isChart {
		if refiled, err = chartRefileSet(rb); err != nil {
			return res, err
		}
	}
	spec := ""
	if !isChart {
		if spec, _, err = bd.SpecOf(landed.ID); err != nil {
			return res, err
		}
	}
	cpID, have, err := respinOf(rem.ID)
	if err != nil {
		return res, err
	}
	needsCut := !have
	if have {
		ok, err := s.HasBranch(git.BranchName(string(kind), cpID))
		if err != nil {
			return res, err
		}
		needsCut = !ok // already cut: its seed or lack of one is settled
	}
	var mainline string
	var replay git.Replay
	pinned := false // a replay Conflict from an earlier run already fixes the mainline
	if needsCut {
		if have {
			if mainline, pinned, err = existingReplayBase(cpID, kind); err != nil {
				return res, err
			}
		}
		if !pinned {
			if mainline, err = s.Mainline(); err != nil {
				return res, err
			}
		}
		if head != "" && !pinned {
			if replay, err = s.Replay(tip, mainline, head); err != nil {
				return res, err
			}
		}
	}
	if !have {
		parent, err := bd.InitiativeOf(landed)
		if err != nil {
			return res, err
		}
		succ := bd.Successor{
			Kind:      kind,
			Container: true,
			Title:     RespinTitle(landed),
			Parent:    parent,
			Context:   bd.ContextOf(landed),
			Repo:      bd.RepoStampOf(landed),
			DraftedBy: rem.ID, // a Draft until the final publish, so no tick sees it memberless
			// the Remnant's claim serializes the create (ADR 0469 §3, row 14); a hand-run respin passes it too
			Serializer: bd.UnderClaim(rem.ID),
		}
		if isChart {
			succ.Title = landed.Title // never "Respin of ..."
			succ.Description = chartRespinBody(rem, landed, sha, tip, head, refiled)
		} else {
			succ.Description = respinBody(rem, landed, sha, spec, tip, strandedLine)
		}
		if cpID, err = spawnRespin(rem.ID, succ); err != nil {
			return res, err
		}
	}
	res.Checkpoint, res.Title = cpID, RespinTitle(landed)
	if isChart {
		res.Title = landed.Title
		// with no open defog bead re-filed it goes straight to its Approval; otherwise the
		// promote-or-stamp judge decides once the members are done
		// Deviation from FR 34, on purpose: a Renumber move that landed also files a sweep
		// chart-conflict, an open defog member that the Chart must not be stamped past
		if len(refiled) == 0 && len(moves) == 0 {
			if err = bd.AddLabel(cpID, contract.LabelDefogged); err != nil {
				return res, err
			}
		}
	}
	conflictID := ""
	if needsCut {
		base := mainline
		rng := nami.ReplayRange{Mainline: mainline, Tip: tip, Head: head}
		// pinned: cut where the filed Conflict says, so its Replace integrate finds the container at Base:
		if pinned {
			res.Conflict = nami.ReplayConflictTitle(landed.Title)
		} else if head != "" && !replay.Clean() {
			// filed before the cut, so a re-run that finds the branch cut finds it too
			if conflictID, err = replayConflict(s, cpID, rem, landed, rng, isChart); err != nil {
				return res, err
			}
			res.Conflict = nami.ReplayConflictTitle(landed.Title)
		} else if head != "" {
			if base, err = s.Seed(mainline, replay.Tree, nami.ReplaySeedSubject(landed.Title),
				nami.ReplaySeedTrailers(rng, rem.ID)...); err != nil {
				return res, err
			}
		}
		if err = contexts.Stamp(landed, cpID); err != nil { // device:<name> (and repo:) before the cut, Spec D8
			return res, err
		}
		if _, err = s.Cut(git.BranchName(string(kind), cpID), base); err != nil {
			return res, err
		}
	}
	if conflictID == "" {
		if conflictID, err = existingReplayConflict(cpID, isChart); err != nil {
			return res, err
		}
		if conflictID != "" {
			res.Conflict = nami.ReplayConflictTitle(landed.Title)
		}
	}
	if res.Refiled, err = refile(s, rem, cpID, conflictID, isChart); err != nil {
		return res, err
	}
	if isChart {
		if err = respinChartLegs(s, landed, cpID); err != nil {
			return res, err
		}
		if err = sweepChart(s, moves, cpID, kind, mainline, needsCut, bd.UnderClaim(rem.ID)); err != nil {
			return res, err
		}
		return res, publishChartRespin(rem.ID, landed.ID, "respun: "+cpID)
	}
	if err = holdAfterBuildErrands(rem, cpID); err != nil {
		return res, err
	}
	if err = rebindBoundErrands(landed.ID, cpID); err != nil {
		return res, err
	}
	if err = carryErrands(rem, cpID); err != nil {
		return res, err
	}
	if err = sweepMoves(s, renumbers, cpID, bd.UnderClaim(rem.ID)); err != nil {
		return res, err
	}
	return res, publishRespin(rem.ID, "respun: "+cpID)
}

// respinChartLegs are the respin Chart's skip-if-done writes before the publish: each
// open blocker edge of the landed Chart copied onto it (a closed one is not), the
// prototype side ref copied create-only, and the landed Chart's outgoing ordering
// carried, so a re-run after a crash at any leg adds nothing twice.
func respinChartLegs(s RespinSeams, landed bd.Bead, cpID string) error {
	blockers, err := bd.OpenBlockers(landed.ID)
	if err != nil {
		return err
	}
	// reachable only for a blocker added after take: take refuses a frozen Chart (FR 22)
	for _, b := range blockers {
		if err := bd.Blocks(cpID, b.ID); err != nil {
			return err
		}
	}
	if err := s.CopyRef(git.PrototypeRef(landed.ID), git.PrototypeRef(cpID)); err != nil {
		return err
	}
	moved, skipped, err := bd.CarryOrdering(landed.ID, cpID)
	return eventlog.RecordCarry(bd.Bead{ID: landed.ID, Kind: contract.KindChart}, cpID, moved, skipped, err)
}

// chartRespinBody is the respin Chart's body: the landed Chart's own, without its
// Anchor: line and any Rate limited: marker, plus one Notes line saying where it came
// from. It has no Spec: line.
func chartRespinBody(rem, landed bd.Bead, sha, tip, head string, refiled []bd.Bead) string {
	lines := strings.Split(landed.Description, "\n")
	decisions := map[int]bool{} // line indexes inside the Decisions-so-far section
	for _, sec := range contract.ChartSections(lines) {
		if strings.EqualFold(sec.Name, "Decisions-so-far") {
			for i := sec.Head + 1; i < sec.End; i++ {
				decisions[i] = true
			}
		}
	}
	var keep []string
	dropping := false // inside a Decisions-so-far entry whose head cites a re-filed bead
	for i, l := range lines {
		if strings.HasPrefix(l, "Anchor:") || strings.HasPrefix(l, "Rate limited:") {
			continue
		}
		if decisions[i] || strings.HasPrefix(l, "Decisions-so-far:") {
			continuation := dropping && strings.TrimSpace(l) != "" && (l[0] == ' ' || l[0] == '\t')
			if !continuation {
				dropping = citesAny(l, refiled) // a re-filed bead reopens the question that line settled
			}
			if dropping {
				continue
			}
		} else {
			dropping = false
		}
		keep = append(keep, l)
	}
	stranded := tip + ".." + head
	if head == "" {
		stranded = "nothing"
	}
	note := fmt.Sprintf("- Respin of %s, which a Forge merge landed at %s; Remnant %s; Landed-tip %s; Stranded %s.",
		landed.Title, sha, rem.ID, tip, stranded)
	for _, sec := range contract.ChartSections(keep) {
		if strings.EqualFold(sec.Name, "Notes") {
			at := sec.End // after the section's last non-blank line
			for at > sec.Head+1 && strings.TrimSpace(keep[at-1]) == "" {
				at--
			}
			keep = slices.Insert(keep, at, note)
			return strings.TrimLeft(strings.Join(keep, "\n"), "\n")
		}
	}
	for len(keep) > 0 && strings.TrimSpace(keep[len(keep)-1]) == "" {
		keep = keep[:len(keep)-1]
	}
	keep = append(keep, "", "## Notes", note)
	return strings.TrimLeft(strings.Join(keep, "\n"), "\n")
}

// citesAny reports whether line names the id of any of beads as a whole token.
func citesAny(line string, beads []bd.Bead) bool {
	for _, b := range beads {
		if namesToken(line, b.ID) {
			return true
		}
	}
	return false
}

// namesToken reports whether text names id as a whole token, so a line naming mc-s1
// does not name mc-s.
func namesToken(text, id string) bool {
	return regexp.MustCompile(`(?:^|[^A-Za-z0-9._-])` + regexp.QuoteMeta(id) + `(?:$|[^A-Za-z0-9_.-]|\.(?:[^A-Za-z0-9]|$))`).MatchString(text)
}

// chartRefilable reports whether a closed child of a landed Chart is re-filed: a
// grilling, research or prototype, except a grilling found from a chart-conflict (its
// escalation, which the replay's own conflict supersedes).
func chartRefilable(old bd.Bead) (bool, error) {
	switch old.Kind {
	case contract.KindResearch, contract.KindPrototype:
		return true, nil
	case contract.KindGrilling:
		for _, from := range old.DiscoveredFrom {
			src, err := bd.Show(from)
			if err != nil {
				return false, err
			}
			if src.Kind == contract.KindChartConflict {
				return false, nil
			}
		}
		return true, nil
	}
	return false, nil
}

// chartRefileSet is the old children of the Remnant a Chart respin re-files, in the
// Remnant's order: its grilling, research and prototype Child: lines, minus Drafts and
// escalations.
func chartRefileSet(rb bd.RemnantBody) ([]bd.Bead, error) {
	var out []bd.Bead
	for _, c := range rb.Children() {
		if strings.HasSuffix(c.Value, draftMark) {
			continue
		}
		old, err := bd.Show(c.ID)
		if err != nil {
			return nil, err
		}
		if ok, err := chartRefilable(old); err != nil {
			return nil, err
		} else if ok {
			out = append(out, old)
		}
	}
	return out, nil
}

// quoteSource turns a Merge Request thread's grilling into a plain one: each Source:
// key line is removed and the rest of the thread kept, so the body no longer carries
// the key that marks a filed grilling.
func quoteSource(body string) string { return dropSourceLines(body) }

// dropSourceLines removes every Source: key line from text.
func dropSourceLines(text string) string {
	var keep []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(l, "Source:") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// refile files an open member of the respin for each child the Remnant lists as a
// Child: of a kind the respin re-files (a Checkpoint's: Builds and Critiques; a
// Chart's: grillings, research and prototypes), superseding the old closed child. A
// Child: with a Kept: effort adopts it; one whose cut ref is gone is filed unadopted
// with the kept ref named as a cherry-pick source. Anything else is process, left closed.
func refile(s RespinSeams, rem bd.Bead, cpID, blocker string, isChart bool) ([]string, error) {
	rb := bd.ParseRemnantBody(rem.Description)
	claimed := map[string]bool{} // members already superseding one of the old children
	for _, c := range rb.Children() {
		id, err := bd.SupersededBy(c.ID)
		if err != nil {
			return nil, err
		}
		if id != "" {
			claimed[id] = true
		}
	}
	var filed []string
	for _, c := range rb.Children() {
		oldID := c.ID
		old, err := bd.Show(oldID)
		if err != nil {
			return filed, err
		}
		if isChart {
			if ok, err := chartRefilable(old); err != nil {
				return filed, err
			} else if !ok {
				continue
			}
		} else if old.Kind != contract.KindBuild && old.Kind != contract.KindCritique {
			continue
		}
		if strings.HasSuffix(c.Value, draftMark) {
			continue
		}
		newID, err := bd.SupersededBy(oldID)
		if err != nil {
			return filed, err
		}
		if newID == "" { // member, edge and adoption are each skip-if-done, in crash order
			if newID, err = memberFor(cpID, old, claimed, bd.UnderClaim(rem.ID)); err != nil {
				return filed, err
			}
			claimed[newID] = true
			filed = append(filed, newID)
			if blocker != "" {
				if err := bd.Blocks(newID, blocker); err != nil {
					return filed, err
				}
			}
			if err := bd.Supersede(oldID, newID); err != nil {
				return filed, err
			}
		}
		if k, ok := rb.KeptFor(git.EffortBranch(oldID)); ok {
			adopted, err := adopt(s, oldID, newID, k.Value)
			if err != nil {
				return filed, err
			}
			if isChart {
				if err := chartAdoptLegs(s, rem.ID, old, newID, adopted); err != nil {
					return filed, err
				}
			}
		}
	}
	return filed, nil
}

// memberFor is the respin's member for old: one of cpID's Builds or Critiques already
// filed under old's kind and title (a crash after the create) that no other old child
// has claimed, else a new one: two stranded children may share a title.
func memberFor(cpID string, old bd.Bead, claimed map[string]bool, claim bd.Serializer) (string, error) {
	kids, err := bd.ListChildren(cpID)
	if err != nil {
		return "", err
	}
	for _, k := range kids {
		if k.Kind == old.Kind && k.Title == old.Title && k.Unclosed() && !claimed[k.ID] {
			return k.ID, nil
		}
	}
	body := old.Description
	if old.Kind == contract.KindCritique {
		body = dropPins(body)
	}
	if old.Kind == contract.KindGrilling {
		body = quoteSource(body)
	}
	return bd.SpawnChild(cpID, bd.Successor{Kind: old.Kind, Title: old.Title, Description: body, Serializer: claim})
}

// adopt gives newID oldID's kept effort, once: effort/<new> existing is done. Only a
// missing cut ref falls back to a cherry-pick note on the member; any other error stops.
// It reports whether newID holds the adopted effort.
func adopt(s RespinSeams, oldID, newID, kept string) (bool, error) {
	if ok, err := s.HasBranch(git.EffortBranch(newID)); err != nil || ok {
		return ok, err
	}
	err := s.Adopt(oldID, newID)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, git.ErrNoCutRef) {
		return false, err
	}
	note := "Cherry-pick source: " + kept + " (its cut ref is gone, so the effort was not adopted)"
	return false, bd.AppendLines(newID, note)
}

// chartAdoptLegs completes a finished Chart child's re-file: the Adopted: line the
// session reads as "this work is already mine", and the old bead's notes. Both are
// skip-if-done, so a crash after the adoption converges.
func chartAdoptLegs(s RespinSeams, rem string, old bd.Bead, newID string, adopted bool) error {
	if adopted {
		line := fmt.Sprintf("Adopted: %s (work of %s, finished; integrate and close)", git.EffortBranch(old.ID), old.Title)
		if err := bd.AppendLines(newID, line); err != nil {
			return err
		}
	}
	return copyNotes(rem, old.ID, newID)
}

// replayKind is the kind of a respin's replay conflict: a Chart's is a chart-conflict
// (Nami resolves it), a Checkpoint's a Conflict (Franky).
func replayKind(isChart bool) contract.Kind {
	if isChart {
		return contract.KindChartConflict
	}
	return contract.KindConflict
}

// existingReplayConflict is the id of cpID's replay conflict, "" when it has none.
func existingReplayConflict(cpID string, isChart bool) (string, error) {
	kids, err := bd.ListChildren(cpID)
	if err != nil {
		return "", err
	}
	for _, k := range kids {
		if k.Kind == replayKind(isChart) && nami.BodyVariant(k.Description) == nami.ConflictReplay {
			return k.ID, nil
		}
	}
	return "", nil
}

// existingReplayBase is the Base: of the respin's replay Conflict, when an earlier run
// filed one: the branch must be cut there, not at a mainline that has moved since.
func existingReplayBase(cpID string, kind contract.Kind) (string, bool, error) {
	kids, err := bd.ListChildren(cpID)
	if err != nil {
		return "", false, err
	}
	for _, k := range kids {
		if k.Kind == replayKind(kind == contract.KindChart) && nami.BodyVariant(k.Description) == nami.ConflictReplay {
			base, ok := git.ParseBase(k.Description)
			return base, ok, nil
		}
	}
	return "", false, nil
}

// replayConflict files the respin's replay Conflict, once: pinned Base: mainline and
// Tip: the old head, with the range start in its Replay-from: line (Spec mc-d8xi1 D6).
func replayConflict(s RespinSeams, cpID string, rem, landed bd.Bead, rng nami.ReplayRange, isChart bool) (string, error) {
	if id, err := existingReplayConflict(cpID, isChart); err != nil || id != "" {
		return id, err
	}
	body := nami.ReplayConflictBody(rem.ID, landed.Title, rng)
	if isChart {
		body = nami.ReplayChartConflictBody(rem.ID, landed.Title, cpID, rng)
	}
	return bd.SpawnChild(cpID, bd.Successor{
		Kind:        replayKind(isChart),
		Title:       nami.ReplayConflictTitle(landed.Title),
		Description: body,
		Serializer:  bd.UnderClaim(rem.ID),
	})
}

// dropPins is body without its Base: and Tip: lines, so the member integrates in
// Squash mode rather than being closed moot by offPin.
func dropPins(body string) string {
	var keep []string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "Base:") || strings.HasPrefix(l, "Tip:") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n")
}

// carryErrands copies each before-land Errand's blocks edge onto the respin, so the
// land hold applies to the work that will land.
func carryErrands(rem bd.Bead, cpID string) error {
	for _, id := range bd.ParseRemnantBody(rem.Description).ErrandIDs() {
		e, err := bd.Show(id)
		if err != nil {
			return err
		}
		if !e.Unclosed() {
			continue
		}
		if err := bd.Blocks(cpID, id); err != nil {
			return err
		}
	}
	return nil
}

// sweepTitlePrefix opens the title of the respin's sweep member, which marks it as filed.
const sweepTitlePrefix = "Sweep references to renumbered "

// landedRenumberMoves are the moves every same-land Renumber Checkpoint landed.
func landedRenumberMoves(s RespinSeams, renumbers []bd.Bead) ([]string, error) {
	var moves []string
	for _, c := range renumbers {
		m, _, err := landedMoves(s.Moves, c)
		if err != nil {
			return nil, err
		}
		moves = append(moves, m...)
	}
	return moves, nil
}

// sweepMoves files the respin's last member when a same-land Renumber Checkpoint landed
// its moves (ADR 0408 §4): a Franky Build worded as crew doc sequence-renumber.md step 5,
// blocked by every other member. It is skip-if-done, and re-adds the edges on a re-run.
func sweepMoves(s RespinSeams, renumbers []bd.Bead, cpID string, claim bd.Serializer) error {
	moves, err := landedRenumberMoves(s, renumbers)
	if err != nil || len(moves) == 0 {
		return err
	}
	return fileSweep(cpID, contract.KindBuild, sweepTitlePrefix+strings.Join(moves, ", "), func() (string, error) {
		return sweepBody(cpID, moves), nil
	}, claim)
}

// sweepChart is the respin Chart's twin of sweepMoves: a sweep chart-conflict, pinned
// Base: the mainline the Chart was cut at and Tip: its head now, blocked by every other
// member, the replay chart-conflict included. mainline is this run's cut point when
// cut is true; a re-run that finds the branch cut reads it back from the branch.
func sweepChart(s RespinSeams, moves []string, cpID string, kind contract.Kind, mainline string, cut bool, claim bd.Serializer) error {
	if len(moves) == 0 {
		return nil
	}
	branch := git.BranchName(string(kind), cpID)
	return fileSweep(cpID, contract.KindChartConflict, nami.SweepChartConflictTitle(moves), func() (string, error) {
		base := mainline
		if !cut {
			head, err := s.Head(branch)
			if err != nil {
				return "", err
			}
			tip, err := s.Mainline()
			if err != nil {
				return "", err
			}
			if base, err = s.MergeBase(head, tip); err != nil {
				return "", err
			}
		}
		head, err := s.Head(branch)
		if err != nil {
			return "", err
		}
		return nami.SweepChartConflictBody(cpID, base, head, moves), nil
	}, claim)
}

// fileSweep files the one sweep member of kind under cpID, titled with sweepTitlePrefix
// or nami's sweep title, if absent, and blocks it on every other member.
func fileSweep(cpID string, kind contract.Kind, title string, body func() (string, error), claim bd.Serializer) error {
	kids, err := bd.ListChildren(cpID)
	if err != nil {
		return err
	}
	sweep := ""
	for _, k := range kids {
		if k.Kind == kind && strings.HasPrefix(k.Title, sweepTitlePrefix) {
			sweep = k.ID
		}
	}
	if sweep == "" {
		d, err := body()
		if err != nil {
			return err
		}
		if sweep, err = bd.SpawnChild(cpID, bd.Successor{Kind: kind, Title: title, Description: d, Serializer: claim}); err != nil {
			return err
		}
		if kids, err = bd.ListChildren(cpID); err != nil {
			return err
		}
	}
	for _, k := range kids {
		if k.ID != sweep {
			if err := bd.Blocks(sweep, k.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// sweepBody is the sweep Build's brief: crew doc sequence-renumber.md step 5 over the
// moves that landed, scoped to the respin branch's files and its own beads.
func sweepBody(cpID string, moves []string) string {
	var b strings.Builder
	b.WriteString("A Renumber Checkpoint landed these moves on mainline, and the respin's replayed and new work may still cite the old numbers. " +
		"Read crew doc sequence-renumber.md and do step 5 (sweep stale references to each moved number) for each move:\n\n")
	for _, m := range moves {
		fmt.Fprintf(&b, "Move: %s\n", m)
	}
	fmt.Fprintf(&b, "\nFile sweep: the files this branch changed (git diff --name-only $(git merge-base <mainline> HEAD) HEAD).\n")
	fmt.Fprintf(&b, "Bead sweep: Checkpoint %s and its member beads (bd children %s); no other bead.\n", cpID, cpID)
	return b.String()
}
