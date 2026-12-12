package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/browser"
	"jayulabs.org/mugicrew/git"
)

var keyOpenMR = verbKey("w", "open MR")

// browserCmds are the launch candidates for url (see browser.Cmds). A var so tests assert argv without running it.
var browserCmds = browser.Cmds

// runDetached runs c to completion without touching the terminal. A var so tests run nothing.
var runDetached = browser.RunDetached

// browserDoneMsg is a launch's outcome: err is nil when a candidate ran clean, else the
// last failure (noBrowserErr when there was none).
type browserDoneMsg struct {
	url, ref string
	err      error
}

type noBrowserErr struct{}

func (noBrowserErr) Error() string { return "no browser candidate" }

// openMRRow is w on a Merge Requests row of either tab not yet moved onto the router: Watch w
// and the container cp it waits on name the MR, then openMR launches it. The contract Build removes it.
func (m Model) openMRRow(w, cp *bd.Bead) (tea.Model, tea.Cmd) {
	ref := "its MR"
	if path, iid := git.RecordedMRPath(w.Description); iid != 0 {
		ctxName := ""
		if path != "" && cp != nil {
			ctxName = bd.ContextOf(*cp)
		}
		ref = git.MRRef(ctxName, iid)
	}
	return m.openMR(w, ref)
}

// openMRBead is w on a bead row: the bead's own MR link: line names the MR (the context
// only for the nested body form, resolved from the bead's parent), then openMR launches it.
func (m Model) openMRBead(b *bd.Bead) (tea.Model, tea.Cmd) {
	ref := b.ID
	if path, iid := git.RecordedMRPath(b.Description); iid != 0 {
		ctxName := ""
		if p := beadIndex(m.beads, b.Parent); path != "" && p >= 0 {
			ctxName = bd.ContextOf(m.beads[p])
		}
		ref = git.MRRef(ctxName, iid)
	}
	return m.openMR(b, ref)
}

// openMR is w on a bead row: the TUI stays up while the browser launches.
func (m Model) openMR(w *bd.Bead, ref string) (tea.Model, tea.Cmd) {
	url := git.RecordedMRLink(w.Description)
	if url == "" {
		m.setStatus("no link yet on " + ref + " — nothing to open (a Watch's link waits on Jinbe's backfill)")
		return m, nil
	}
	return m, func() tea.Msg {
		var err error = noBrowserErr{}
		for _, c := range browserCmds(url) {
			if err = runDetached(c); err == nil {
				break
			}
		}
		return browserDoneMsg{url: url, ref: ref, err: err}
	}
}

// browserDone says what the launch did; a failure copies the URL over OSC 52.
func (m Model) browserDone(msg browserDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		m.setStatus("opened " + msg.ref + " in browser")
		return m, nil
	}
	m.setStatus("couldn't open a browser; copied " + msg.ref + "'s link")
	return m, func() tea.Msg { copyWriter(msg.url); return nil }
}
