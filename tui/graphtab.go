package tui

import (
	"cmp"
	"maps"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/peerliveness"
	"jayulabs.org/mugicrew/session"
)

// Graph's keys (ADR 0144 §2). Hints list only the verbs that apply to the
// selection, in §7's order; moving is shell-like, shown in ? alone.
var (
	keyMove    = key.NewBinding(key.WithKeys("j", "k", "up", "down"), key.WithHelp("j/k", "move"))
	keySection = key.NewBinding(key.WithKeys("J", "K", "ctrl+down", "ctrl+up"), key.WithHelp("J/K", "section"))
	keyFold    = key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "fold"))
	keyDetail  = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "detail"))
	keyShut    = key.NewBinding(key.WithKeys("d", "esc"), key.WithHelp("d", "close"))
	keyScroll  = key.NewBinding(key.WithKeys("pgup", "pgdown", "ctrl+u", "ctrl+d"), key.WithHelp("pgup/pgdn", "scroll"))

	keyLaunch = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "launch/attach (HITL) · run/spec/land/retry (AFK)"))
	keyBg     = key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "bg"))
	keyPrio   = key.NewBinding(key.WithKeys("+", "=", "-", "_"), key.WithHelp("+/-", "prio"))

	// p and x name what they do to the selection (ADR 0144 §7); these are the
	// labelless forms ? shows and the shell matches on.
	keyPauseKey   = verbKey("p", "pause")
	keyDropKey    = verbKey("x", "finish or drop the session / abort or recover the effort")
	keyTranscript = verbKey("t", "transcript")
)

func verbKey(k, label string) key.Binding {
	return key.NewBinding(key.WithKeys(k), key.WithHelp(k, label))
}

// busyWhy is why a write, a launch or a close holds b, "" when none does.
func (g graphData) busyWhy(b *bd.Bead) string {
	if why := g.localBusyWhy(b); why != "" {
		return why
	}
	if g.closing(b.ID) {
		return closingLine(b)
	}
	return ""
}

// localBusyWhy is why a write or a launch of this TUI holds b: process-local gates
// that stay ahead of the shared launch gate.
func (g graphData) localBusyWhy(b *bd.Bead) string {
	switch _, w := g.pending[b.ID]; {
	case w:
		return b.ID + ": write in flight, wait"
	case g.launching[b.ID]:
		return "still launching " + cmp.Or(b.Title, b.ID) + "…"
	}
	return ""
}

func closingLine(b *bd.Bead) string { return b.ID + " is closing — wait" }

// gateFacts is the launch gate's facts for b from this snapshot.
func (g graphData) gateFacts(b *bd.Bead) launch.Facts {
	return launch.Facts{Bead: *b, Session: g.sessions[b.ID], Blockers: g.heldCopies(b), PausedAncestor: g.inheritedPause(b)}
}

// launchVerdict is the shared launch gate's answer for b.
func (g graphData) launchVerdict(b *bd.Bead) launch.Verdict { return launch.Decide(g.gateFacts(b)) }

// launchWhy is "" when enter may launch, attach or resume b, else why not (FR26). A
// session is attached or resumed whatever the bead, even a closed one (ADR 0038 §3, kept by FR34); a new
// launch needs an open HITL leaf. The decision is package launch's; the lines are the TUI's.
func (g graphData) launchWhy(b *bd.Bead) string {
	if why := g.localBusyWhy(b); why != "" {
		return why
	}
	return g.refusalLine(b, g.launchVerdict(b))
}

// refusalLine is the TUI's wording of a gate refusal, "" for none.
func (g graphData) refusalLine(b *bd.Bead, v launch.Verdict) string {
	switch v.Refusal {
	case launch.RefuseClosing:
		return closingLine(b)
	case launch.RefuseClosed:
		return b.ID + " is closed — nothing to launch or run"
	}
	if v.Action == launch.Reattach || v.Action == launch.Resume {
		return ""
	}
	// Another Device's branch or claim: Device-local readings the shared gate does not take.
	if why := cmp.Or(g.branchWhy(b), g.handoverWhy(b)); why != "" {
		return why
	}
	switch v.Refusal {
	case launch.RefuseDraft:
		return g.draftWhy(b)
	case launch.RefuseClaimedElsewhere, launch.RefuseStranded: // a stranded claim's worktree may be live: never launch afresh
		return g.claimLine(b)
	case launch.RefuseNotHITL:
		return "b is HITL-only — enter runs it"
	}
	return ""
}

// claimLine is the one line for an in_progress HITL bead with no local session: another
// actor's claim is not ours to launch or force; ours or nobody's may be stranded (ADR 0240).
func (g graphData) claimLine(b *bd.Bead) string {
	if bd.ClaimedElsewhere(b.Assignee) {
		if doors := g.releaseDoors(b); doors != "" { // a no-session Signal or Initiative has a release door
			who := b.Assignee
			if r := g.peerReading(b); r != "" {
				who += " (" + r + ")" // the holder Device's Liveness record, judged here (ADR 0485 §2)
			}
			return b.ID + " is claimed by " + who + " — " + doors
		}
		return g.holderLine(b, "launch")
	}
	return launch.StrandedLine(b.ID)
}

// releaseDoors is, for a foreign Signal or Initiative claim reading no session, the doors
// that release it; "" otherwise. It needs a sync remote, like peerReading.
func (g graphData) releaseDoors(b *bd.Bead) string {
	if !g.syncRemote || b.Status != "in_progress" || !bd.ClaimedElsewhere(b.Assignee) {
		return ""
	}
	return peerliveness.ReleaseDoors(*b, peerliveness.Reading(*b, g.peers, time.Now()))
}

// handoverKind is whether b's kind is one whose idle claim another Device's human may take over.
func handoverKind(k contract.Kind) bool {
	return k == contract.KindErrand || k == contract.KindDiscussion || k == contract.KindCheckup
}

// idleOn is the Device holding b's claim when b is an Errand, Discussion or Checkup another
// Device holds idle (no session here, reading no session there), else "". The reading is the
// load's records: no SQL at render.
func (g graphData) idleOn(b *bd.Bead) string {
	if res, ok := g.foreignReading(b); ok && res.State == peerliveness.NoSession {
		return cmp.Or(res.Device, b.Assignee)
	}
	return ""
}

// handoverWhy is why enter refuses another Device's Errand, Discussion or Checkup claim that
// does not read no session, in one line with the reading; "" otherwise.
func (g graphData) handoverWhy(b *bd.Bead) string {
	if res, ok := g.foreignReading(b); ok && res.State != peerliveness.NoSession {
		return b.ID + " is claimed by " + b.Assignee + " (" + res.Text() + ") — not taken over"
	}
	return ""
}

// foreignReading is the liveness reading of an Errand, Discussion or Checkup claimed by
// another Bead actor with no local session on a graph with a sync remote; ok is false for
// any other bead.
func (g graphData) foreignReading(b *bd.Bead) (peerliveness.Result, bool) {
	if !handoverKind(b.Kind) || g.sessions[b.ID].Has() || !g.syncRemote || b.Status != "in_progress" || !bd.ClaimedElsewhere(b.Assignee) {
		return peerliveness.Result{}, false
	}
	return peerliveness.Reading(*b, g.peers, time.Now()), true
}

// holderLine is the line for a claim another actor holds, worded for the verb it refuses.
func (g graphData) holderLine(b *bd.Bead, verb string) string {
	who := b.Assignee
	if r := g.peerReading(b); r != "" {
		who += " (" + r + ")" // the holder Device's Liveness record, judged here (ADR 0485 §2)
	}
	return b.ID + " is claimed by " + who + " — not yours to " + verb + "; bd unclaim " + b.ID + " --force once " + b.Assignee + " is gone"
}

// strandable is whether b is an in_progress HITL bead whose claim may be stranded.
func strandable(b *bd.Bead) bool { return launch.Strandable(*b) }

// restsClaimed is whether an idle in_progress bead of kind k is at rest, not stranded.
func restsClaimed(k contract.Kind) bool { return launch.RestsClaimed(k) }

// launches is whether enter launches or attaches b, else it runs b: a session, or an
// open HITL leaf or Initiative head.
func (g graphData) launches(b *bd.Bead) bool {
	return g.sessions[b.ID].Has() || (isHITL(b) && (!b.Container || b.Kind == contract.KindInitiative))
}

// enterVerb is what enter does to b: resume, attach, launch or the run-now label; ""
// when launchWhy or the run-now gate refuses, so the hints bar omits it.
func (g graphData) enterVerb(b *bd.Bead) string {
	if g.draftWhy(b) != "" {
		return ""
	}
	if g.launches(b) {
		switch s := g.sessions[b.ID]; {
		case g.launchWhy(b) != "":
			return ""
		case s.Has() && s.State == session.Exited:
			return "resume"
		case s.Has():
			return "attach"
		}
		return "launch"
	}
	if g.runNowWhy(b) != "" {
		return ""
	}
	return g.runNowLabel(b)
}

// xLabel is what x does to b: drop its session, abort its live AFK effort, or
// recover a dead one or a gone session, or release another Device's no-session claim; "" for none (ADR 0083, ADR 0127).
func (g graphData) xLabel(b *bd.Bead) string {
	switch {
	case g.busyWhy(b) != "":
		return ""
	case b.Kind == contract.KindCheckup && b.Unclosed():
		return "drop" // x ends a Checkup the human declined, session or none
	case g.sessions[b.ID].Has():
		return "drop" // a session always wins x
	case g.liveOf(b) == alive:
		return "abort"
	case g.branchWhy(b) == "" && g.releaseDoors(b) != "":
		return "release" // another Device's no-session Signal or Initiative claim (Spec D5)
	case g.branchWhy(b) != "" && strandable(b):
		return "" // x has nothing to offer on a claim whose branch another Device holds
	case (g.liveOf(b) == dead || g.liveOf(b) == orphan) && bd.ClaimedElsewhere(b.Assignee):
		return "" // an AFK claim another actor holds reads dead here only for want of its process: not ours to recover
	case g.liveOf(b) == dead, g.liveOf(b) == orphan, isHITL(b) && !bd.ClaimedElsewhere(b.Assignee) && (!b.Container || b.Kind == contract.KindInitiative) && b.Status == "in_progress" && !g.sessions[b.ID].Has():
		return "recover"
	}
	return ""
}

// xHint is x's footer label: xLabel, widened to finish/drop on an armed session.
func (g graphData) xHint(b *bd.Bead) string {
	if l := g.xLabel(b); l != "drop" || !g.sessions[b.ID].Armed() {
		return l
	}
	return "finish/drop"
}

// pauseLabel is p's verb: it adds or lifts only paused:manual.
func pauseLabel(b *bd.Bead) string {
	if bd.PausedBy(*b, bd.PausedManual) {
		return "unpause"
	}
	return "pause"
}

// statusMsg carries a tab's action result to the shell's status line (FR12).
type statusMsg string

func (g graphTab) count() int { return 0 }
func (g graphTab) actN() int  { return 0 }

func (g graphTab) capturing() bool { return g.typing }

func (g graphTab) bindings() []key.Binding {
	if g.typing {
		return []key.Binding{keyKeep, keyRevert}
	}
	rows := g.rows()
	b := g.selected()
	var bs []key.Binding
	if b != nil {
		if v := g.enterVerb(b); v != "" {
			bs = append(bs, verbKey("enter", v))
		}
		if s := g.sessions[b.ID]; g.draftWhy(b) == "" && g.launchWhy(b) == "" && (!s.Has() || s.State == session.Exited) {
			bs = append(bs, keyBg) // b on an alive session only refuses (FR27)
		}
	}
	if i := indexRow(rows, g.sel); i >= 0 && rows[i].kids {
		bs = append(bs, keyFold)
	}
	switch {
	case g.open:
		bs = append(bs, keyShut, keyScroll)
	case len(rows) > 0:
		bs = append(bs, keyDetail)
	}
	bs = append(bs, keySearch, keyStatus, keyKind)
	if b != nil {
		hinted, _ := beadVerbBindings(g.graphData, b, roleFull)
		bs = spliceVerbs(bs, hinted)
	}
	return bs
}

// extra is the keys the tab handles beyond its hinted verbs: moving, and every
// action key the selection does not offer, which answers with a status line.
func (g graphTab) extra() []key.Binding {
	if g.typing {
		return nil
	}
	shown := map[string]bool{}
	for _, b := range g.bindings() {
		for _, k := range b.Keys() {
			shown[k] = true
		}
	}
	var out []key.Binding
	if len(g.rows()) >= 2 { // one row has nowhere to move
		out = append(out, keyMove, keySection)
	}
	for _, b := range []key.Binding{keyLaunch, keyBg} {
		if !shown[b.Keys()[0]] {
			out = append(out, b)
		}
	}
	_, verbs := beadVerbBindings(g.graphData, g.selected(), roleFull)
	out = append(out, verbs...)
	if g.q.active() && !g.open { // esc clears the filter; §7 hints it on Logs alone
		out = append(out, keyClear)
	}
	return out
}

func (g graphTab) update(k tea.KeyMsg) (component, tea.Cmd) {
	if g.typing {
		return g.typingKey(k), nil
	}
	rows := g.rows()
	i := indexRow(rows, g.sel)
	switch {
	case key.Matches(k, keyMove):
		g.want, g.landMoved = "", true // any move cancels the cursor memory (ADR 0232 §6)
		if len(rows) == 0 {
			return g, nil
		}
		d := 1
		if s := k.String(); s == "k" || s == "up" {
			d = -1
		}
		g.sel, g.off, g.want = rows[clampWrap(i+d, len(rows))].sel, 0, "" // any move cancels the memory; the detail follows: back to the top
	case key.Matches(k, keySection):
		if len(rows) == 0 {
			return g, nil
		}
		d := 1
		if s := k.String(); s == "K" || s == "ctrl+up" {
			d = -1
		}
		g.sel, g.off, g.want = rows[jumpTo(rows, i, d, func(r row) bool { return r.header && r.depth == 0 })].sel, 0, "" // like a move: cancel the memory, detail back to the top
	case key.Matches(k, keyFold) && i >= 0 && rows[i].kids:
		f := maps.Clone(g.folds())
		f[rows[i].collapseKey] = !f[rows[i].collapseKey]
		return g.setFolds(f).fixSelection(i), nil
	case g.open && key.Matches(k, keyShut):
		g.open = false
	case !g.open && len(rows) > 0 && key.Matches(k, keyDetail):
		g.open = true
	case g.open && key.Matches(k, keyScroll):
		vp := g.detailVP()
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
		g.off = vp.YOffset
	case key.Matches(k, keySearch):
		g.typing, g.edit = true, lineAt(g.q.words)
	case key.Matches(k, keyStatus):
		return g, func() tea.Msg { return pickGraphMsg{"status"} }
	case key.Matches(k, keyKind):
		return g, func() tea.Msg { return pickGraphMsg{"kind"} }
	case key.Matches(k, keyClear) && g.visit:
		g.q, g.visit = baseline, false
		return g.rebuild(), nil
	case key.Matches(k, keyClear) && g.q.active():
		return g.clearOne(), nil
	}
	return g, nil
}

func (t graphTab) drawerOpen() bool { return t.open }
