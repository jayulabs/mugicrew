package tui

// Graph's action keys (FR26, FR32, FR34): launch, run-now, pause, priority and
// drop/abort/recover over the modal stack. Each guarded action opens a y/n
// dialog under ADR 0142 §7 and calls its seam only on confirm; every other one fires
// at once. Writes go off the event loop under the per-key guard (ADR 0098).

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/runnow"
	"jayulabs.org/mugicrew/session"
)

// into narrows an action's (tea.Model, Cmd) back to the Model a dialog's act returns.
func into(next tea.Model, cmd tea.Cmd) (Model, tea.Cmd) { return next.(Model), cmd }

// pinned is the bead id in the current snapshot; false if a refresh dropped it.
func (m Model) pinned(id string) (bd.Bead, bool) {
	i := beadIndex(m.beads, id)
	if i < 0 {
		return bd.Bead{}, false
	}
	return m.beads[i], true
}

// actionKey is enter's and b's launch path over the selection; ok is false for any other key.
func (m Model) actionKey(k tea.KeyMsg) (next tea.Model, cmd tea.Cmd, ok bool) {
	g := m.gateData()
	var act func(b bd.Bead) (tea.Model, tea.Cmd)
	switch {
	case key.Matches(k, keyLaunch):
		act = func(b bd.Bead) (tea.Model, tea.Cmd) {
			if g.launches(&b) {
				return m.launchAs(g, b, false)
			}
			return m.runNow(g, b)
		}
	case key.Matches(k, keyBg):
		act = func(b bd.Bead) (tea.Model, tea.Cmd) { return m.launchAs(g, b, true) }
	default:
		return m, nil, false
	}
	b := m.selection()
	if b == nil {
		m.setStatus("nothing selected")
		if gt, isGraph := m.tabAt(m.tab).(graphTab); isGraph && gt.sel == unparentedSel {
			m.setStatus("Unparented is a group header — select a Signal and press enter to launch Luffy to triage it, or a Rollback and press enter to run it")
		}
		return m, nil, true
	}
	next, cmd = act(*b)
	return next, cmd, true
}

// stepUp and stepDown classify a +/- stepper key by its side, shifted or not:
// + and = step up, - and _ step down. Every stepper reads its key through stepOf.
const (
	stepNone = iota
	stepUp
	stepDown
)

// stepOf is key string s's step direction: stepUp, stepDown, or stepNone.
func stepOf(s string) int {
	switch s {
	case "+", "=":
		return stepUp
	case "-", "_":
		return stepDown
	}
	return stepNone
}

// prioDir is a priority key's step: up raises (P-1), down lowers (P+1).
func prioDir(k tea.KeyMsg) int {
	if stepOf(k.String()) == stepUp {
		return -1
	}
	return 1
}

// launchAs is enter's and b's path: bg starts or resumes without the switch, and an
// alive session is only named, not attached (ADR 0100). An attach or a plain launch
// fires at once; only a bead with open blockers or a pause asks first (ADR 0142 §7).
func (m Model) launchAs(g graphData, b bd.Bead, bg bool) (tea.Model, tea.Cmd) {
	if why := g.launchWhy(&b); why != "" {
		m.setStatus(why)
		return m, nil
	}
	if s := m.sessions[b.ID]; s.Has() {
		// Reattach an alive session; an exited one resumes in its kept worktree, whatever
		// the bead's status and with no blocked confirm (ADR 0038 §3). A bound Errand is
		// the exception: its tree went with the session and its old transcript names it
		// and its sha, so the guide is launched afresh, told the new placement or the
		// landed note (Spec FR 13, 15, 18). Every launch refusal runs before the old
		// session goes, and its Drafts stay for the new guide's clean exit to publish.
		if s.State == session.Exited {
			return m.launchNow(b, bg) // the locked launch resumes it, or finds it alive by then
		}
		if bg {
			m.setStatus("already running — enter attaches")
			return m, nil
		}
		m.attachTo = "" // an instant attach outranks any launch still in flight (ADR 0107 §6)
		next, cmd := m.attach(b.ID)
		return next, tea.Batch(cmd, m.recordRecent(b.ID))
	}
	hold := g.launchVerdict(&b).Hold // the gate decides; the lines below are the TUI's
	blocked, paused := hold != nil && hold.Blocked, hold != nil && hold.Paused()
	pause := ""
	if paused {
		pause = g.pauseLine(&b)
	}
	dev := g.idleOn(&b) // another Device's idle claim: a y/N, then the handover (Spec mc-wuaek.26 D6)
	if !blocked && !paused && dev == "" {
		return m.launchNow(b, bg)
	}
	return m.holdDialog(b, bg, launch.Inputs{}, g.heldBy(&b), pause, dev, blocked, paused), nil
}

// holdDialog is the blocked-or-paused confirm (ADR 0142 §7), and the take-over y/N of
// another Device's idle claim dev (Spec mc-wuaek.26 D6); its y launches with the hold
// and the takeover acknowledged on top of the answers already given (prior), and the
// read under the launch lock still decides.
func (m Model) holdDialog(b bd.Bead, bg bool, prior launch.Inputs, blockers []*bd.Bead, pause, dev string, blocked, paused bool) tea.Model {
	title := "Launch blocked bead?"
	switch {
	case dev != "":
		title = "Take over claim?"
	case blocked && paused:
		title = "Launch blocked, paused bead?"
	case paused:
		title = "Launch paused bead?"
	}
	prompt := func(w int) []string {
		var body []string
		if dev != "" {
			body = append(body, "take over "+b.ID+" from "+dev+"?")
		}
		if paused {
			body = append(body, ansi.Truncate("paused: "+pause, w, "…"))
		}
		if blocked {
			body = append(body, confirmBlockedPrompt("launch", b.Title, blockers, w))
		}
		return body
	}
	return m.push(promptDialog(title, prompt, b.ID,
		func(m Model, d dialog) (Model, tea.Cmd) {
			// Resolve the pinned id, not the selection: a refresh may have moved it.
			cur, ok := m.pinned(d.id)
			if !ok || m.gateData().launchWhy(&cur) != "" {
				m.setStatus("launch cancelled: " + d.id + " no longer available")
				return m, nil
			}
			if dev != "" && m.gateData().idleOn(&cur) == "" {
				m.setStatus("take over cancelled: " + d.id + " no longer idle on another Device")
				return m, nil
			}
			return into(m.launchWith(cur, bg, launch.Inputs{AllowHold: true, DropOrphan: prior.DropOrphan, Takeover: prior.Takeover || dev != ""}))
		}))
}

// launchNow is the launch path proper: the locked launch (launch.Run) in the
// background command, so a wait on the launch lock leaves the UI responsive. Run
// reads fresh under the lock and decides; this Model's snapshot only chose to get here.
func (m Model) launchNow(b bd.Bead, bg bool) (tea.Model, tea.Cmd) {
	return m.launchWith(b, bg, launch.Inputs{})
}

// launchWith is launchNow with the caller's answers to the hold and orphan confirms.
func (m Model) launchWith(b bd.Bead, bg bool, in launch.Inputs) (tea.Model, tea.Cmd) {
	ctx, crew, g := m.ctx, m.crew, m.gateData()
	return m.startLaunch(b, bg, func() launchDoneMsg {
		msg := launchMsg(g, b, launch.Run(m.syncedLaunchIO(), ctx, crew, b.ID, in))
		msg.in = in // each later confirm adds its y to the answers already given
		return msg
	})
}

// launchMsg is the TUI's message for the locked launch's result. A refusal under
// the lock is worded here, from the fresh bead; the snapshot is stale, so it reloads.
func launchMsg(g graphData, b bd.Bead, r launch.Result) launchDoneMsg {
	if r.Outcome.Bead.ID == "" {
		r.Outcome.Bead = b
	}
	fresh := r.Outcome.Bead
	switch {
	case r.Hold != nil:
		return launchDoneMsg{b: fresh, hold: r.Hold, refused: true}
	case r.Refusal != 0:
		m := doneMsg(r.Outcome)
		m.err = errors.New(g.refusalLine(&fresh, launch.Verdict{Refusal: r.Refusal, Holder: r.Holder}))
		return m
	case r.Action == launch.Reattach:
		return launchDoneMsg{b: fresh, already: true}
	}
	return doneMsg(r.Outcome)
}

// doneMsg is the TUI's message for a launch package outcome.
func doneMsg(o launch.Outcome) launchDoneMsg {
	return launchDoneMsg{b: o.Bead, context: o.Context, resume: o.Resume, refused: o.Refused, reload: o.Reload, published: o.Published, branch: o.Branch, err: o.Err, busy: o.Busy}
}

// launchDone handles a start/resume outcome: attach on success only if this launch
// still holds the attach slot; a b start, or an enter displaced from the slot, only
// names itself and reloads (ADR 0100, ADR 0107 §6). A start git refused because a
// listed worktree holds the branch goes to onBusy. The in-flight mark clears on
// every outcome. A success that lands under a dialog only reloads, rather than
// switching away from the open prompt.
func (m Model) launchDone(msg launchDoneMsg) (tea.Model, tea.Cmd) {
	m.launching = maps.Clone(m.launching)
	delete(m.launching, msg.b.ID)
	if msg.err == nil {
		m.launched = maps.Clone(m.launched)
		if m.launched == nil {
			m.launched = map[string]time.Time{}
		}
		m.launched[msg.b.ID] = time.Now()
	}
	slot := m.attachTo == msg.b.ID
	if slot {
		m.attachTo = ""
	}
	switch {
	case msg.published: // no session was started: nothing to attach
		m.setStatus("published " + cmp.Or(msg.b.Title, msg.b.ID) + "'s drafts")
		return m, m.load()
	case msg.hold != nil: // a hold the snapshot missed: confirm, launch nothing
		if len(m.modals) > 0 { // never stack it on a dialog the human is answering
			m.setStatus(msg.b.ID + " is blocked or paused — not launched")
			return m, m.load()
		}
		h := msg.hold
		pause := pauseLineOf(msg.b, h.PausedAncestor)
		blockers := make([]*bd.Bead, len(h.Blockers))
		for i := range h.Blockers {
			blockers[i] = &h.Blockers[i]
		}
		next := m.holdDialog(msg.b, msg.bg, msg.in, blockers, pause, "", h.Blocked, h.Paused())
		return next, m.load()
	case msg.already && (msg.bg || len(m.modals) > 0 || !slot):
		m.setStatus("already running — enter attaches")
		return m, m.load()
	case msg.already:
		m.setStatus("")
		return m.attach(msg.b.ID)
	case msg.err == nil && len(m.modals) > 0:
		m.setStatus("started " + cmp.Or(msg.b.Title, msg.b.ID) + " — enter attaches")
		return m, m.load()
	case msg.err == nil && !slot:
		s := "started " + cmp.Or(msg.b.Title, msg.b.ID) + " — enter attaches"
		if !msg.bg {
			s += " (downgraded: a later enter took the attach)"
		}
		m.setStatus(s)
		return m, m.load()
	case msg.err == nil:
		m.setStatus("")
		return m.attach(msg.b.ID)
	case msg.refused: // nothing ran, nothing changed: no reload, unless the snapshot was stale
		m.setStatus(msg.err.Error())
		if msg.reload {
			return m, m.load()
		}
		return m, nil
	case msg.resume:
		s := "resume: " + msg.err.Error()
		if fresh, ferr := readSessions(); ferr == nil && fresh[msg.b.ID].State == session.Exited {
			s += " — x drops it"
		}
		m.setStatus(s)
		return m, m.load()
	}
	if msg.busy != nil {
		return m.onBusy(msg, msg.busy.Path)
	}
	m.setStatus(launchFailed(msg.b, msg.err))
	return m, nil
}

// attach switches this terminal's client to id's session (ADR 0065 §1); it reloads
// either way: the session may have just been started or resumed.
func (m Model) attach(id string) (tea.Model, tea.Cmd) {
	if err := switchSession(id); err != nil {
		m.setStatus("attach: " + err.Error())
	}
	return m, m.load()
}

// onBusy answers a fresh launch git refused as busy (ADR 0041 §2–3): an orphaned
// worktree holding the bead's branch opens the orphan dialog; any other holder
// keeps the busy status, naming the holding bead where one is known. Any read that
// fails keeps the plain busy status, never a dialog on a guess.
func (m Model) onBusy(msg launchDoneMsg, wt string) (tea.Model, tea.Cmd) {
	b := msg.b
	busy := func(holder string) (tea.Model, tea.Cmd) {
		m.setStatus(b.ID + ": " + string(b.Kind) + " branch busy — held by " + holder + ", retry")
		return m, nil
	}
	bz := msg.busy // the launch classified it; a caller with only the path classifies here
	if bz == nil {
		c := launch.Classify(launchIO(), wt, msg.branch)
		bz = &c
	}
	switch bz.Holder {
	case launch.HolderAFK:
		return busy(bz.Bead + "'s AFK effort")
	case launch.HolderSession:
		return busy(bz.Bead + "'s session")
	}
	for id := range m.launching { // a tree an in-flight launch is still building is never an orphan (ADR 0107 §5)
		if o, ok := m.pinned(id); ok {
			if d, err := route.Route(o); err == nil && !d.Reads && d.Branch == bz.Branch {
				return busy(id + "'s launch")
			}
		}
	}
	if bz.Holder != launch.HolderOrphan {
		return busy("another session")
	}
	if len(m.modals) > 0 { // never stack the orphan dialog on one the human is answering
		return busy("an orphaned worktree " + wt)
	}
	bg := msg.bg
	return m.push(promptDialog("Drop orphaned worktree?", func(w int) []string { return []string{confirmOrphanPrompt(b.Title, wt, w)} }, b.ID,
		func(m Model, d dialog) (Model, tea.Cmd) {
			cur, ok := m.pinned(d.id)
			if !ok {
				m.setStatus("launch cancelled: " + d.id + " no longer available")
				return m, nil
			}
			return into(m.launchWith(cur, bg, launch.Inputs{AllowHold: msg.in.AllowHold, DropOrphan: true, Takeover: msg.in.Takeover})) // the shared drop re-reads under the lock
		})), nil
}

// dropKey is x: a session drops, a live AFK effort aborts, a dead one recovers,
// each behind a dialog (ADR 0142 §7).
func (m Model) dropKey(g graphData, b bd.Bead) (tea.Model, tea.Cmd) {
	if why := g.busyWhy(&b); why != "" { // never drop mid-start/resume or mid-close, nor stack on a write (ADR 0107 §2, ADR 0108 §5)
		m.setStatus(why)
		return m, nil
	}
	if b.Kind == contract.KindCheckup && !m.sessions[b.ID].Has() {
		return m.discussionDrop(b)
	}
	switch g.xLabel(&b) {
	case "drop":
		s := m.sessions[b.ID]
		sess := s.Session
		drop := func(m Model, d dialog) (Model, tea.Cmd) { return into(m.drop(d.id, sess)) }
		if s.Armed() { // x finishes or drops an armed session; unarmed stays drop-only
			d := promptDialog("Finish session?", func(w int) []string { return []string{confirmFinishPrompt(b.Title, w)} }, b.ID,
				func(m Model, d dialog) (Model, tea.Cmd) { return into(m.finish(d.id)) })
			d.alt = drop
			return m.push(d), nil
		}
		return m.push(promptDialog("Drop session?", func(w int) []string { return []string{confirmDropPrompt(b.Title, w)} }, b.ID,
			drop)), nil
	case "abort":
		return m.push(promptDialog("Abort effort?", func(w int) []string { return []string{confirmAbortPrompt(b.Title, w)} }, b.ID,
			func(m Model, d dialog) (Model, tea.Cmd) {
				id := d.id
				return into(m.startAct(id, "aborting", func() writeDoneMsg {
					pids, held, err := abortEffort(id, "tui")
					return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) { return m.abortDone(id, pids, held, err) }}
				}))
			})), nil
	case "recover":
		return m.openRecover(g, b)
	case "release":
		return m.openRelease(b)
	}
	if why := g.branchWhy(&b); why != "" && strandable(&b) {
		m.setStatus(why)
		return m, nil
	}
	if strandable(&b) && bd.ClaimedElsewhere(b.Assignee) { // restsClaimed kinds read differently on purpose (D6): x has nothing to offer there
		m.setStatus(g.claimLine(&b))
		return m, nil
	}
	if loop.IsActiveAFKEffort(b) && bd.ClaimedElsewhere(b.Assignee) { // an AFK effort another actor holds: same line, recover-worded
		m.setStatus(g.holderLine(&b, "recover"))
		return m, nil
	}
	if b.Kind == contract.KindInitiative { // a container with no effort (Spec D10)
		m.setStatus(b.ID + " is an Initiative — it has no effort to abort; cancel or withdraw it with mugicrew initiative")
	} else {
		m.setStatus(b.ID + ": no session to drop, effort to abort or leftover to recover")
	}
	return m, nil
}

// drop kills id's session and releases its claim, off the event loop; the shared drop
// (launch.Drop) re-reads the bead and session under the launch lock so a refresh
// mid-dialog can't retarget y.
func (m Model) drop(id, sess string) (tea.Model, tea.Cmd) {
	if _, ok := m.pinned(id); !ok {
		m.setStatus("drop cancelled: " + id + " is no longer listed")
		return m, m.load() // like dropRun's DropBeadMissing: the list is stale
	}
	return m.startAct(id, "dropping", func() writeDoneMsg {
		status, reload := dropRun(id, sess)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			m.setStatus(status)
			if !reload {
				return m, nil
			}
			return m, m.load()
		}}
	})
}

// finish pulls id's Auto-exit deadline forward off the event loop; hitl-run's clock
// then runs the normal close. The bead is re-read so a refresh mid-dialog can't
// retarget y; a session that disarmed meanwhile is left alone.
func (m Model) finish(id string) (tea.Model, tea.Cmd) {
	p, ok := m.pinned(id)
	if !ok {
		m.setStatus("finish cancelled: " + id + " is no longer listed")
		return m, nil
	}
	return m.startAct(id, "finishing", func() writeDoneMsg {
		r, err := launch.Finish(finishIO(), p.ID)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			switch {
			case err != nil:
				m.setStatus("finish: " + err.Error())
				return m, nil
			case r.Refusal == launch.FinishLockBusy:
				m.setStatus("finish: " + id + "'s launch lock is held (" + r.LockFile + ") — not finished")
				return m, nil
			case r.Refusal == launch.FinishBeadMissing:
				m.setStatus("finish cancelled: " + id + " is no longer listed")
				return m, nil
			case r.Refusal == launch.FinishNoSession:
				m.setStatus(id + " is no longer armed — not finished (x again to drop)")
			case !r.Finished: // unarmed or disarmed in the window
				m.setStatus(id + " is no longer armed — not finished (x again to drop)")
			default:
				m.setStatus("finishing " + id + "'s session")
			}
			return m, m.load()
		}}
	})
}

// abortDone is the abort write's done closure: the signalled pids, paused only, or
// the error (a kill error keeps what was signalled), then a reload.
func (m Model) abortDone(id string, signalled []int, held bool, err error) (tea.Model, tea.Cmd) {
	pids := dispatch.FormatPids(signalled)
	switch {
	case err != nil && pids != "":
		m.setStatus("abort: " + err.Error() + " (signalled " + pids + ")")
	case err != nil:
		m.setStatus("abort: " + err.Error())
	case pids != "":
		m.setStatus("aborted " + id + ": signalled " + pids)
	default:
		m.setStatus("aborted " + id + ": " + dispatch.AbortNote(held))
	}
	return m, m.load()
}

// openRecover reads the inventory and verdict now, under the bead's pending key (a
// pure read, but the key marks the row busy), so the dialog states what y repairs.
// An ambiguous verdict opens no dialog: the TUI never forces (ADR 0127), so Force
// stays unset; a live effort, run-now included, is already caught by recover's argv
// scan and flock read first.
func (m Model) openRecover(g graphData, b bd.Bead) (tea.Model, tea.Cmd) {
	id := b.ID
	return m.startWrite(id, "checking", func() writeDoneMsg {
		inv, v, err := assessRecover(id, chopper.Opts{})
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			var rf *chopper.Refused
			switch {
			case errors.As(err, &rf) && rf.Verdict == chopper.Ambiguous:
				m.setStatus(err.Error() + "; the TUI never forces: check pgrep -a claude and your own shells, then run mugicrew recover --force " + id)
			case err != nil:
				m.setStatus("recover: " + err.Error())
			case v == "":
				msg := id + ": nothing to recover"
				if h := inv.HeldHint(); h != "" {
					msg += "; " + h
				}
				m.setStatus(msg)
			case len(m.modals) > 0: // a dialog opened meanwhile keeps the keys
				m.setStatus(id + ": recover read done; press x again")
			default:
				orphan := m.orphans[id]
				return m.push(promptDialog("Recover?", func(w int) []string { return []string{confirmRecoverPrompt(b.Title, v, inv, orphan, w)} }, id,
					func(m Model, d dialog) (Model, tea.Cmd) {
						if inv.Files == 0 {
							return into(m.recoverRun(d.id, false))
						}
						// A dirty tree is discarded only after a second yes.
						return m.push(confirmDialog("Discard changes?", []string{confirmDiscardPrompt(inv)}, d.id,
							func(m Model, d dialog) (Model, tea.Cmd) { return into(m.recoverRun(d.id, true)) })), nil
					})), nil
			}
			return m, nil
		}}
	})
}

// openRelease is x on another Device's no-session Signal or Initiative claim: the press-time
// assessment, off the event loop, then a y/N naming its leftovers; y runs the refereed release
// (Spec mc-wuaek.26 D5). Nothing is written before y, and a lost release changes nothing.
func (m Model) openRelease(b bd.Bead) (tea.Model, tea.Cmd) {
	id := b.ID
	return m.startWrite(id, "checking", func() writeDoneMsg {
		a, err := assessRelease(id)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			switch {
			case err != nil:
				m.setStatus("release: " + err.Error())
			case a == nil:
				m.setStatus(id + ": nothing to release")
			case !a.Offer:
				m.setStatus(a.Refusal)
			case len(m.modals) > 0: // a dialog opened meanwhile keeps the keys
				m.setStatus(id + ": release read done; press x again")
			default:
				return m.push(confirmDialog("Release claim?", a.Confirmation(), id,
					func(m Model, d dialog) (Model, tea.Cmd) { return into(m.releaseRun(d.id, a)) })), nil
			}
			return m, nil
		}}
	})
}

// releaseRun is the confirmed release, off the event loop: the refereed release and its
// won-release follow-up, then a reload.
func (m Model) releaseRun(id string, a *chopper.ReleaseAssessment) (tea.Model, tea.Cmd) {
	return m.startAct(id, "releasing", func() writeDoneMsg {
		r, err := releaseAssessed(a)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			var rf *chopper.Refused
			switch {
			case errors.As(err, &rf):
				m.setStatus(rf.Reason) // lost or held: nothing changed
				return m, nil
			case err != nil:
				m.setStatus("release: " + err.Error()) // won; a re-run rolls the follow-up forward
			default:
				m.setStatus("released " + id + ": " + strings.Join(r.Lines, "; "))
			}
			return m, m.load()
		}}
	})
}

// recoverRun is the confirmed recover, off the event loop. ponytail: Discard isn't
// bound to the confirmed file count; the verdict re-checked inside means no writer
// is left to grow it.
func (m Model) recoverRun(id string, discard bool) (tea.Model, tea.Cmd) {
	return m.startAct(id, "recovering", func() writeDoneMsg {
		// Never forced (ADR 0127).
		r, err := recoverBead(id, chopper.Opts{Discard: discard}) // liveness re-checked inside
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) { return m.recoverDone(id, r, err) }}
	})
}

// recoverDone shows what a recover did, or why it refused or failed, then reloads:
// a refusal or failure past the fence leaves paused:recovering to show.
func (m Model) recoverDone(id string, r chopper.Report, err error) (tea.Model, tea.Cmd) {
	switch {
	case err != nil:
		m.setStatus("recover: " + err.Error())
	case r.Verdict == "":
		msg := id + ": nothing to recover"
		if r.Held != "" {
			msg += "; " + r.Held
		}
		m.setStatus(msg)
	default:
		s := "recovered " + id + ": " + strings.Join(r.Lines, "; ")
		if len(r.Remaining) > 0 {
			s += "; still paused " + strings.Join(r.Remaining, ", ")
		}
		if r.Held != "" {
			s += "; " + r.Held
		}
		m.setStatus(s)
	}
	return m, m.load()
}

// runNow is enter on an AFK row: dispatch a ready AFK bead's owner effort through the same entry point
// the loop uses, in the background. Eligibility is the loop's parity contract, so a
// human can't force work through a side door; the one exception (which the loop lacks) is a bead with open
// blockers, whose confirmed y lets it skip the ready-frontier test (ADR 0142 §7); the CLI's run-now
// reaches it with --allow-blocked.
func (m Model) runNow(g graphData, b bd.Bead) (tea.Model, tea.Cmd) {
	if b.Kind == contract.KindInitiative { // an Initiative has no effort to run (Spec D7)
		m.setStatus(runnow.InitiativeRefusal(b.ID))
		return m, nil
	}
	if why := g.runNowWhy(&b); why != "" {
		m.setStatus(why)
		return m, nil
	}
	if v := g.eligibility(&b); v.Cause == loop.CauseBehindMainline {
		return m.push(promptDialog("Run behind-mainline bead now?", func(w int) []string { return []string{fitTitle(behindMainlinePromptFmt, b.Title, w)} }, b.ID,
			func(m Model, d dialog) (Model, tea.Cmd) {
				cur, ok := m.pinned(d.id)
				if !ok {
					m.setStatus("run cancelled: " + d.id + " no longer available")
					return m, nil
				}
				return into(m.runNowGo(cur, true))
			})), nil
	} else if v.Cause == loop.CauseBlocked {
		blockers := make([]*bd.Bead, len(v.Holders))
		for i := range v.Holders {
			blockers[i] = &v.Holders[i].Bead
		}
		return m.push(promptDialog("Run blocked bead now?", func(w int) []string { return []string{confirmBlockedPrompt("run", b.Title, blockers, w)} }, b.ID,
			func(m Model, d dialog) (Model, tea.Cmd) {
				cur, ok := m.pinned(d.id)
				if !ok {
					m.setStatus("run cancelled: " + d.id + " no longer available")
					return m, nil
				}
				return into(m.runNowGo(cur, true))
			})), nil
	}
	return m.runNowGo(b, false)
}

// transcript is t: open, focus or reuse the Watch pane on the bead's transcript view
// (ADR 0249). The tmux call runs off the event loop; the TUI checks no session, the
// pane itself says "no sessions recorded".
func (m Model) transcript(id string) (tea.Model, tea.Cmd) {
	return m.startAct(id, "opening transcript of", func() writeDoneMsg {
		err := watchRun(id)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			if err != nil {
				m.setStatus("transcript: " + err.Error())
			} else {
				m.setStatus("transcript " + id)
			}
			return m, nil
		}}
	})
}

// runNowGo runs the reads, eligibility, pool check, claim and host spawn in one Cmd under the
// bead's pending key (ADR 0098 §6): a second enter, or any other write, on it is refused.
func (m Model) runNowGo(bead bd.Bead, force bool) (tea.Model, tea.Cmd) {
	crews, ctx := m.crew, m.ctx
	return m.startAct(bead.ID, "dispatching", func() writeDoneMsg {
		res := runnow.Run(runNowIO(), ctx, bead, crews, force)
		status, r := res.Status, res.Effort
		if res.Claimed() { // claimed: hand the effort to a detached host (ADR 0330)
			cmd, outPath, err := spawnRunHost(r)
			return writeDoneMsg{bead.ID, func(m Model) (tea.Model, tea.Cmd) {
				if err != nil {
					m.setStatus("run " + bead.ID + " failed to start: " + err.Error())
					return m, nil
				}
				return m, waitRunHost(bead.ID, cmd, outPath)
			}}
		}
		return writeDoneMsg{bead.ID, func(m Model) (tea.Model, tea.Cmd) {
			m.setStatus(status)
			return m, nil
		}}
	})
}

// togglePause is p, the bare manual pause (ADR 0057 §6): no paused:manual → add it,
// paused:manual → lift it, closed → refused; foreign-hold is never touched. No
// dialog (p reverses it). The status suffix is composed from the bead as seen at
// press time.
func (m Model) togglePause(g graphData, b bd.Bead) (tea.Model, tea.Cmd) {
	anc := ""
	if bd.PausedBy(b, bd.PausedManual) {
		anc = g.inheritedPause(&b)
	}
	d := bd.DecidePause(b, anc, bd.PauseToggle)
	if d.Refused != "" {
		m.setStatus(d.Refused)
		return m, nil
	}
	id, verb, doing, write, done, why := b.ID, "pause", "pausing", bd.Pause, "paused "+b.ID, d.Suffix
	if d.Unpause {
		verb, doing, write, done = "unpause", "unpausing", bd.Unpause, "unpaused "+b.ID
	}
	return m.startAct(id, doing, func() writeDoneMsg {
		err := write(id, bd.PausedManual)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			return m.doneOrErr(verb, done+why, err)
		}}
	})
}

// prioFlashFor is how long a no-op +/- flashes the drawer's "dispatches as" line.
const prioFlashFor = 1500 * time.Millisecond

// prioFlashMsg ends id's flash.
// Only the latest press's message (seq) ends the flash.
type prioFlashMsg struct {
	id  string
	seq int
}

// minPriority and maxPriority are the bounds bumpPriority stops at: P0 (highest) and P4.
const minPriority, maxPriority = 0, 4

// bumpPriority moves b's priority by d (-1 raises, +1 lowers) with one background
// SetField of the priority, an accepted race that never waits behind a land (ADR 0438 §2),
// then reloads (ADR 0098 §4). Past P0/P4 or on a closed bead nothing is written and the
// status says why.
func (m Model) bumpPriority(b bd.Bead, d int) (tea.Model, tea.Cmd) {
	if b.Status == "closed" {
		m.setStatus(b.Title + " is closed — priority unchanged")
		return m, nil
	}
	p := b.Priority + d
	if p < minPriority || p > maxPriority {
		m.setStatus(fmt.Sprintf("%s is already P%d", b.ID, b.Priority))
		return m, nil
	}
	id := b.ID
	return m.startAct(id, "updating", func() writeDoneMsg {
		err := bd.SetField(id, bd.Priority, strconv.Itoa(p), bd.AcceptedRace("0438", "2: priority bump"))
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			// Echo on the bead as it is now, so a press before the reload steps from p.
			echo := fmt.Sprintf("%s → P%d", id, p)
			var flash tea.Cmd
			if i := beadIndex(m.beads, id); err == nil && i >= 0 {
				before, _ := m.gateData().effectivePriority(&m.beads[i])
				m.beads = slices.Clone(m.beads)
				m.beads[i].Priority = p
				g := m.gateData()
				if eff, src := g.effectivePriority(&m.beads[i]); eff == before && src != "" {
					echo += fmt.Sprintf("; still dispatches as P%d %s", eff, g.inheritSource(src))
					m.prioFlash, m.prioFlashSeq = id, m.prioFlashSeq+1
					seq := m.prioFlashSeq
					flash = timerCmd(prioFlashFor, func(time.Time) tea.Msg { return prioFlashMsg{id, seq} })
				}
			}
			next, cmd := m.doneOrErr("priority", echo, err)
			return next, tea.Batch(cmd, flash)
		}}
	})
}

// The dialogs' wording: the title cut to what the width leaves.
const (
	minPromptTitle          = 6
	behindMainlinePromptFmt = `"%s" runs on a checkpoint branch behind mainline (it may lack a blocker's code) — run anyway?`
	markedBlockedFmt        = `"%s" is marked blocked (no open deps) — %s anyway?`
	blockedByFmt            = `%s "%s" anyway? blocked by: `
	dropPromptFmt           = `drop "%s"? kills the session and discards uncommitted changes in its worktree`
	finishPromptFmt         = `finish "%s"?  y finish (clean exit, publishes) · d drop (discards) · n cancel`
	abortPromptFmt          = `abort "%s"? pauses it (paused:manual) and SIGTERMs its running effort`
	recoverPromptFmt        = `recover "%s"? %s; leftovers: %s`
	orphanPromptFmt         = `"%s": branch held by an orphaned worktree %s (crashed session) — drop it and launch?`
)

// confirmBlockedPrompt names the open blockers by truncated title, as many as fit
// in w columns, the rest as +N; with none the bead is status=blocked by hand.
func confirmBlockedPrompt(verb, title string, blockers []*bd.Bead, w int) string {
	if len(blockers) == 0 {
		return fitTitle(markedBlockedFmt, title, w, verb)
	}
	room := (w - lipgloss.Width(fmt.Sprintf(blockedByFmt, verb, ""))) / 2
	titles := make([]string, len(blockers))
	for i, b := range blockers {
		titles[i] = b.Title
	}
	return foldTitles(fmt.Sprintf(blockedByFmt, verb, trunc(title, max(minPromptTitle, room))), titles, "", w)
}

func confirmDropPrompt(title string, w int) string   { return fitTitle(dropPromptFmt, title, w) }
func confirmFinishPrompt(title string, w int) string { return fitTitle(finishPromptFmt, title, w) }
func confirmAbortPrompt(title string, w int) string  { return fitTitle(abortPromptFmt, title, w) }

func confirmRecoverPrompt(title, verdict string, inv chopper.Inventory, orphan bool, w int) string {
	return fitTitle(recoverPromptFmt, title, w, verdict, chopper.Leftovers(inv, orphan))
}

// confirmDiscardPrompt is recover's second dialog on a dirty tree: the file count y loses.
func confirmDiscardPrompt(inv chopper.Inventory) string {
	return fmt.Sprintf("discard %d changed files in %s? recover drops them with the tree", inv.Files, inv.Tree)
}

// confirmOrphanPrompt never cuts the path: it is what the human is asked to discard.
func confirmOrphanPrompt(title, wt string, w int) string {
	return fitTitle(orphanPromptFmt, title, w, wt)
}

// fitTitle renders a prompt format whose first %s is the title, cut to the w columns
// the rest of the wording leaves (never below minPromptTitle).
func fitTitle(format, title string, w int, rest ...any) string {
	room := w - lipgloss.Width(fmt.Sprintf(format, append([]any{""}, rest...)...))
	return fmt.Sprintf(format, append([]any{trunc(title, max(minPromptTitle, room))}, rest...)...)
}

// initRow is the Initiative whose own header row the cursor rests on, on the tabs
// whose header rows carry no bead; nil elsewhere. X cancels it.
func (m Model) initRow() *bd.Bead {
	if m.focus.id != "" {
		return nil
	}
	switch t := m.tabAt(m.tab).(type) {
	case ideaTab:
		return t.cursor().init
	case defogTab:
		if r, _ := t.selRow(); r.kind == dHead {
			return r.init
		}
	case execTab:
		if r, _ := t.selRow(); r.kind == eSec {
			return r.init
		}
	}
	return nil
}
