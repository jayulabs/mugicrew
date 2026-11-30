package tui

// The Defog tab (Spec mc-lu2x.10): every published Chart still in defog under its
// Initiative, each with the child beads that clear its fog, and a ●N badge of the
// HITL work only the human can unblock. A thin client over the shell's snapshot
// (graphData): no loader, no subprocess in view or update.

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
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

// Row kinds.
const (
	dHead  = iota // an Initiative group (or No Initiative)
	dChart        // a Chart in defog
	dLeaf         // an open HITL leaf
	dSum          // '▸ N closed'
	dChild        // an open AFK bead, or a closed child inside an expanded '▸ N closed'
	dSec          // the 'Actionable' header
	dPlace        // the empty-Actionable placeholder
	dAct          // an Actionable HITL leaf, the twin of its dLeaf row
	dLive         // a Live effort in the Live section, the twin of its tree row
	dCW           // an open Chart in the Charts section: status only
	dFin          // a Chart closed within 24h in 'Finished in last 24h': status only
	dACW          // an own-paused open Chart in Actionable's paused band, the twin of its dCW and dChart rows
	dACA          // an own-paused open AFK Chart child in Actionable's paused band, the twin of its dChild row
	dMR           // an open MR Watch of a Chart in the Merge Requests section: b the Watch, chart its Chart
)

const (
	chartsKey    = "s:charts"          // the Charts section between Live and Initiatives: unfolded by default, never pruned
	chartsPrefix = "charts:"           // a Charts row's key is chartsPrefix + the Chart's id
	chartsNone   = chartsKey + "/none" // the empty Charts section's placeholder
	chartsEmpty  = "no open Charts"
	finKey       = chartsKey + "/finished" // the nested 'Finished in last 24h' header: folded by default
	finPrefix    = "fin:"                  // a Finished row's key is finPrefix + the Chart's id
	finWindow    = 24 * time.Hour
	finRefuse    = "finished — nothing to launch"
	mrsDetailD   = "Every open Chart Merge Request, under the gitlab land strategy. d shows its link."
	chartsDetail = "Every open Chart with its status word: where it is on its way to a Spec. Status only."
)

// dRow is one list line. key is the fold and selection key: "i:<initID>", the bead
// id, or "<chartID>/closed".
type dRow struct {
	kind     int
	key      string
	title    string   // a header's title
	init     *bd.Bead // a header's Initiative; nil for No Initiative
	b, chart *bd.Bead
	members  []*bd.Bead // '▸ N closed'
	afk      bool       // a dChild that is an open AFK bead: launchable via run (its title is muted)
	depth    int        // nesting: a top-level section header is 0; line() indents 2·depth columns
	n        int        // the No Initiative header's Chart count
}

// noInit is the No Initiative section header, a dHead without an Initiative.
func (r dRow) noInit() bool { return r.kind == dHead && r.init == nil }

// selectable is whether the cursor may rest on the row: not on a placeholder.
func (r dRow) selectable() bool { return r.kind != dPlace }

// foldable is whether space folds the row: headers, Charts and '▸ N closed'.
func (r dRow) foldable() bool {
	return r.kind == dHead || r.kind == dChart || r.kind == dSum || r.kind == dSec
}

// shadeIn reduces the row for the ancestor shade: a bead row stands for its bead, an
// Initiative header for its Initiative.
func (r dRow) shadeIn() shadeIn {
	switch r.kind {
	case dHead:
		s := shadeIn{grp: r.key, head: true}
		if r.init != nil {
			s.id = r.init.ID
		}
		return s
	case dAct, dACW, dACA:
		return shadeIn{id: r.b.ID, act: true}
	case dLive:
		return shadeIn{id: r.b.ID, act: true, live: true}
	case dChart, dLeaf, dChild, dCW, dFin, dMR:
		return shadeIn{id: r.b.ID}
	}
	return shadeIn{}
}

// bk is the row's blocker key: its bead id (an Actionable, Live or Charts row's key is
// "act:<id>", "live:<id>", "charts:<id>" or "fin:<id>"), else its key.
func (r dRow) bk() string {
	if r.kind == dAct || r.kind == dACW || r.kind == dACA || r.kind == dLive || r.kind == dCW || r.kind == dFin || r.kind == dMR {
		return r.b.ID
	}
	return r.key
}

// leaf is whether enter routes the row as an open HITL leaf.
func (r dRow) leaf() bool {
	if r.b != nil && bd.AwaitingUndraft(*r.b) { // a waiting fallback Approval's next step is the un-draft, not a session
		return false
	}
	return r.kind == dLeaf || r.kind == dAct || r.kind == dLive && isHITL(r.b) && !r.b.Container
}

// collapsed: every container below Actionable starts folded; space flips.
func collapsed(flip map[string]bool, r dRow) bool {
	return flip[r.key] != (r.kind == dHead || r.kind == dChart || r.kind == dSum || r.key == finKey)
}

// lstate is a HITL leaf's state; the one answer row marks, enter, hints and the
// badge share.
type lstate int

const (
	sReady lstate = iota
	sBlocked
	sPaused
	sLaunching
	sLive
	sTurn
	sAsk
	sDone
	sExited
	sGone    // an in_progress HITL bead whose session is gone: see gone
	sUndraft // an Approval waiting on the human's un-draft of its GitLab Draft MR
)

// gone is whether b's session is gone: an in_progress HITL leaf or Initiative head with
// no session, not launching or held after a launch, claimed by this device's actor or by
// nobody, and not a restsClaimed kind (ADR 0439 §1). The one rule for it; every tab reads
// it through leafState or directly (an Initiative's cut session).
func (g graphData) gone(b *bd.Bead) bool { return goneBy(b, g.sessions, g.isHeld) }

// goneBy is gone over an explicit session map and held-launch test, for callers that
// carry those apart from a graphData (Ideate's listing).
func goneBy(b *bd.Bead, sessions map[string]session.Info, held func(string) bool) bool {
	return b.Status == "in_progress" && isHITL(b) && (!b.Container || b.Kind == contract.KindInitiative) &&
		!sessions[b.ID].Has() && !(held != nil && held(b.ID)) &&
		!bd.ClaimedElsewhere(b.Assignee) && !restsClaimed(b.Kind)
}

// leafState: launching > done > ask > turn > live > held launch > awaiting un-draft > exited / gone > blocked > paused
// (own or inherited) > ready.
func (g graphData) leafState(b *bd.Bead) lstate {
	s := g.sessions[b.ID]
	up := s.State == session.Alive
	w := humanWait(s, false) // done is tested first
	switch {
	case g.launching[b.ID]:
		return sLaunching
	case g.done(b):
		return sDone
	case w == session.WaitAsk:
		return sAsk
	case w == session.WaitTurn:
		return sTurn
	case up:
		return sLive
	case !g.launched[b.ID].IsZero(): // held after a successful launch, not yet seen alive: never ready
		return sLaunching
	case bd.AwaitingUndraft(*b): // before exited: a gitlab fallback Approval's exited session doesn't hide the wait
		return sUndraft
	case s.State == session.Exited:
		return sExited
	case g.gone(b): // dead wins over blocked and paused
		return sGone
	case g.blocked(b):
		return sBlocked
	case bd.Paused(*b) || g.inheritedPause(b) != "":
		return sPaused
	}
	return sReady
}

// defogCharts are the listed Charts: open or in_progress (tested explicitly, since
// Bead.Open() counts a deferred Draft) and either not chart:defogged, or stamped
// with an open child: its land phase and review grillings are Defog's work.
func defogCharts(beads []bd.Bead) (cs []*bd.Bead) {
	for i, b := range beads {
		if b.Kind != contract.KindChart || (b.Status != "open" && b.Status != "in_progress") {
			continue
		}
		if b.HasLabel("chart:defogged") {
			if hitl, afk, _ := (graphData{beads: beads}).chartKids(&beads[i]); len(hitl) == 0 && len(afk) == 0 {
				continue
			}
		}
		cs = append(cs, &beads[i])
	}
	return
}

// chartKids splits a Chart's own children into open HITL leaves (Survey first),
// open AFK beads and closed ones, each in beadCmp order. Drafts and events are out.
func (g graphData) chartKids(c *bd.Bead) (hitl, afk, closed []*bd.Bead) {
	beads := g.beads
	for i, b := range beads {
		if b.Parent != c.ID || b.Event || b.Status == "deferred" {
			continue
		}
		switch {
		case b.Status == "closed":
			closed = append(closed, &beads[i])
		case isHITL(&b) && !b.Container:
			hitl = append(hitl, &beads[i])
		default:
			afk = append(afk, &beads[i])
		}
	}
	byCmp := func(a, b *bd.Bead) int { return g.rowCmp(*a, *b) }
	slices.SortStableFunc(hitl, func(a, b *bd.Bead) int {
		if (a.Kind == contract.KindSurvey) != (b.Kind == contract.KindSurvey) {
			return boolInt(b.Kind == contract.KindSurvey) - boolInt(a.Kind == contract.KindSurvey)
		}
		return byCmp(a, b)
	})
	slices.SortStableFunc(afk, byCmp)
	slices.SortStableFunc(closed, byCmp)
	return
}

// defogList is the ordered row list for a snapshot and the session-only fold set.
func (g graphData) defogList(flip map[string]bool) []dRow {
	rows := append(g.defogActionable(flip), g.defogLive(flip)...)
	rows = append(rows, g.defogMRSection(flip)...)
	rows = append(rows, g.defogChartsSection(flip)...)
	groups, nGroups, loose, nLoose := defogTree(g.beads, flip)
	rows = append(rows, defogSection(dRow{kind: dSec, key: treeKey, title: fmt.Sprintf("Initiatives (%d)", nGroups)}, flip, groups, nGroups, "no Initiatives")...)
	return append(rows, defogSection(dRow{kind: dHead, key: "i:", title: noInitiative, n: nLoose}, flip, loose, nLoose, "no freestanding beads")...)
}

// defogSection is top-level header h, then body unless folded, or the placeholder when
// n is 0.
func defogSection(h dRow, flip map[string]bool, body []dRow, n int, place string) []dRow {
	rows := []dRow{h}
	switch {
	case collapsed(flip, h):
	case n == 0:
		rows = append(rows, dRow{kind: dPlace, key: h.key + "/none", title: place, depth: 1})
	default:
		rows = append(rows, body...)
	}
	return rows
}

// ownPausedReady is whether a bead (container or leaf) carries its own pause and is otherwise
// ready: open, unblocked, not running, not exited. An inherited-only pause stays out (Spec mc-qgtw FR 8-11).
func (g graphData) ownPausedReady(b *bd.Bead) bool {
	return b.Status == "open" && bd.Paused(*b) && !g.blocked(b) && !g.running(b) && g.sessions[b.ID].State != session.Exited
}

// defogAct is the human's queue: the HITL leaves and un-draft-waiting Approvals under listed Charts, banded; own-paused ready AFK children and Charts join the paused band.
func (g graphData) defogAct() []dRow {
	wait, dead, front, paused := g.defogBands()
	return slices.Concat(wait, dead, front, paused)
}

// defogBands is defogAct's bands: waiting on the human, dead sessions, ready, then own-paused. The amber count is wait alone.
func (g graphData) defogBands() (wait, dead, front, paused []dRow) {
	var rows, afkPaused []dRow
	for _, c := range defogCharts(g.beads) {
		hitl, afk, _ := g.chartKids(c)
		for _, l := range hitl {
			rows = append(rows, dRow{kind: dAct, key: "act:" + l.ID, b: l, chart: c, depth: 1})
		}
		for _, a := range afk { // own-paused ready AFK children join only the paused band (Spec mc-llx8 FR 3, 9)
			if a.Kind == contract.KindApproval && bd.AwaitingUndraft(*a) && !a.Container { // an un-draft waiter is the human's, HITL or not
				rows = append(rows, dRow{kind: dAct, key: "act:" + a.ID, b: a, chart: c, depth: 1})
			} else if g.ownPausedReady(a) {
				afkPaused = append(afkPaused, dRow{kind: dACA, key: "act:" + a.ID, b: a, chart: c, afk: true, depth: 1})
			}
		}
	}
	wait, dead, front, paused = band(g, rows, func(r dRow) *bd.Bead { return r.b })
	paused = append(paused, afkPaused...)
	// An own-paused open unblocked listed Chart joins the paused band (Spec mc-qgtw FR 8): not
	// Live or launching, and an inherited-only pause stays out.
	for _, c := range defogCharts(g.beads) {
		if g.ownPausedReady(c) {
			paused = append(paused, dRow{kind: dACW, key: "act:" + c.ID, b: c, chart: c, depth: 1})
		}
	}
	row := func(b *bd.Bead) dRow {
		c := g.beadByID(b.Parent)
		switch {
		case b.Kind == contract.KindChart:
			return dRow{kind: dACW, key: "act:" + b.ID, b: b, chart: b, depth: 1}
		case c.Kind != contract.KindChart:
			return dRow{kind: dACA, key: "act:" + b.ID, b: b, depth: 1}
		case isHITL(b) && !b.Container:
			return dRow{kind: dAct, key: "act:" + b.ID, b: b, chart: c, depth: 1}
		}
		return dRow{kind: dACA, key: "act:" + b.ID, b: b, chart: c, afk: true, depth: 1}
	}
	seen := func() map[string]bool {
		return idSet(slices.Concat(wait, dead, front, paused), func(r dRow) *bd.Bead { return r.b })
	}
	for _, b := range g.homeDead(tabDefog, seen()) { // before the paused sweep: dead is never also paused
		dead = append(dead, row(b))
	}
	slices.SortStableFunc(dead, func(a, b dRow) int { return g.rowCmp(*a.b, *b.b) })
	for _, b := range g.homePaused(tabDefog, seen()) {
		paused = append(paused, row(b))
	}
	slices.SortStableFunc(paused, func(a, b dRow) int { return g.rowCmp(*a.b, *b.b) })
	return
}

// homePaused is the paused-band beads (Spec mc-f22wp FR 5, 10): every own-paused, otherwise ready
// bead whose home tab is tab and not in seen (bead ids). Drafts and events are out.
func (g graphData) homePaused(tab int, seen map[string]bool) (out []*bd.Bead) {
	for i := range g.beads {
		b := &g.beads[i]
		if !b.Event && !seen[b.ID] && g.ownPausedReady(b) && homeTab(*b, g.beads) == tab {
			out = append(out, b)
		}
	}
	return
}

// homeDead is the dead-band beads (ADR 0439 §3): every unclosed, non-event bead whose home
// tab is tab, whose session is exited or gone, and not in seen (bead ids).
func (g graphData) homeDead(tab int, seen map[string]bool) (out []*bd.Bead) {
	for i := range g.beads {
		b := &g.beads[i]
		if b.Status == "closed" || b.Event || seen[b.ID] || homeTab(*b, g.beads) != tab {
			continue
		}
		if st := g.leafState(b); st == sExited || st == sGone {
			out = append(out, b)
		}
	}
	return
}

// defogActionable is the Actionable header, then its rows or the placeholder while
// unfolded.
func (g graphData) defogActionable(flip map[string]bool) []dRow {
	act := g.defogAct()
	h := dRow{kind: dSec, key: actKey, title: fmt.Sprintf("Actionable (%d)", len(act))}
	rows := []dRow{h}
	if !collapsed(flip, h) {
		if len(act) == 0 {
			rows = append(rows, dRow{kind: dPlace, key: actKey + "/none", depth: 1})
		}
		rows = append(rows, act...)
	}
	return rows
}

// defogLive is the Live header, then every Live effort among every open Chart (stamped or
// not) and its open leaves, in beadCmp order, or the placeholder while unfolded.
func (g graphData) defogLive(flip map[string]bool) []dRow {
	var cands []*bd.Bead
	of := map[string]*bd.Bead{}
	for _, c := range g.openCharts() {
		hitl, afk, _ := g.chartKids(c)
		for _, b := range append(append([]*bd.Bead{c}, hitl...), afk...) {
			cands, of[b.ID] = append(cands, b), c
		}
	}
	act := idSet(g.defogAct(), func(r dRow) *bd.Bead { return r.b })
	var live []dRow
	for _, b := range g.liveBeads(cands, act) {
		live = append(live, dRow{kind: dLive, key: livePrefix + b.ID, b: b, chart: of[b.ID], depth: 1})
	}
	h := dRow{kind: dSec, key: liveKey, title: fmt.Sprintf("Live (%d)", len(live))}
	rows := []dRow{h}
	if !collapsed(flip, h) {
		if len(live) == 0 {
			rows = append(rows, dRow{kind: dPlace, key: liveNone, depth: 1})
		}
		rows = append(rows, live...)
	}
	return rows
}

// defogMRSection is the Merge Requests header, then a row per open Chart MR Watch (placeholder
// when none, or the resolve error under an unusable land_strategy) while unfolded. Local shows
// nothing (Spec D2).
func (g graphData) defogMRSection(flip map[string]bool) []dRow {
	mrs, shown := g.mrRows(contract.KindChart)
	if !shown {
		return nil
	}
	h := dRow{kind: dSec, key: mrsKey, title: fmt.Sprintf("Merge Requests (%d)", len(mrs))}
	rows := []dRow{h}
	if collapsed(flip, h) {
		return rows
	}
	switch {
	case g.landErr != nil:
		rows = append(rows, dRow{kind: dPlace, key: mrsNone, title: g.landErr.Error(), depth: 1})
	case len(mrs) == 0:
		rows = append(rows, dRow{kind: dPlace, key: mrsNone, depth: 1})
	}
	for _, r := range mrs {
		rows = append(rows, dRow{kind: dMR, key: r.key, b: r.b, chart: r.cp, depth: 1})
	}
	return rows
}

// openCharts are the Charts section's Charts: every open or in_progress Chart (a deferred
// Draft is out), stamped chart:defogged or not, by status word rank then beadCmp.
// ponytail: chartWord is recomputed per row in line(), each scanning g.beads: O(charts × beads) per render; memoize per defogList if it shows.
func (g graphData) openCharts() []*bd.Bead {
	var cs []*bd.Bead
	rank := map[string]int{}
	for i, b := range g.beads {
		if b.Kind == contract.KindChart && (b.Status == "open" || b.Status == "in_progress") {
			cs = append(cs, &g.beads[i])
			rank[b.ID] = g.chartWord(&g.beads[i]).Rank
		}
	}
	slices.SortStableFunc(cs, func(a, b *bd.Bead) int {
		if c := rank[a.ID] - rank[b.ID]; c != 0 {
			return c
		}
		return g.rowCmp(*a, *b)
	})
	return cs
}

// defogChartsSection is the Charts header, then a status row per open Chart or the
// placeholder while unfolded; the header's N counts them folded or not.
func (g graphData) defogChartsSection(flip map[string]bool) []dRow {
	cs := g.openCharts()
	h := dRow{kind: dSec, key: chartsKey, title: fmt.Sprintf("Charts (%d)", len(cs))}
	rows := []dRow{h}
	if collapsed(flip, h) {
		return rows
	}
	if len(cs) == 0 {
		rows = append(rows, dRow{kind: dPlace, key: chartsNone, title: chartsEmpty, depth: 1})
	}
	for _, c := range cs {
		rows = append(rows, dRow{kind: dCW, key: chartsPrefix + c.ID, b: c, chart: c, depth: 1})
	}
	if fin := g.finishedCharts(); len(fin) > 0 { // ponytail: no empty-finished placeholder
		fh := dRow{kind: dSec, key: finKey, title: fmt.Sprintf("Finished in last 24h (%d)", len(fin)), depth: 1}
		rows = append(rows, fh)
		if !collapsed(flip, fh) {
			for _, c := range fin {
				rows = append(rows, dRow{kind: dFin, key: finPrefix + c.ID, b: c, chart: c, depth: 2})
			}
		}
	}
	return rows
}

// finishedCharts are the Charts closed within finWindow of their own Closed time, newest first.
func (g graphData) finishedCharts() []*bd.Bead {
	var cs []*bd.Bead
	now := clock()
	for i, b := range g.beads {
		if b.Kind == contract.KindChart && b.Status == "closed" && !b.Event && now.Sub(b.Closed) <= finWindow {
			cs = append(cs, &g.beads[i])
		}
	}
	slices.SortStableFunc(cs, func(a, b *bd.Bead) int { return b.Closed.Compare(a.Closed) })
	return cs
}

// chartOutcome is a closed Chart's outcome word and what decided it (ADR 0204 §4), first
// match: respun (a respin retired it), landed (a Spec is caused by it; sha from its landed: Landing, "" if none), handed
// back:, rejected, superseded (a duplicate: or superseded: reason, or bd supersede's empty
// one), else closed; the prefixes are ADR 0399 (mugicrew-every-spine-close-names-its-outcome…).
func (g graphData) chartOutcome(c *bd.Bead) (word, sha, why string) {
	landedSHA := func() (sha string) {
		for _, l := range g.beads {
			if l.Parent == c.ID && l.Kind == contract.KindLanding && l.Status == "closed" && strings.HasPrefix(l.CloseReason, "landed: ") {
				return strings.TrimPrefix(l.CloseReason, "landed: ")
			}
		}
		return ""
	}
	if strings.HasPrefix(c.CloseReason, "respun: ") { // a Remnant's respin retired it (ADR 0434)
		return "respun", landedSHA(), "closed: " + closeReason(c)
	}
	for _, b := range g.beads {
		if b.Kind == contract.KindSpec && b.CausedBy == c.ID {
			return "landed", landedSHA(), "Spec " + b.ID + " is caused by the Chart"
		}
	}
	why = "closed: " + closeReason(c)
	switch {
	case strings.HasPrefix(c.CloseReason, "handed back:"):
		return "handed back", "", why
	case strings.HasPrefix(c.CloseReason, "rejected"):
		return "rejected", "", why
	case strings.HasPrefix(c.CloseReason, bd.DuplicateReason), strings.HasPrefix(c.CloseReason, bd.SupersededReason), c.CloseReason == "":
		return "superseded", "", why
	}
	return "closed", "", why
}

// defogTree is the Initiative groups with their count, and the freestanding Charts'
// rows (depth 1, under the No Initiative header) with theirs; folds hide neither count.
func defogTree(beads []bd.Bead, flip map[string]bool) (groups []dRow, nGroups int, loose []dRow, nLoose int) {
	g := graphData{beads: beads}
	inits := map[string]*bd.Bead{}
	for i, b := range beads {
		if b.Kind == contract.KindInitiative {
			inits[b.ID] = &beads[i]
		}
	}
	members := map[string][]*bd.Bead{}
	for _, c := range defogCharts(beads) {
		p := ""
		if _, ok := inits[c.Parent]; ok {
			p = c.Parent
		}
		members[p] = append(members[p], c)
	}
	var ids []string
	for id := range members {
		if id != "" {
			ids = append(ids, id)
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int { return g.rowCmp(*inits[a], *inits[b]) })
	// charts are the Charts' rows with their leaves, at depth d.
	charts := func(cs []*bd.Bead, d int) (rows []dRow) {
		slices.SortStableFunc(cs, func(a, b *bd.Bead) int { return g.rowCmp(*a, *b) })
		for _, c := range cs {
			cr := dRow{kind: dChart, key: c.ID, b: c, chart: c, depth: d}
			rows = append(rows, cr)
			if collapsed(flip, cr) {
				continue
			}
			hitl, afk, closed := g.chartKids(c)
			for _, l := range hitl {
				rows = append(rows, dRow{kind: dLeaf, key: l.ID, b: l, chart: c, depth: d + 1})
			}
			for _, a := range afk {
				rows = append(rows, dRow{kind: dChild, key: a.ID, b: a, chart: c, afk: true, depth: d + 1})
			}
			if len(closed) == 0 {
				continue
			}
			s := dRow{kind: dSum, key: c.ID + "/closed", chart: c, members: closed, depth: d + 1}
			rows = append(rows, s)
			if !collapsed(flip, s) {
				for _, m := range closed {
					rows = append(rows, dRow{kind: dChild, key: m.ID, b: m, chart: c, depth: d + 2})
				}
			}
		}
		return
	}
	for _, id := range ids {
		h := dRow{kind: dHead, key: "i:" + id, title: inits[id].Title, init: inits[id], depth: 1}
		groups = append(groups, h)
		if !collapsed(flip, h) {
			groups = append(groups, charts(members[id], 2)...)
		}
	}
	return groups, len(ids), charts(members[""], 1), len(members[""])
}

// defogBadge is the Defog ●N: the alive waiting band's length (dead rows stay out). Folds don't matter.
func (g graphData) defogBadge() int {
	wait, _, _, _ := g.defogBands()
	return len(wait)
}

// defogTab's state: the session-only folds and the selected row's key, which
// follows its bead across refreshes. g is handed over by tabAt before every key
// and frame.
type defogTab struct {
	g    graphData
	flip map[string]bool
	peek map[string]bool // keys a Recents jump flipped, with their pre-jump value: never saved
	path string          // the fold file ("" when the common dir is unresolved)
	sel  string
	w, h int  // the body's size, handed over by tabAt
	open bool // d: the detail pane is open
	off  int  // the detail viewport's scroll offset
	lv   listView
}

// newDefog is a Defog tab with the folds the human saved on this machine.
func newDefog() component {
	path := foldsPath(foldsFile)
	flip := loadFolds(path, "defog")
	if flip == nil {
		flip = map[string]bool{}
	}
	return defogTab{path: path, flip: flip}
}

// save writes the folds minus a closed or missing bead's; the fold still applies this
// session.
func (t defogTab) save() error {
	return saveFolds(t.path, "defog", pruneFolds(unpeeked(t.flip, t.peek), t.g.beads, actKey, liveKey, mrsKey, chartsKey, finKey, treeKey))
}

func (t defogTab) afterLaunch(id string) component {
	t.sel = afterLaunch(t.sel, id, rowKeys(t.g.defogAct(), func(r dRow) string { return r.key }))
	return t
}

func (t defogTab) rows() []dRow { return t.g.defogList(t.flip) }

// selIndex is the selected row's index. A bead that moved between Actionable and Live stays
// selected in its new section. A Live row that left the list falls back to its tree twin, else
// its group header; any other (an Actionable row that left both sections or whose Live section
// is folded included) falls back to the first.
func (t defogTab) selIndex(rows []dRow) int {
	at := func(key string) int { return slices.IndexFunc(rows, func(r dRow) bool { return r.key == key }) }
	if i := at(t.sel); i >= 0 {
		return i
	}
	if o := otherSection(t.sel); o != "" { // moved between Actionable and Live
		if i := at(o); i >= 0 {
			return i
		}
	}
	if id, ok := strings.CutPrefix(t.sel, "act:"); ok { // a leaf (AFK child or HITL) left Actionable: its tree twin; a Chart's act: row is excluded
		b := t.g.beadByID(id)
		if i := at(id); i >= 0 && b.Kind != contract.KindChart {
			return i
		}
		if b.Kind != contract.KindChart {
			listed := slices.Contains(defogCharts(t.g.beads), t.g.beadByID(b.Parent))
			if i := at(b.Parent); i >= 0 && listed { // its tree Chart's row, the Chart folded
				return i
			}
			if i := at(chartsPrefix + b.Parent); i >= 0 && !listed { // a child of an unlisted Chart has no tree row: its Chart's
				return i
			}
		}
	}
	if id, ok := strings.CutPrefix(t.sel, livePrefix); ok {
		if i := at(id); i >= 0 {
			return i
		}
		// the Initiative header of its Chart (a Chart's own Parent, else a leaf's Chart's)
		c := t.g.beadByID(id)
		if c.Kind != contract.KindChart {
			c = t.g.beadByID(c.Parent)
		}
		init := ""
		if p := t.g.beadByID(c.Parent); p.Kind == contract.KindInitiative {
			init = p.ID
		}
		if i := at("i:" + init); i >= 0 {
			return i
		}
	}
	if id, ok := strings.CutPrefix(t.sel, chartsPrefix); ok { // left Charts: its tree twin, else the section header
		if i := at(id); i >= 0 {
			return i
		}
		return max(at(chartsKey), 0)
	}
	if strings.HasPrefix(t.sel, finPrefix) { // a Finished row folded away or aged out
		if i := at(finKey); i >= 0 {
			return i
		}
		return max(at(chartsKey), 0)
	}
	if t.flip[treeKey] { // a tree row folded away: the Initiatives header
		return max(at(treeKey), 0)
	}
	return 0
}

// drawerBead is the bead the detail shows: the row's, else its Initiative on a head row.
// The nil kinds must match the rows rowText renders without the shared bead body.
func (t defogTab) drawerBead() *bd.Bead {
	r, _ := t.selRow()
	if r.kind == dHead {
		return r.init
	}
	if r.kind == dSec || r.kind == dPlace || r.kind == dSum {
		return nil
	}
	return r.b
}

func (t defogTab) selRow() (dRow, bool) {
	rows := t.rows()
	if len(rows) == 0 {
		return dRow{}, false
	}
	return rows[t.selIndex(rows)], true
}

// selected is the cursor's bead, nil on an Initiative or '▸ N closed' row.
func (t defogTab) selected() *bd.Bead {
	r, _ := t.selRow()
	return r.b
}

func (t defogTab) count() int { return t.g.defogBadge() }
func (t defogTab) actN() int  { return len(t.g.defogAct()) }

// enterWhy is why enter does nothing on r (graphData.rowEnterWhy).
func (t defogTab) enterWhy(r dRow) string {
	if r.kind == dFin {
		return finRefuse
	}
	return t.g.rowEnterWhy(r.b, r.leaf())
}

// bindings are the hints for the selected row (placement and drop rank: ADR 0229): enter only
// where it acts, then the shared x and +/- on bead rows.
func (t defogTab) bindings() []key.Binding {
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
	if r.foldable() {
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
	// hintOf (ADR 0229) picks each verb's section; this order is the in-section order on the bar and in ?.
	at := slices.IndexFunc(hinted, func(kb key.Binding) bool { return !slices.Contains([]string{"w", "p", "x", "X"}, kb.Keys()[0]) })
	if at < 0 {
		at = len(hinted)
	}
	bs = append(bs, hinted[:at]...)
	if r.b != nil {
		bs = append(bs, keyTranscript)
	}
	bs = append(bs, hinted[at:]...)
	return append(bs, keySection)
}

// extra is moving, then the keys the row handles but does not hint (enter's
// refusals, x and +/- answering with a status line): shown in ? alone.
func (t defogTab) extra() []key.Binding {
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

// verbBead is the bead the row's bead verbs act on: its own, else the Initiative a header names.
func (r dRow) verbBead() *bd.Bead {
	if r.b != nil {
		return r.b
	}
	if r.kind == dHead {
		return r.init
	}
	return nil
}

// role is how much of the verb set the row hints (ADR 0360): an MR row keeps w, a
// closed row c.
func (r dRow) role() rowRole {
	switch r.kind {
	case dMR:
		return roleMR
	case dFin:
		return roleClosed
	}
	return roleFull
}

// defogKey routes the Defog tab's action keys through the shared paths; ok is false
// for any key the tab doesn't own (space, j/k and d stay with update).
func (m Model) defogKey(k tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	r, ok := m.tabAt(m.tab).(defogTab).selRow()
	if !ok {
		return m, nil, false
	}
	if key.Matches(k, keyFold) && r.foldable() {
		next, cmd := m.tabKey(k)
		nm := next.(Model)
		if err := nm.tabAt(nm.tab).(defogTab).save(); err != nil {
			nm.setStatus("folds won't survive a restart: " + err.Error())
		}
		return nm, cmd, true
	}
	if r.kind == dFin && (key.Matches(k, keyLaunch) || key.Matches(k, keyBg)) {
		m.setStatus(finRefuse)
		return m, nil, true
	}
	return m.queueRowKey(k, r.b, r.leaf())
}

// queueRowKey is the queue tabs' shared routing for a selected row's launch keys:
// enter and b take rowEnterWhy/rowBgWhy's refusals, then enter launches or runs now. leaf is whether the row is an open HITL leaf;
// ok is false for a key the row doesn't own.
func (m Model) queueRowKey(k tea.KeyMsg, b *bd.Bead, leaf bool) (tea.Model, tea.Cmd, bool) {
	g := m.gateData()
	switch {
	case key.Matches(k, keyLaunch):
		if why := g.rowEnterWhy(b, leaf); why != "" {
			m.setStatus(why)
			return m, nil, true
		}
		if !g.launches(b) {
			next, cmd := m.runNow(g, *b)
			return next, cmd, true
		}
		return m.actionKey(k)
	case key.Matches(k, keyBg): // enter's background twin, with enter's refusals
		if why := g.rowBgWhy(b, leaf); why != "" {
			m.setStatus(why)
			return m, nil, true
		}
		return m.actionKey(k)
	}
	return m, nil, false
}

func (t defogTab) update(k tea.KeyMsg) (component, tea.Cmd) {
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
		t.sel, t.off = rows[stepTo(rows, t.selIndex(rows), d, dRow.selectable)].key, 0 // the detail follows: back to the top
	case key.Matches(k, keySection):
		d := 1
		if s := k.String(); s == "K" || s == "ctrl+up" {
			d = -1
		}
		t.sel, t.off = rows[jumpTo(rows, t.selIndex(rows), d, func(r dRow) bool { return r.kind == dSec || r.noInit() })].key, 0
	case key.Matches(k, keyFold) && r.foldable():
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

// hidden are the beads a folded row hides: those under it in the fully expanded list.
func (t defogTab) hidden(full []dRow, r dRow) []bd.Bead {
	i := slices.IndexFunc(full, func(f dRow) bool { return f.key == r.key })
	return below(full, i, func(f dRow) int { return f.depth }, func(f dRow) *bd.Bead { return f.b })
}

// expanded is the flip set that opens every row, so blocker gutters and hidden never see a folded tree.
func (t defogTab) expanded() map[string]bool {
	return expandAll(t.g.defogList, func(f map[string]bool, r dRow) bool { return r.foldable() && collapsed(f, r) }, func(r dRow) string { return r.key })
}

// line is a row's left part and its right-edge suffix; gut is its blocker gutter,
// blockers the selection's open blockers.
func (t defogTab) line(r dRow, tagW int, gut, trail string, blockers map[string]bool) (string, string) {
	t.g.actRow = strings.HasPrefix(r.key, "act:")
	ind := strings.Repeat("  ", r.depth)
	const blank = "  " // the caret slot of a row that cannot fold
	fold := "▾ "
	if collapsed(t.flip, r) {
		fold = "▸ "
	}
	suffix := func() string { return strings.TrimLeft(t.g.rowSuffix(r.b), " ") }
	switch r.kind {
	case dSec:
		switch r.key {
		case liveKey: // the count in the live ●'s green
			return gut + ind + dimSt.Render(fold) + liveTitle(r.title), ""
		case actKey:
			return gut + ind + dimSt.Render(fold) + selMarker.Render(r.title), ""
		}
		return gut + ind + dimSt.Render(fold) + sectionSt.Render(r.title), ""
	case dPlace:
		if r.title != "" {
			return gut + ind + blank + dimSt.Render(r.title), ""
		}
		if r.key == liveNone {
			return gut + ind + blank + dimSt.Render(liveEmpty), ""
		}
		if r.key == mrsNone {
			return gut + ind + blank + dimSt.Render(mrsEmpty), ""
		}
		return gut + ind + blank + dimSt.Render("nothing waits on you"), ""
	case dHead:
		if r.noInit() { // a top-level section: the count, and the folded trailer
			return gut + ind + dimSt.Render(fold) + sectionSt.Render(fmt.Sprintf("%s (%d)", r.title, r.n)) + trail, ""
		}
		if r.init == nil {
			return gut + ind + dimSt.Render(fold) + dimSt.Render(r.title) + trail, ""
		}
		return gut + ind + dimSt.Render(fold) + t.g.sbrn(r.init, dimSt.Render(r.title), true, 0) + trail, ""
	case dMR: // as Execute's: its MR, the Chart it waits on, the MR's state
		return gut + ind + blank + t.g.sbrnLeaf(r.b, t.g.mrLine(r.b, r.chart), tagW, false), suffix()
	case dLive:
		if r.b.Kind != contract.KindChart {
			break
		}
		return gut + ind + blank + t.g.sbrn(r.b, containerTitle(r.b, false, chartName(r.b.Title)), true, 0) + trail, suffix()
	case dCW, dACW:
		return gut + ind + blank + t.g.sbrn(r.b, containerTitle(r.b, false, chartName(r.b.Title)), true, 0) + sep() + dimSt.Render(t.g.chartWord(r.b).label()), suffix()
	case dFin:
		word, sha, _ := t.g.chartOutcome(r.b)
		if sha != "" {
			word += " " + sha8(sha)
		}
		return gut + ind + blank + t.g.sbrn(r.b, containerTitle(r.b, false, chartName(r.b.Title)), true, 0) + sep() + dimSt.Render(word+" · "+HumanAge(r.b.Closed)), suffix()
	case dChart:
		return gut + ind + fold + t.g.sbrn(r.b, containerTitle(r.b, false, chartName(r.b.Title)), true, 0) + trail, suffix()
	case dSum:
		return gut + ind + dimSt.Render(fmt.Sprintf("%s%d closed", fold, len(r.members))), ""
	}
	s := gut + ind + blank + t.g.sbrnLeaf(r.b, leafTitle(r.b, blockers[r.bk()]), tagW, blockers[r.bk()])
	if (r.kind == dAct || r.kind == dLive || r.kind == dACA) && r.chart != nil {
		s += sep() + dimSt.Render("in → "+chartName(r.chart.Title))
	}
	sfx := suffix()
	if t.g.chartRemnant(r.b) { // a Chart's Remnant: the holds, the respin wait and the strand counts, as on Execute
		if r.kind != dAct {
			if h := t.g.heldHint(r.b); h != "" {
				s += sep() + dimSt.Render(h)
			}
		}
		if w := t.g.respinWaitText(r.b); w != "" {
			s += sep() + warnSt.Faint(true).Render(w)
		}
		sfx = dimSt.Render(t.g.strandSummary(r.b)) + sfx
	}
	return s, sfx
}

// gapped is the Defog rows as drawRows takes them: each line's row number as text ("" for a
// gap), its bead id for the blocker footer, and the selected row's line. View and hit share it.
func (t defogTab) gapped(rows []dRow, sel int) (lines, ids []string, at int) {
	lines, at = make([]string, len(rows)), sel
	ids = make([]string, len(rows))
	liveAt, mrsAt, chartsAt, treeAt, noInitAt := 0, 0, 0, 0, 0 // the section headers that get a blank line above
	for i, r := range rows {
		ids[i], lines[i] = r.bk(), strconv.Itoa(i)
		switch r.key {
		case liveKey:
			liveAt = i
		case mrsKey:
			mrsAt = i
		case chartsKey:
			chartsAt = i
		case treeKey:
			treeAt = i
		case "i:":
			noInitAt = i
		}
	}
	lines, ids, at = gapAt(lines, ids, at, noInitAt) // a blank line above each section header
	lines, ids, at = gapAt(lines, ids, at, treeAt)
	lines, ids, at = gapAt(lines, ids, at, chartsAt)
	lines, ids, at = gapAt(lines, ids, at, mrsAt)
	lines, ids, at = gapAt(lines, ids, at, liveAt)
	return lines, ids, at
}

func (t defogTab) view(w, h int) string {
	rows := t.rows()
	tagW := 0 // leaf and AFK rows share one kind-badge column
	for _, r := range rows {
		if r.leaf() || r.kind == dChild || r.kind == dACA || r.kind == dLive || r.kind == dMR {
			tagW = max(tagW, kindTagW(r.b))
		}
	}
	sel := t.selIndex(rows)
	b := t.selected()
	blockers := t.g.blockerSet(b)
	full := t.g.defogList(t.expanded())
	row := func(i int) (string, string) {
		r := rows[i]
		var hid []bd.Bead
		trail := ""
		if collapsed(t.flip, r) && r.foldable() && r.kind != dSec {
			hid = t.hidden(full, r)
			if r.kind != dSum {
				trail = t.g.trailer(hid, false, false)
			}
		}
		return t.line(r, tagW, blockerGutter(blockers, r.bk(), hid), trail, blockers)
	}
	shade := shadeSet(t.g.beadByID, rows, sel, full, dRow.shadeIn)
	lines, ids, at := t.gapped(rows, sel)
	var footer func(off, lh int) []string
	if b != nil {
		footer = blockerFooter(t.g, t.g.openBlockers(b), ids, w)
	}
	return drawRows(lines, row, shade, at, sel, t.open, w, h, t.detailVP(), footer, t.lv.offsets(t.geom(rows, w, h).keys))
}

func (t defogTab) drawerOpen() bool { return t.open }

// geom is what View and the pointer share about a w by h body over rows.
func (t defogTab) geom(rows []dRow, w, h int) listGeom {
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
func (t defogTab) hit(w, h, y int) hitTarget { return t.geom(t.rows(), w, h).hit(t.lv, y) }

// selectKey selects the row key as j/k would.
func (t defogTab) selectKey(key string) component { t.sel, t.off = key, 0; return t }

func (t defogTab) wheel(w, h, y, delta int) component {
	g := t.geom(t.rows(), w, h)
	if g.hit(t.lv, y).kind == hitDrawer {
		t.off = wheelDrawer(t.detailVP(), delta)
		return t
	}
	t.lv = g.wheeled(t.lv, delta)
	return t
}

func (t defogTab) snap(w, h int) component {
	t.lv = t.geom(t.rows(), w, h).snapped(t.lv)
	return t
}

func (t defogTab) unscroll() component { t.lv = listView{}; return t }
