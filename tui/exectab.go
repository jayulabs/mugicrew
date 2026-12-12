package tui

// The Execute tab (Spec mc-lu2x.21, ADR 0170): an Actionable queue over every open
// Checkpoint and Spec grouped by Initiative, plus the Errands and Pivots that wait on,
// hold or gate a Checkpoint. Modelled on Defog: a thin client over the shell's
// snapshot (graphData), routing enter and b through the shared queue-tab gates.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

// Row kinds.
const (
	eSec    = iota // 'Actionable' or an Initiative / No Initiative header
	ePlace         // the empty-Actionable placeholder
	eAct           // an Actionable HITL bead
	eCP            // a Checkpoint
	eSpec          // a Spec
	eMem           // an open member of a Checkpoint
	eSide          // an Errand or Pivot waiting on a Checkpoint, not a member
	eSum           // '▸ N closed'
	eClosed        // a closed member inside an expanded '▸ N closed'
	eLive          // a Live effort in the Live section
	eCPS           // an open Checkpoint in the Checkpoints section: status only
	eLanded        // a closed Checkpoint in 'Landed in last 24h': status only
	eSPS           // an open Spec in the Specs section: status only
	eMR            // an open MR Watch in the Merge Requests section
)

const (
	actKey   = "s:act"
	liveKey  = "s:live"  // the Live section: unfolded by default like actKey, never pruned
	mrsKey   = "s:mrs"   // the Merge Requests section right below Live: likewise
	specsKey = "s:specs" // the Specs section between Live and Checkpoints: likewise
	cpsKey   = "s:cps"   // the Checkpoints section between Live and Initiatives: likewise
	treeKey  = "s:tree"  // the Initiatives section above the tree: likewise

	livePrefix   = "live:"           // a Live row's key is livePrefix + the bead id
	liveNone     = liveKey + "/none" // the empty Live section's placeholder
	liveEmpty    = "nothing is running"
	mrsPrefix    = "mrs:"           // a Merge Requests row's key is mrsPrefix + the Watch's id
	mrsNone      = mrsKey + "/none" // the empty Merge Requests section's placeholder
	mrsEmpty     = "no open Merge Requests"
	mrsDetail    = "Every open Checkpoint Merge Request, under the gitlab land strategy. d shows its link."
	specsPrefix  = "specs:"           // a Specs row's key is specsPrefix + the bead id
	specsNone    = specsKey + "/none" // the empty Specs section's placeholder
	specsEmpty   = "no open Specs"
	specsDetail  = "Every open published Spec. Status only."
	cpsPrefix    = "cps:"           // a Checkpoints row's key is cpsPrefix + the bead id
	cpsNone      = cpsKey + "/none" // the empty Checkpoints section's placeholder
	cpsEmpty     = "no open Checkpoints"
	landedKey    = cpsKey + "/landed" // the nested 'Landed in last 24h' header: folded by default
	landedPrefix = "landed:"          // a Landed row's key is landedPrefix + the Checkpoint's id
	landedWindow = 24 * time.Hour
	landedRefuse = "landed — nothing to launch"
	cpsDetail    = "Every open Checkpoint with its Rollup: where it is in its land cycle. Status only."
	liveDetail   = "The efforts the crew is running: live AFK efforts and alive sessions."
)

// otherSection is sel's key in the other of Actionable and Live ("act:<id>" <-> "live:<id>"),
// or "" when sel is neither.
func otherSection(sel string) string {
	if id, ok := strings.CutPrefix(sel, "act:"); ok {
		return livePrefix + id
	}
	if id, ok := strings.CutPrefix(sel, livePrefix); ok {
		return "act:" + id
	}
	return ""
}

// launchMover is a tab with Actionable and Live sections: a launch from one of its
// Actionable rows moves its cursor off the launched bead's row.
type launchMover interface{ afterLaunch(id string) component }

// afterLaunch is sel once bead id leaves Actionable by a launch: the row that takes its
// place in keys (the Actionable rows' keys before the launch), else the previous one,
// else the placeholder. Any other selection is left alone.
func afterLaunch(sel, id string, keys []string) string {
	i := slices.Index(keys, "act:"+id)
	if sel != "act:"+id || i < 0 {
		return sel
	}
	switch {
	case i+1 < len(keys):
		return keys[i+1]
	case i > 0:
		return keys[i-1]
	}
	return actKey + "/none"
}

func (t execTab) afterLaunch(id string) component {
	t.sel = afterLaunch(t.sel, id, rowKeys(t.g.actionable(), func(r eRow) string { return r.key }))
	return t
}

func rowKeys[R any](rows []R, key func(R) string) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = key(r)
	}
	return out
}

// liveHeaderText is the Live section header's detail.
func liveHeaderText(title string) string {
	return title + "\n\n" + liveDetail + "\n\nenter does nothing here (space folds)."
}

// eRow is one list line. key is the fold and selection key: "s:act", "i:<initID>",
// "act:<id>", "live:<id>", "side:<id>", the bead id, or "<cpID>/closed".
type eRow struct {
	kind    int
	key     string
	title   string   // a header's title
	init    *bd.Bead // a header's Initiative; nil for No Initiative
	b, cp   *bd.Bead // the bead; the Checkpoint it sits under or waits on
	rel     string   // eAct/eSide/eLive: member, gates, before land, after land
	members []*bd.Bead
	depth   int
}

// id is the row's bead id, "" on a row with no bead.
func (r eRow) id() string {
	if r.b == nil {
		return ""
	}
	return r.b.ID
}

// shadeIn reduces the row for the ancestor shade: a bead row stands for its bead, an
// Initiative header for its Initiative. An Errand or Pivot's cp is only a hint, not an ancestor.
func (r eRow) shadeIn() shadeIn {
	switch r.kind {
	case eSec:
		s := shadeIn{grp: r.key, head: !isSectionKey(r.key)}
		if r.init != nil {
			s.id = r.init.ID
		}
		return s
	case eAct:
		return shadeIn{id: r.b.ID, act: true}
	case eLive:
		return shadeIn{id: r.b.ID, act: true, live: true}
	case eCP, eCPS, eSPS, eMR, eLanded, eSpec, eMem, eSide, eClosed:
		return shadeIn{id: r.b.ID}
	}
	return shadeIn{}
}

// cpAct is whether the row is an own-paused Checkpoint in Actionable's paused band.
func (r eRow) cpAct() bool { return r.kind == eAct && r.b.Container }

// leaf is whether enter routes the row as an open HITL leaf (blocked and paused refuse).
func (r eRow) leaf() bool {
	return r.b != nil && r.kind != eClosed && isHITL(r.b) && !bd.AwaitingUndraft(*r.b) && !r.b.Container // a waiting fallback Approval's next step is the un-draft, not a session (Spec FR 28)
}

// selectable is whether the cursor may rest on the row: not on a placeholder.
func (r eRow) selectable() bool { return r.kind != ePlace }

// isSection is whether the row is a top-level section header.
func (r eRow) isSection() bool { return r.kind == eSec && (isSectionKey(r.key) || r.key == noInitKey) }

// noInitKey is the No Initiative section's fold key, as in Ideate.
const noInitKey = "i:"

// isSectionKey is whether key is the Actionable, Live, Checkpoints or Initiatives section's header.
func isSectionKey(key string) bool {
	return key == actKey || key == liveKey || key == mrsKey || key == specsKey || key == cpsKey || key == treeKey
}

// liveTitle is the Live header text "Live (N)", all bold in the live green.
func liveTitle(title string) string {
	name, n, _ := strings.Cut(title, " ")
	return aliveSt.Bold(true).Render(name + " " + n)
}

// execLive is a status the Execute tab lists; Drafts (deferred) and closed beads are out.
func execLive(b bd.Bead) bool {
	return !b.Event && (b.Status == "open" || b.Status == "in_progress" || b.Status == "blocked")
}

// execListed splits the listed beads: every live Checkpoint and Spec.
func execListed(beads []bd.Bead) (cps, specs []*bd.Bead) {
	for i, b := range beads {
		if !execLive(b) {
			continue
		}
		switch b.Kind {
		case contract.KindCheckpoint:
			cps = append(cps, &beads[i])
		case contract.KindSpec:
			specs = append(specs, &beads[i])
		}
	}
	return
}

// waiters are cp's non-member related beads with their relation: gating Pivots and
// before-land Errands (in cp.BlockedBy), and after-land Errands (blocked by cp).
func (g graphData) waiters(cp *bd.Bead) (out []*bd.Bead, rel []string) {
	pos := func(yield func(int) bool) { // every bead position, or only the candidates through the index
		if g.idx == nil {
			for i := range g.beads {
				if !yield(i) {
					return
				}
			}
			return
		}
		var cand []int
		for _, id := range cp.BlockedBy {
			if i, ok := g.idx.byID[id]; ok {
				cand = append(append(cand, i), g.idx.dups[id]...)
			}
		}
		cand = append(cand, g.idx.blockers[cp.ID]...)
		slices.Sort(cand)
		for _, i := range slices.Compact(cand) {
			if !yield(i) {
				return
			}
		}
	}
	for i := range pos {
		b := g.beads[i]
		if !execLive(b) {
			continue
		}
		switch {
		case b.Kind == contract.KindPivot && slices.Contains(cp.BlockedBy, b.ID):
			out, rel = append(out, &g.beads[i]), append(rel, "gates")
		case b.Kind == contract.KindErrand && slices.Contains(cp.BlockedBy, b.ID):
			out, rel = append(out, &g.beads[i]), append(rel, "before land")
		case b.Kind == contract.KindErrand && slices.Contains(b.BlockedBy, cp.ID):
			out, rel = append(out, &g.beads[i]), append(rel, "after land")
		}
	}
	return
}

// cpKids splits a Checkpoint's own children into open and closed ones, each in
// beadCmp order. Drafts and events are out.
func (g graphData) cpKids(cp *bd.Bead) (open, closed []*bd.Bead) {
	for _, i := range g.children(cp.ID) {
		b := g.beads[i]
		if b.Event || b.Status == "deferred" {
			continue
		}
		if b.Status == "closed" {
			closed = append(closed, &g.beads[i])
		} else {
			open = append(open, &g.beads[i])
		}
	}
	byCmp := func(a, b *bd.Bead) int { return g.rowCmp(*a, *b) }
	slices.SortStableFunc(open, byCmp)
	slices.SortStableFunc(closed, byCmp)
	return
}

// actionable is the human's queue: each listed Checkpoint's open Approval and Surgery
// members plus its waiters and Errands, deduped by id and banded (waiting, ready, then
// own-paused, where every other own-paused ready member joins too).
func (g graphData) actionable() []eRow {
	wait, dead, front, paused := g.actionBands()
	return slices.Concat(wait, dead, front, paused)
}

// actionBands is actionable's bands: waiting on the human, dead sessions, ready, then own-paused. The amber count is wait alone.
func (g graphData) actionBands() (wait, dead, front, paused []eRow) {
	var rows, memberPaused []eRow
	cps, _ := execListed(g.beads)
	seen := map[string]bool{}
	for _, cp := range cps { // a Chart's Approval is Defog's, not Execute's
		open, _ := g.cpKids(cp)
		var cand []*bd.Bead
		var rel []string
		for _, m := range open {
			if (m.Kind == contract.KindSurgery && cp.Kind == contract.KindCheckpoint || m.Kind == contract.KindApproval && (isHITL(m) || bd.AwaitingUndraft(*m))) && !m.Container { // an AFK Approval is the loop's, not Actionable's (Spec D5), unless it awaits the human's un-draft
				cand, rel = append(cand, m), append(rel, "member")
			} else if cp.Kind == contract.KindCheckpoint && !m.Container && (g.ownPausedReady(m) || g.heldBehindMainline(m)) { // paused band only: own-paused (Spec mc-llx8 FR 1-2, 9) or held by the computed behind-mainline leg (Spec mc-gufqi.13 FR 1)
				memberPaused = append(memberPaused, eRow{kind: eAct, key: "act:" + m.ID, b: m, cp: cp, rel: "member", depth: 1})
			}
		}
		if cp.Kind == contract.KindCheckpoint {
			w, wr := g.waiters(cp)
			cand, rel = append(cand, w...), append(rel, wr...)
		}
		for i, b := range cand {
			if seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			rows = append(rows, eRow{kind: eAct, key: "act:" + b.ID, b: b, cp: cp, rel: rel[i], depth: 1})
		}
	}
	rows = append(rows, g.errandRows(cps, seen)...)
	for _, r := range g.remnants() { // its landed Checkpoint is closed: no listed Checkpoint reaches it
		if !seen[r.b.ID] {
			seen[r.b.ID] = true
			rows = append(rows, eRow{kind: eAct, key: "act:" + r.b.ID, b: r.b, cp: r.landed, rel: remnantRel, depth: 1})
		}
	}
	wait, dead, front, paused = band(g, rows, func(r eRow) *bd.Bead { return r.b })
	for _, r := range memberPaused { // after the Errand pass, so a waiter or Errand member stays one row
		if !seen[r.b.ID] {
			seen[r.b.ID] = true
			paused = append(paused, r)
		}
	}
	for _, cp := range cps { // an own-paused unblocked Checkpoint, a row like its Checkpoints-section row
		if g.ownPausedReady(cp) {
			paused = append(paused, eRow{kind: eAct, key: "act:" + cp.ID, b: cp, cp: cp, depth: 1})
		}
	}
	row := func(b *bd.Bead) eRow {
		r := eRow{kind: eAct, key: "act:" + b.ID, b: b, depth: 1}
		if p := g.beadByID(b.Parent); p.Kind == contract.KindCheckpoint {
			r.cp, r.rel = p, "member"
		}
		return r
	}
	placed := func() map[string]bool {
		return idSet(slices.Concat(wait, dead, front, paused), func(r eRow) *bd.Bead { return r.b })
	}
	for _, b := range g.homeDead(tabExecute, placed()) { // before the paused sweep: dead is never also paused
		dead = append(dead, row(b))
	}
	slices.SortStableFunc(dead, func(a, b eRow) int { return g.rowCmp(*a.b, *b.b) })
	for _, b := range g.homePaused(tabExecute, placed()) {
		paused = append(paused, row(b))
	}
	slices.SortStableFunc(paused, func(a, b eRow) int { return g.rowCmp(*a.b, *b.b) })
	return
}

// heldBehindMainline is whether open non-container Build b joins Actionable's paused band as
// held behind mainline: no own paused:* label (those join as own-paused), not blocked, no live,
// launching or exited session, and the verdict's behind-mainline leg alone names a holder (never
// loop.Judge, whose earlier legs need the bd ready frontier).
func (g graphData) heldBehindMainline(b *bd.Bead) bool {
	if b.Kind != contract.KindBuild || b.Container || b.Status != "open" || bd.Paused(*b) || g.blocked(b) || g.running(b) || g.sessions[b.ID].State == session.Exited {
		return false
	}
	held, err := loop.BehindMainlineBy(*b, snapView{g})
	return err == nil && len(held) > 0
}

// errandAt is the hint relation of Errand b: "before land" with the first listed Checkpoint
// holding it in BlockedBy, else none (nil, "").
func errandAt(b *bd.Bead, cps []*bd.Bead) (*bd.Bead, string) {
	for _, cp := range cps {
		if slices.Contains(cp.BlockedBy, b.ID) {
			return cp, "before land"
		}
	}
	return nil, ""
}

// errandRows is an Actionable row for every live Errand not yet seen, wherever it sits; banding
// drops the blocked, Live and exited ones.
func (g graphData) errandRows(cps []*bd.Bead, seen map[string]bool) (rows []eRow) {
	for i, b := range g.beads {
		if b.Kind != contract.KindErrand || !execLive(b) || seen[b.ID] {
			continue
		}
		seen[b.ID] = true
		cp, rel := errandAt(&g.beads[i], cps)
		rows = append(rows, eRow{kind: eAct, key: "act:" + b.ID, b: &g.beads[i], cp: cp, rel: rel, depth: 1})
	}
	return
}

// liveRows is the Live section: every Live effort among the tab's tree beads (its
// Checkpoints, Specs, open members and waiters), in beadCmp order, each with the
// Checkpoint it sits under or waits on for its context hint. actRows are the build's
// Actionable rows, computed once by execList.
func (g graphData) liveRows(actRows []eRow) []eRow {
	cps, specs := execListed(g.beads)
	type at struct {
		cp  *bd.Bead
		rel string
	}
	where, cands := map[string]at{}, []*bd.Bead{}
	add := func(b, cp *bd.Bead, rel string) {
		if _, ok := where[b.ID]; !ok {
			where[b.ID] = at{cp, rel}
			cands = append(cands, b)
		}
	}
	for i, b := range g.beads { // every live Errand, hinted only by a listed Checkpoint it holds
		if b.Kind == contract.KindErrand && execLive(b) {
			cp, rel := errandAt(&g.beads[i], cps)
			add(&g.beads[i], cp, rel)
		}
	}
	for _, r := range g.remnants() {
		add(r.b, r.landed, remnantRel)
	}
	for _, cp := range cps {
		add(cp, nil, "")
		open, _ := g.cpKids(cp)
		for _, m := range open {
			add(m, cp, "member")
		}
		w, rel := g.waiters(cp)
		for i, x := range w {
			add(x, cp, rel[i])
		}
	}
	for _, sp := range specs {
		add(sp, nil, "")
	}
	var rows []eRow
	act := idSet(actRows, func(r eRow) *bd.Bead { return r.b })
	for _, b := range g.liveBeads(cands, act) {
		rows = append(rows, eRow{kind: eLive, key: livePrefix + b.ID, b: b, cp: where[b.ID].cp, rel: where[b.ID].rel, depth: 1})
	}
	return rows
}

// specsRows is the Specs section's rows: every listed Spec, by beadCmp.
func (g graphData) specsRows() []eRow {
	_, specs := execListed(g.beads)
	slices.SortStableFunc(specs, func(a, b *bd.Bead) int { return g.rowCmp(*a, *b) })
	rows := make([]eRow, len(specs))
	for i, sp := range specs {
		rows[i] = eRow{kind: eSPS, key: specsPrefix + sp.ID, b: sp, depth: 1}
	}
	return rows
}

// cpsRows is the Checkpoints section's rows: every listed Checkpoint, by Rollup rank then beadCmp.
func (g graphData) cpsRows() []eRow {
	cps, _ := execListed(g.beads)
	rank := map[string]int{}
	for _, cp := range cps {
		rank[cp.ID] = g.rollup(cp).Rank
	}
	slices.SortStableFunc(cps, func(a, b *bd.Bead) int {
		if c := rank[a.ID] - rank[b.ID]; c != 0 {
			return c
		}
		return g.rowCmp(*a, *b)
	})
	rows := make([]eRow, len(cps))
	for i, cp := range cps {
		rows[i] = eRow{kind: eCPS, key: cpsPrefix + cp.ID, b: cp, cp: cp, depth: 1}
	}
	return rows
}

// mrRows is a tab's Merge Requests section rows and whether the section shows (Spec D1): an
// unusable land_strategy shows it with no rows, gitlab with every open non-Draft MR Watch
// whose resolved container is of kind cont (Checkpoint on Execute, Chart on Defog), local
// not at all. Rows run in their container's beadCmp order.
func (g graphData) mrRows(cont contract.Kind) (rows []eRow, shown bool) {
	if g.landErr != nil {
		return nil, true
	}
	if g.landName != git.LandStrategyGitlab {
		return nil, false
	}
	for i, w := range g.beads {
		if w.Kind != contract.KindMRWatch || w.Event || !w.Unclosed() || bd.IsDraft(w) {
			continue
		}
		if p := g.beadIndex(w.Parent); p >= 0 && g.beads[p].Kind == cont {
			rows = append(rows, eRow{kind: eMR, key: mrsPrefix + w.ID, b: &g.beads[i], cp: &g.beads[p], rel: "watches", depth: 1})
		}
	}
	slices.SortStableFunc(rows, func(a, b eRow) int { return g.rowCmp(*a.cp, *b.cp) })
	return rows, true
}

// mrLine is an MR row's text: the ref (the context named only for the nested body form, as
// the rollup qualifier does), the Watch's container title, and the status word of the
// container's open unpaused Landing, left out when it has none or the status is unmapped;
// stabilizing (graph-derived, g.stabilizing) takes its place while the crew still owes the MR work,
// and all green (the Watch's own Forge lines) outranks the Landing's word but not stabilizing.
// A closed container instead reads closing out · N due · M failing from the Watch's own lines.
func (g graphData) mrLine(w, cp *bd.Bead) string {
	var parts []string
	if ref := mrRef(w, cp); ref != "" {
		parts = append(parts, ref)
	}
	parts = append(parts, cp.Title)
	status, due, failing := g.mrStatus(w, cp)
	if status != "" {
		parts = append(parts, status)
	}
	if status == mrClosingOut {
		if due > 0 {
			parts = append(parts, fmt.Sprintf("%d due", due))
		}
		if failing > 0 {
			parts = append(parts, fmt.Sprintf("%d failing", failing))
		}
	}
	return strings.Join(parts, " · ")
}

// mrRef is the Watch's recorded MR ref as the tab prints it, "" when it records none.
func mrRef(w, cp *bd.Bead) string {
	path, iid := git.RecordedMRPath(w.Description)
	if iid == 0 {
		return ""
	}
	ctxName := ""
	if path != "" {
		ctxName = bd.ContextOf(*cp)
	}
	return git.MRRef(ctxName, iid)
}

// mrClosingOut is the status word of a Watch whose container is closed.
const mrClosingOut = "closing out"

// mrStatus is an MR row's status word, "" when the tab prints none, and, only for closing
// out, the Watch's own close-out counts (0 when its line is absent or not positive).
func (g graphData) mrStatus(w, cp *bd.Bead) (status string, due, failing int) {
	if !cp.Unclosed() { // an outliving Watch: its container is closed, so it has no Landing word
		count := func(prefix string) int {
			raw, _ := git.ParseLine(w.Description, strings.TrimSpace(prefix))
			n, _, _ := strings.Cut(raw, ":")
			if k, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && k > 0 {
				return k
			}
			return 0
		}
		return mrClosingOut, count(contract.CloseOutsDuePrefix), count(contract.CloseOutsFailingPrefix)
	}
	if len(g.stabilizing(cp)) > 0 {
		return "stabilizing", 0, 0
	}
	if parseMRFacts(w.Description).allGreen() {
		return "all green", 0, 0
	}
	if l := g.openLanding(cp); l != nil {
		raw, _ := git.ParseLine(l.Description, "MR status:")
		return mrStatusWord[raw], 0, 0
	}
	return "", 0, 0
}

// openLanding is cp's first open, unpaused Landing, nil when it has none.
func (g graphData) openLanding(cp *bd.Bead) *bd.Bead {
	for _, j := range g.children(cp.ID) {
		l := &g.beads[j]
		if l.Kind == contract.KindLanding && l.Unclosed() && len(bd.PausedCauses(*l)) == 0 {
			return l
		}
	}
	return nil
}

// landRemote names the remote a waiting Checkpoint's Landing fetches from and pushes to: the
// remote of the container's own repo (a nested context's child repo, else the Workspace's); a var for tests.
var landRemote = func(cp bd.Bead) string { return contexts.RepoOf(cp).ForgeRemote() }

// stabilizing is why an open container's MR reads stabilizing (Spec D7): one line per cause,
// none when the crew owes it nothing. The causes are its unclosed, unpaused children other than
// Landings and MR Watches (an unpublished Draft or an event isn't one), a non-zero Close-outs
// due: or Close-outs failing: line, and an open Landing that is retrying. It reads the graph
// snapshot only, never the Watch's Forge lines.
func (g graphData) stabilizing(cp *bd.Bead) []string {
	if !cp.Unclosed() {
		return nil
	}
	var out []string
	for _, j := range g.children(cp.ID) {
		b := g.beads[j]
		switch {
		case b.Event, !b.Unclosed(), bd.IsDraft(b), len(bd.PausedCauses(b)) > 0,
			b.Kind == contract.KindLanding, b.Kind == contract.KindMRWatch:
		default:
			out = append(out, b.ID+" "+b.Title)
		}
	}
	for _, c := range []struct{ prefix, word string }{{contract.CloseOutsDuePrefix, "due"}, {contract.CloseOutsFailingPrefix, "failing"}} {
		raw, _ := git.ParseLine(cp.Description, strings.TrimSpace(c.prefix))
		n, _, _ := strings.Cut(raw, ":")
		if k, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && k > 0 {
			out = append(out, fmt.Sprintf("close-outs %s: %d", c.word, k))
		}
	}
	if l := g.openLanding(cp); l != nil {
		switch {
		case landNoAnswer(l):
			out = append(out, "Landing "+l.ID+" waiting: remote "+landRemote(*cp)+" not answering")
		case landRetrying(g.landEv[l.ID]):
			out = append(out, "Landing "+l.ID+" retrying")
		}
	}
	return out
}

// landingOf is the index of the Landing that landed Checkpoint cp: a child of it, looked up
// across the whole graph, closed landed: <sha>. -1 when cp is not a closed Checkpoint with one,
// so a Checkpoint closed nothing to land: or swept obsolete: never has it. It is the one
// "Checkpoint landed" test, windowless; landedRows adds its window.
func (g graphData) landingOf(cp *bd.Bead) int {
	if cp.Kind != contract.KindCheckpoint || cp.Unclosed() {
		return -1
	}
	for _, j := range g.children(cp.ID) {
		l := g.beads[j]
		if l.Kind == contract.KindLanding && l.Status == "closed" && strings.HasPrefix(l.CloseReason, "landed: ") {
			return j
		}
	}
	return -1
}

// landedRows is the closed Checkpoints whose own Landing closed landed: <sha> within 24h, newest
// first. members[0] is that Landing. Pivot-swept (obsolete:) Checkpoints and Chart Landings never match.
func (g graphData) landedRows() []eRow {
	var rows []eRow
	now := clock()
	for i, cp := range g.beads {
		if cp.Event {
			continue
		}
		if j := g.landingOf(&g.beads[i]); j >= 0 && now.Sub(g.beads[j].Closed) <= landedWindow {
			rows = append(rows, eRow{kind: eLanded, key: landedPrefix + cp.ID, b: &g.beads[i], cp: &g.beads[i], members: []*bd.Bead{&g.beads[j]}, depth: 2})
		}
	}
	slices.SortStableFunc(rows, func(a, b eRow) int { return b.members[0].Closed.Compare(a.members[0].Closed) })
	return rows
}

// execBadge is the Execute ●N: the waiting band's length. Folds don't matter.
func (g graphData) execBadge() int {
	wait, _, _, _ := g.actionBands()
	return len(wait)
}

// ecollapsed: every container below Actionable starts folded (Initiative heads,
// Checkpoints, '▸ N closed'); the Actionable section is open.
func ecollapsed(flip map[string]bool, r eRow) bool {
	return flip[r.key] != (r.kind == eSum || r.kind == eCP || r.kind == eSec && !isSectionKey(r.key))
}

// initiativeOf is the id of the Initiative b belongs to: its own (Parent is an
// Initiative), else the one of cp, the Checkpoint an Errand or Pivot waits on or gates
// (nil for none); "" for no Initiative.
func (g graphData) initiativeOf(b, cp *bd.Bead) string {
	own := func(b *bd.Bead) string {
		if i := g.beadIndex(b.Parent); i >= 0 && g.beads[i].Kind == contract.KindInitiative {
			return b.Parent
		}
		return ""
	}
	if id := own(b); id != "" || cp == nil {
		return id
	}
	return own(cp)
}

// execList is the ordered row list for a snapshot and the session-only fold set.
func (g graphData) execList(flip map[string]bool) []eRow {
	act := g.actionable()
	h := eRow{kind: eSec, key: actKey, title: fmt.Sprintf("Actionable (%d)", len(act))}
	rows := []eRow{h}
	if !ecollapsed(flip, h) {
		if len(act) == 0 {
			rows = append(rows, eRow{kind: ePlace, key: actKey + "/none", depth: 1})
		}
		rows = append(rows, act...)
	}

	live := g.liveRows(act)
	lh := eRow{kind: eSec, key: liveKey, title: fmt.Sprintf("Live (%d)", len(live))}
	rows = append(rows, lh)
	if !ecollapsed(flip, lh) {
		if len(live) == 0 {
			rows = append(rows, eRow{kind: ePlace, key: liveNone, depth: 1})
		}
		rows = append(rows, live...)
	}

	if mrRows, shown := g.mrRows(contract.KindCheckpoint); shown {
		mh := eRow{kind: eSec, key: mrsKey, title: fmt.Sprintf("Merge Requests (%d)", len(mrRows))}
		rows = append(rows, mh)
		if !ecollapsed(flip, mh) {
			switch {
			case g.landErr != nil:
				rows = append(rows, eRow{kind: ePlace, key: mrsNone, title: g.landErr.Error(), depth: 1})
			case len(mrRows) == 0:
				rows = append(rows, eRow{kind: ePlace, key: mrsNone, depth: 1})
			}
			rows = append(rows, mrRows...)
		}
	}

	spRows := g.specsRows()
	sh := eRow{kind: eSec, key: specsKey, title: fmt.Sprintf("Specs (%d)", len(spRows))}
	rows = append(rows, sh)
	if !ecollapsed(flip, sh) {
		if len(spRows) == 0 {
			rows = append(rows, eRow{kind: ePlace, key: specsNone, depth: 1})
		}
		rows = append(rows, spRows...)
	}

	cpRows := g.cpsRows()
	ch := eRow{kind: eSec, key: cpsKey, title: fmt.Sprintf("Checkpoints (%d)", len(cpRows))}
	rows = append(rows, ch)
	if !ecollapsed(flip, ch) {
		if len(cpRows) == 0 {
			rows = append(rows, eRow{kind: ePlace, key: cpsNone, depth: 1})
		}
		rows = append(rows, cpRows...)
		if landed := g.landedRows(); len(landed) > 0 { // ponytail: no empty-landed placeholder
			lh := eRow{kind: eSec, key: landedKey, title: fmt.Sprintf("Landed in last 24h (%d)", len(landed)), depth: 1}
			rows = append(rows, lh)
			if !ecollapsed(flip, lh) {
				rows = append(rows, landed...)
			}
		}
	}

	inits := map[string]*bd.Bead{}
	for i, b := range g.beads {
		if b.Kind == contract.KindInitiative {
			inits[b.ID] = &g.beads[i]
		}
	}
	initOf := func(b *bd.Bead) string { return g.initiativeOf(b, nil) }
	cps, specs := execListed(g.beads)
	members := map[string][]*bd.Bead{}
	for _, b := range append(slices.Clone(cps), specs...) {
		members[initOf(b)] = append(members[initOf(b)], b)
	}
	// Errands and Pivots are never under a Checkpoint: they sit in their own Initiative,
	// else the one of the Checkpoint they wait on.
	sides, seen := map[string][]eRow{}, map[string]bool{}
	for _, cp := range cps {
		w, rel := g.waiters(cp)
		for i, x := range w {
			if seen[x.ID] {
				continue
			}
			seen[x.ID] = true
			p := g.initiativeOf(x, cp)
			sides[p] = append(sides[p], eRow{kind: eSide, key: "side:" + x.ID, b: x, cp: cp, rel: rel[i], depth: 1})
		}
	}
	for _, r := range g.remnants() { // keyed on the closed landed Checkpoint, which is in no cps
		if !seen[r.b.ID] {
			seen[r.b.ID] = true
			p := g.initiativeOf(r.b, r.landed)
			sides[p] = append(sides[p], eRow{kind: eSide, key: "side:" + r.b.ID, b: r.b, cp: r.landed, rel: remnantRel, depth: 1})
		}
	}
	for i, b := range g.beads { // every other live Errand: no cp, no hint
		if b.Kind == contract.KindErrand && execLive(b) && !seen[b.ID] {
			seen[b.ID] = true
			p := g.initiativeOf(&g.beads[i], nil)
			sides[p] = append(sides[p], eRow{kind: eSide, key: "side:" + b.ID, b: &g.beads[i], depth: 1})
		}
	}
	for id := range sides {
		if _, ok := members[id]; !ok {
			members[id] = nil
		}
	}
	var ids []string
	for id := range members {
		if id != "" {
			ids = append(ids, id)
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int { return g.rowCmp(*inits[a], *inits[b]) })

	// group emits the rows of the Initiative group (or No Initiative section) id at
	// depth d: its Checkpoints, Specs, then Errands and Pivots.
	group := func(id string, d int) (out []eRow) {
		ms := members[id]
		slices.SortStableFunc(ms, func(a, b *bd.Bead) int { // Checkpoints first, then Specs
			if (a.Kind == contract.KindCheckpoint) != (b.Kind == contract.KindCheckpoint) {
				return boolInt(b.Kind == contract.KindCheckpoint) - boolInt(a.Kind == contract.KindCheckpoint)
			}
			return g.rowCmp(*a, *b)
		})
		for _, b := range ms {
			if b.Kind == contract.KindSpec {
				out = append(out, eRow{kind: eSpec, key: b.ID, b: b, depth: d})
				continue
			}
			cr := eRow{kind: eCP, key: b.ID, b: b, cp: b, depth: d}
			out = append(out, cr)
			if ecollapsed(flip, cr) {
				continue
			}
			open, closed := g.cpKids(b)
			for _, m := range open {
				out = append(out, eRow{kind: eMem, key: m.ID, b: m, cp: b, rel: "member", depth: d + 1})
			}
			if len(closed) == 0 {
				continue
			}
			s := eRow{kind: eSum, key: b.ID + "/closed", cp: b, members: closed, depth: d + 1}
			out = append(out, s)
			if !ecollapsed(flip, s) {
				for _, m := range closed {
					out = append(out, eRow{kind: eClosed, key: m.ID, b: m, cp: b, rel: "member", depth: d + 2})
				}
			}
		}
		ss := slices.Clone(sides[id])
		slices.SortStableFunc(ss, func(a, b eRow) int { return g.rowCmp(*a.b, *b.b) })
		for _, s := range ss {
			s.depth = d
			out = append(out, s)
		}
		return out
	}

	th := eRow{kind: eSec, key: treeKey, title: fmt.Sprintf("Initiatives (%d)", len(ids))}
	rows = append(rows, th)
	if !ecollapsed(flip, th) {
		if len(ids) == 0 {
			rows = append(rows, eRow{kind: ePlace, key: treeKey + "/none", title: "no Initiatives", depth: 1})
		}
		for _, id := range ids {
			h := eRow{kind: eSec, key: "i:" + id, title: inits[id].Title, init: inits[id], depth: 1}
			rows = append(rows, h)
			if !ecollapsed(flip, h) {
				rows = append(rows, group(id, 2)...)
			}
		}
	}

	nh := eRow{kind: eSec, key: "i:", title: fmt.Sprintf("%s (%d)", noInitiative, len(members[""])+len(sides[""]))}
	rows = append(rows, nh)
	if !ecollapsed(flip, nh) {
		if body := group("", 1); len(body) > 0 {
			rows = append(rows, body...)
		} else {
			rows = append(rows, eRow{kind: ePlace, key: nh.key + "/none", title: "no freestanding beads", depth: 1})
		}
	}
	return rows
}

// hidden are the beads a folded row hides: those under it in the fully expanded list.
func (t execTab) hidden(full []eRow, r eRow) []bd.Bead {
	i := slices.IndexFunc(full, func(f eRow) bool { return f.key == r.key })
	return below(full, i, func(f eRow) int { return f.depth }, func(f eRow) *bd.Bead { return f.b })
}

// expanded is the flip set that opens every row.
func (t execTab) expanded() map[string]bool {
	return expandAll(t.g.execList, func(f map[string]bool, r eRow) bool {
		return (r.kind == eSec || r.kind == eCP || r.kind == eSum) && ecollapsed(f, r)
	}, func(r eRow) string { return r.key })
}

// execTab's state: the folds and the selected row's key, which follows
// its bead across refreshes. g is handed over by tabAt before every key and frame.
type execTab struct {
	g    graphData
	flip map[string]bool
	peek map[string]bool // keys a Recents jump flipped, with their pre-jump value: never saved
	path string          // the fold file ("" when the common dir is unresolved)
	sel  string
	open bool // d: the detail pane is open
	off  int  // the detail viewport's scroll offset
	lv   listView
	w, h int
}

// newExec is an Execute tab with the folds the human saved on this machine.
func newExec() component {
	path := foldsPath(foldsFile)
	flip := loadFolds(path, "execute")
	if flip == nil {
		flip = map[string]bool{}
	}
	return execTab{path: path, flip: flip}
}

// save writes the folds minus a closed or missing bead's; the Actionable key is never pruned. The fold still
// applies this session.
func (t execTab) save() error {
	return saveFolds(t.path, "execute", pruneFolds(unpeeked(t.flip, t.peek), t.g.beads, actKey, liveKey, mrsKey, specsKey, cpsKey, landedKey, treeKey))
}

func (t execTab) rows() []eRow { return t.g.execList(t.flip) }

// selIndex is the selected row's index. A bead that moved between Actionable and Live stays
// selected in its new section. A Live row that left the list falls back to its tree twin, else
// its group header, as does a paused-band row that was unpaused; any other (an Actionable row that left both sections or whose Live section
// is folded included) falls back to the first.
func (t execTab) selIndex(rows []eRow) int {
	at := func(key string) int { return slices.IndexFunc(rows, func(r eRow) bool { return r.key == key }) }
	if i := at(t.sel); i >= 0 {
		return i
	}
	if o := otherSection(t.sel); o != "" { // moved between Actionable and Live
		if i := at(o); i >= 0 {
			return i
		}
	}
	// left Live or Checkpoints: the tree twin, else its Initiative's header
	id, ok := strings.CutPrefix(t.sel, livePrefix)
	if !ok {
		id, ok = strings.CutPrefix(t.sel, cpsPrefix)
	}
	if !ok {
		id, ok = strings.CutPrefix(t.sel, specsPrefix)
	}
	if !ok { // a paused-band row unpaused out of Actionable, not into a folded Live
		if id, ok = strings.CutPrefix(t.sel, "act:"); ok {
			ok = !t.g.isLive(t.g.beadByID(id))
		}
	}
	if ok {
		for _, k := range []string{specsPrefix + id, id, "side:" + id} { // a Spec's twin is its Specs-section row
			if i := at(k); i >= 0 {
				return i
			}
		}
		if j := t.g.beadIndex(id); j >= 0 {
			b := &t.g.beads[j]
			var cp *bd.Bead
			if p := t.g.beadIndex(b.Parent); p >= 0 && t.g.beads[p].Kind == contract.KindCheckpoint {
				cp = &t.g.beads[p]
			}
			if i := at("i:" + t.g.initiativeOf(b, cp)); i >= 0 {
				return i
			}
		}
	}
	if t.flip[treeKey] { // a tree row folded away: the Initiatives header
		return max(at(treeKey), 0)
	}
	return 0
}

// drawerBead is the bead the detail shows: the row's, else its Initiative on a head row.
// The nil kinds must match the rows rowText renders without the shared bead body.
func (t execTab) drawerBead() *bd.Bead {
	r, _ := t.selRow()
	if r.kind == eSec {
		return r.init
	}
	if r.kind == ePlace || r.kind == eSum {
		return nil
	}
	return r.b
}

func (t execTab) selRow() (eRow, bool) {
	rows := t.rows()
	if len(rows) == 0 {
		return eRow{}, false
	}
	return rows[t.selIndex(rows)], true
}

// selected is the cursor's bead, nil on a header, placeholder or '▸ N closed' row.
func (t execTab) selected() *bd.Bead {
	r, _ := t.selRow()
	return r.b
}

func (t execTab) count() int { return t.g.execBadge() }
func (t execTab) actN() int  { return len(t.g.actionable()) }
func (t execTab) liveN() int { return len(t.g.liveRows(t.g.actionable())) }

// enterWhy is why enter does nothing on r (graphData.rowEnterWhy).
func (t execTab) enterWhy(r eRow) string {
	if r.kind == eLanded {
		return landedRefuse
	}
	return t.g.rowEnterWhy(r.b, r.leaf())
}

// bindings are ADR 0170 §7's hints for the selected row: enter only where it acts,
// then the shared x and +/- on bead rows.
func (t execTab) bindings() []key.Binding {
	r, ok := t.selRow()
	if !ok {
		return nil
	}
	var bs []key.Binding
	if r.b != nil && t.enterWhy(r) == "" {
		if v := t.g.enterVerb(r.b); v != "" {
			bs = append(bs, verbKey("enter", v))
			if t.g.rowBgShown(r.b, r.leaf()) {
				bs = append(bs, keyBg)
			}
		}
	}
	if r.kind == eSec || r.kind == eSum || r.kind == eCP {
		bs = append(bs, keyFold)
	}
	if t.open {
		bs = append(bs, keyShut, keyScroll)
	} else {
		bs = append(bs, keyDetail)
	}
	b := r.verbBead()
	if b == nil {
		return append(bs, keySection)
	}
	hinted, _ := beadVerbBindings(t.g, b, r.role())
	if r.kind == eSec { // an Initiative header has no transcript of its own
		return append(append(bs, hinted...), keySection)
	}
	return append(spliceVerbs(bs, hinted), keySection)
}

// verbBead is the bead the bead verbs act on: the row's, else the Initiative a header names.
func (r eRow) verbBead() *bd.Bead {
	if r.kind == eSec {
		return r.init
	}
	return r.b
}

// role is how much of the verb set the row hints (ADR 0360): an MR row keeps w, a landed or
// closed row keeps c, the rest hint what their bead's state offers.
func (r eRow) role() rowRole {
	switch r.kind {
	case eMR:
		return roleMR
	case eLanded, eClosed:
		return roleClosed
	}
	return roleFull
}

// extra is moving, then the keys the row handles but does not hint: shown in ? alone.
func (t execTab) extra() []key.Binding {
	out := []key.Binding{keyMove}
	r, ok := t.selRow()
	if !ok {
		return out
	}
	shown := map[string]bool{}
	for _, b := range t.bindings() {
		shown[b.Keys()[0]] = true
	}
	for _, b := range []key.Binding{keyLaunch, keyBg} {
		if !shown[b.Keys()[0]] {
			out = append(out, b)
		}
	}
	_, verbs := beadVerbBindings(t.g, r.verbBead(), r.role())
	return append(out, verbs...)
}

// execKey routes the Execute tab's action keys through the shared paths, as defogKey
// does; ok is false for any key the tab doesn't own (space, j/k and d stay with update).
func (m Model) execKey(k tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	r, ok := m.tabAt(m.tab).(execTab).selRow()
	if !ok {
		return m, nil, false
	}
	if key.Matches(k, keyFold) && (r.kind == eSec || r.kind == eSum || r.kind == eCP) {
		next, cmd := m.tabKey(k)
		nm := next.(Model)
		if err := nm.tabAt(nm.tab).(execTab).save(); err != nil {
			nm.setStatus("folds won't survive a restart: " + err.Error())
		}
		return nm, cmd, true
	}
	if r.kind == eLanded && (key.Matches(k, keyLaunch) || key.Matches(k, keyBg)) {
		m.setStatus(landedRefuse)
		return m, nil, true
	}
	return m.queueRowKey(k, r.b, r.leaf())
}

func (t execTab) update(k tea.KeyMsg) (component, tea.Cmd) {
	rows := t.rows()
	if len(rows) == 0 {
		return t, nil
	}
	switch r := rows[t.selIndex(rows)]; {
	case key.Matches(k, keyMove):
		d := 1
		if s := k.String(); s == "k" || s == "up" {
			d = -1
		}
		t.sel, t.off = rows[stepTo(rows, t.selIndex(rows), d, eRow.selectable)].key, 0 // the detail follows: back to the top
	case key.Matches(k, keySection):
		d := 1
		if s := k.String(); s == "K" || s == "ctrl+up" {
			d = -1
		}
		t.sel, t.off = rows[jumpTo(rows, t.selIndex(rows), d, eRow.isSection)].key, 0
	case key.Matches(k, keyFold) && (r.kind == eSec || r.kind == eSum || r.kind == eCP):
		t.flip = maps.Clone(t.flip)
		if t.flip[r.key] = !t.flip[r.key]; !t.flip[r.key] {
			delete(t.flip, r.key) // back at the default
		}
		t.peek = unpeek(t.peek, r.key)
	case t.open && key.Matches(k, keyShut):
		t.open = false
	case !t.open && key.Matches(k, keyDetail):
		t.open = true
	case t.open && key.Matches(k, keyScroll):
		vp := t.detailVP()
		switch k.String() {
		case "pgup":
			vp.PageUp()
		case "pgdown":
			vp.PageDown()
		case "ctrl+u":
			vp.HalfPageUp()
		default:
			vp.HalfPageDown()
		}
		t.off = vp.YOffset
	}
	return t, nil
}

// relText is the context hint after an Errand, Pivot or Actionable row's title and id.
func relText(rel string) string {
	switch rel {
	case "gates":
		return "gates →"
	case "before land":
		return "holds land of →"
	case "after land":
		return "waits on land of →"
	case remnantRel:
		return "stranded from →"
	}
	return "in →"
}

// line is a row's left part and its right-edge suffix.
func (t execTab) line(r eRow, tagW int, blockers map[string]bool, trail string) (string, string) {
	left, right := t.body(r, tagW, blockers[r.id()], trail)
	return blockerGutter(blockers, r.id(), nil) + left, right
}

// body is line after its gutter; hot is whether the row's bead blocks the selection.
func (t execTab) body(r eRow, tagW int, hot bool, trail string) (string, string) {
	g := t.g
	g.actRow = strings.HasPrefix(r.key, "act:")
	ind := strings.Repeat("  ", r.depth)
	const blank = "  " // the caret slot of a row that can't fold
	fold := "▾ "
	if ecollapsed(t.flip, r) {
		fold = "▸ "
	}
	switch r.kind {
	case eSec:
		switch r.key {
		case actKey:
			return ind + dimSt.Render(fold) + selMarker.Render(r.title), ""
		case liveKey: // the count in the live ●'s green
			return ind + dimSt.Render(fold) + liveTitle(r.title), ""
		case mrsKey, specsKey, cpsKey, treeKey:
			return ind + dimSt.Render(fold) + sectionSt.Render(r.title), ""
		case noInitKey: // the count, and the folded trailer
			return ind + dimSt.Render(fold) + sectionSt.Render(r.title) + trail, ""
		}
		if r.init == nil {
			return ind + dimSt.Render(fold) + dimSt.Render(r.title) + trail, ""
		}
		return ind + dimSt.Render(fold) + g.sbrn(r.init, dimSt.Render(r.title), true, 0) + trail, ""
	case ePlace:
		if r.title != "" {
			return ind + blank + dimSt.Render(r.title), ""
		}
		if r.key == liveNone {
			return ind + blank + dimSt.Render(liveEmpty), ""
		}
		if r.key == mrsNone {
			return ind + blank + dimSt.Render(mrsEmpty), ""
		}
		if r.key == specsNone {
			return ind + blank + dimSt.Render(specsEmpty), ""
		}
		if r.key == cpsNone {
			return ind + blank + dimSt.Render(cpsEmpty), ""
		}
		return ind + blank + dimSt.Render("nothing waits on you"), ""
	case eSum:
		return ind + dimSt.Render(fmt.Sprintf("%s%d closed", fold, len(r.members))), ""
	}
	suffix := strings.TrimLeft(g.rowSuffix(r.b), " ")
	if r.kind == eCP || r.kind == eLive && r.b.Kind == contract.KindCheckpoint {
		if r.kind == eLive { // the Live twin has nothing to fold
			fold = blank
		}
		return ind + fold + g.sbrn(r.b, containerTitle(r.b, hot, r.b.Title), true, 0) + trail, suffix
	}
	var s string
	if r.kind == eMR { // a Watch row: its MR, the container it waits on, the MR's state; the Watch's own title is no news
		s = ind + blank + g.sbrnLeaf(r.b, g.mrLine(r.b, r.cp), tagW, false)
		return s, suffix
	}
	if r.kind == eCPS { // a container row, as its tree row: no AFK mute on the title or badge
		s = ind + blank + g.sbrn(r.b, containerTitle(r.b, hot, r.b.Title), true, tagW)
		s += sep() + dimSt.Render(g.rollup(r.b).label()) // the Rollup word and its qualifiers: a status hint, not an action
	} else {
		s = ind + blank + g.sbrnLeaf(r.b, leafTitle(r.b, hot), tagW, hot)
	}
	if r.cpAct() { // a paused Checkpoint: the Rollup word, as on its Checkpoints row
		s += sep() + dimSt.Render(g.rollup(r.b).label())
	} else if (r.kind == eAct || r.kind == eSide || r.kind == eLive) && r.cp != nil && r.cp != r.b {
		s += sep() + dimSt.Render(relText(r.rel)+" "+r.cp.Title)
	}
	if r.b.Kind == contract.KindRemnant && r.kind != eClosed {
		if r.kind == eSide {
			if h := g.heldHint(r.b); h != "" {
				s += sep() + dimSt.Render(h)
			}
		}
		if w := g.respinWaitText(r.b); w != "" {
			s += sep() + warnSt.Faint(true).Render(w)
		}
		suffix = dimSt.Render(g.strandSummary(r.b)) + suffix
	}
	if r.kind == eAct && r.b.HasLabel(registry.AutoApproveFailedLabel) {
		s += sep() + warnSt.Render(autoApproveFailedWord)
	}
	if r.kind == eAct {
		if q := approvalQualifier(r.b, rowQualifierMax); q != "" {
			s += sep() + q
		}
	}
	if r.kind == eLanded {
		s += sep() + dimSt.Render("landed "+sha8(strings.TrimPrefix(r.members[0].CloseReason, "landed: "))+" · "+HumanAge(r.members[0].Closed))
	}
	return s, suffix
}

// gapped is the Execute rows as drawRows takes them: each line's row number as text ("" for a
// gap), its bead id for the blocker footer, and the selected row's line. View and hit share it.
func (t execTab) gapped(rows []eRow, sel int) (lines, ids []string, at int) {
	lines, at = make([]string, len(rows)), sel
	ids = make([]string, len(rows))
	liveAt, mrsAt, specsAt, cpsAt, treeAt, noInitAt := 0, 0, 0, 0, 0, 0 // the section headers that get a blank line above
	for i, r := range rows {
		ids[i], lines[i] = r.id(), strconv.Itoa(i)
		switch r.key {
		case liveKey:
			liveAt = i
		case mrsKey:
			mrsAt = i
		case specsKey:
			specsAt = i
		case cpsKey:
			cpsAt = i
		case treeKey:
			treeAt = i
		case noInitKey:
			noInitAt = i
		}
	}
	lines, ids, at = gapAt(lines, ids, at, noInitAt) // a blank line above each section header after Actionable
	lines, ids, at = gapAt(lines, ids, at, treeAt)
	lines, ids, at = gapAt(lines, ids, at, cpsAt)
	lines, ids, at = gapAt(lines, ids, at, specsAt)
	lines, ids, at = gapAt(lines, ids, at, mrsAt)
	lines, ids, at = gapAt(lines, ids, at, liveAt)
	return lines, ids, at
}

func (t execTab) view(w, h int) string {
	rows := t.rows()
	tagW := 0 // bead rows share one kind-badge column
	for _, r := range rows {
		if r.b != nil && r.kind != eCP && !(r.kind == eLive && r.b.Kind == contract.KindCheckpoint) {
			tagW = max(tagW, kindTagW(r.b))
		}
	}
	sel := t.selIndex(rows)
	b := t.selected()
	blockers := t.g.blockerSet(b)
	full := t.g.execList(t.expanded())
	row := func(i int) (string, string) {
		r, trail := rows[i], ""
		if (r.kind == eCP || r.kind == eSec && (r.key == noInitKey || !isSectionKey(r.key))) && ecollapsed(t.flip, r) {
			trail = t.g.trailer(t.hidden(full, r), false, false)
		}
		return t.line(r, tagW, blockers, trail)
	}
	shade := shadeSet(t.g.beadByID, rows, sel, full, eRow.shadeIn)
	lines, ids, at := t.gapped(rows, sel)
	var footer func(off, lh int) []string
	if b != nil {
		footer = blockerFooter(t.g, t.g.openBlockers(b), ids, w)
	}
	return drawRows(lines, row, shade, at, sel, t.open, w, h, t.detailVP(), footer, t.lv.offsets(t.geom(rows, w, h).keys))
}

func (t execTab) drawerOpen() bool { return t.open }

// geom is what View and the pointer share about a w by h body over rows.
func (t execTab) geom(rows []eRow, w, h int) listGeom {
	sel := t.selIndex(rows)
	lines, ids, at := t.gapped(rows, sel)
	var footer, links func(off, lh int) []string
	if b := t.selected(); b != nil {
		bl := t.g.openBlockers(b)
		footer, links = blockerFooter(t.g, bl, ids, w), blockerLinks(bl, ids)
	}
	return queueGeom(lines, at, t.open, h, footer, links, func(i int) string { return rows[i].key }, func(i int) (string, bool, bool) {
		return rows[i].key, rows[i].b != nil, rows[i].selectable()
	})
}

// hit is the pointer's view of body line y of a w by h body (pointable).
func (t execTab) hit(w, h, y int) hitTarget { return t.geom(t.rows(), w, h).hit(t.lv, y) }

// selectKey selects the row key as j/k would.
func (t execTab) selectKey(key string) component { t.sel, t.off = key, 0; return t }

func (t execTab) wheel(w, h, y, delta int) component {
	g := t.geom(t.rows(), w, h)
	if g.hit(t.lv, y).kind == hitDrawer {
		t.off = wheelDrawer(t.detailVP(), delta)
		return t
	}
	t.lv = g.wheeled(t.lv, delta)
	return t
}

func (t execTab) snap(w, h int) component {
	t.lv = t.geom(t.rows(), w, h).snapped(t.lv)
	return t
}

func (t execTab) unscroll() component { t.lv = listView{}; return t }

// stabilizingField is the d field value naming each cause one per line (continuation lines
// aligned under the first), "" when the container's MR is not stabilizing.
func (g graphData) stabilizingField(cp *bd.Bead) string {
	return strings.Join(g.stabilizing(cp), "\n"+strings.Repeat(" ", 12))
}
