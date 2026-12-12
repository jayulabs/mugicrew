package tui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

var (
	keySessions      = key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "sessions"))
	keySessionsClose = key.NewBinding(key.WithKeys("esc", "S"), key.WithHelp("esc/S", "close"))
	keySessAttach    = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "attach/resume"))
	keySessAbort     = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "abort"))
)

// sessRow is one Sessions modal row: its bead, whether it waits on the human, when it
// started, and the state word drawn.
type sessRow struct {
	waiting bool
	start   time.Time
	state   string
	session string // the tmux session's own name, which swaps a bead id's dots
	b       bd.Bead
}

// hitlSessionRows derives the HITL rows from plain inputs, the one function the Sessions
// modal and `mugicrew session list` both read: every alive or exited detached session not
// closing (a closed bead only when alive: done, ADR 0067 §4); AFK efforts have no session
// and are left out. The waiting ones come first, ordered by waitSince (when each wait was
// first seen; a row with none falls back to its start time), then the rest newest first.
func hitlSessionRows(beads []bd.Bead, sessions map[string]session.Info, waitSince map[string]time.Time) []sessRow {
	var rows []sessRow
	for _, b := range beads {
		s := sessions[b.ID]
		closed := b.Status == "closed"
		// a closed bead keeps its row only as a done session (alive, waiting on /exit)
		if !s.Has() || (closed && s.State != session.Alive) || (s.State == session.Alive && s.Closing) {
			continue
		}
		r := sessRow{b: b, start: cmp.Or(b.Started, b.Created), state: "working", session: s.Session}
		switch w := humanWait(s, closed); {
		case closed:
			r.state = doneLook.word
		case s.State == session.Exited:
			r.state = "exited"
		case w == session.WaitTurn:
			r.state, r.waiting = "your turn", true
		case w == session.WaitAsk:
			r.state, r.waiting = "needs approval", true
		}
		rows = append(rows, r)
	}
	slices.SortStableFunc(rows, func(a, b sessRow) int {
		if a.waiting != b.waiting {
			if a.waiting {
				return -1
			}
			return 1
		}
		if a.waiting {
			return cmp.Or(waitSince[a.b.ID], a.start).Compare(cmp.Or(waitSince[b.b.ID], b.start))
		}
		return b.start.Compare(a.start)
	})
	return rows
}

// sessionRows derives the modal's rows from the live snapshot: the shared HITL rows, and
// the AFK efforts (alive, no detached session), newest claim first.
func (m Model) sessionRows() (hitl, afk []sessRow) {
	g := m.gateData()
	for _, b := range m.beads {
		if !m.sessions[b.ID].Has() && g.liveOf(&b) == alive {
			afk = append(afk, sessRow{b: b, start: cmp.Or(b.Started, b.Created), state: "running"})
		}
	}
	slices.SortStableFunc(afk, func(a, b sessRow) int { return b.start.Compare(a.start) })
	return hitlSessionRows(m.beads, m.sessions, m.waitSince), afk
}

// sessionItems are the rows' drawn lines: the bead in SBRN (no dot slot, kind column
// padded to the widest tag, as Recents) then the dim extras · <state> · <age>.
func (m Model) sessionItems(rows []sessRow) []string {
	g, inner, tagW := m.gateData(), m.pickerInner(), 0
	for _, r := range rows {
		tagW = max(tagW, lipgloss.Width(kindTag(&r.b)))
	}
	items := make([]string, len(rows))
	for i, r := range rows {
		tail := fmt.Sprintf(" · %s · %s", r.state, HumanAge(r.start))
		fixed := lipgloss.Width(g.sbrn(&r.b, "", false, tagW))
		title := ansi.Truncate(r.b.Title, max(inner-fixed-ansi.StringWidth(tail), 1), "…")
		items[i] = g.sbrn(&r.b, title, false, tagW) + dimSt.Render(tail)
	}
	return items
}

// sessionEnter is enter on a row: an AFK row takes the tab's run-now refusal, any
// other the tab rows' attach/resume path, on the bead the highlight was pinned to (d.id),
// not whatever index a refresh moved there.
func sessionEnter(m Model, d dialog) (Model, tea.Cmd) {
	b, ok := m.pinned(d.id)
	if !ok {
		m.setStatus("session " + d.id + " no longer listed")
		return m, nil
	}
	g := m.gateData()
	if g.launches(&b) {
		return into(m.launchAs(g, b, false))
	}
	return into(m.runNow(g, b))
}

// sessionsDialog is the modal over rows, the highlight on session id; when that session
// left, on the row now at cur (clamped).
func (m Model) sessionsDialog(hitl, afk []sessRow, id string, cur int) dialog {
	rows := slices.Concat(hitl, afk)
	d := pickerDialog("Sessions", m.sessionItems(rows), "", sessionEnter)
	d.sessions, d.shut = true, keySessionsClose
	// x keeps the modal under the y/n dialog: dropAct runs after the pop, so put it back
	d.dropAct = func(m Model, d dialog) (Model, tea.Cmd) { return into(m.push(d).sessionsDrop(d.id)) }
	if len(rows) == 0 {
		d.body = []string{"no sessions"}
		return d
	}
	d.heads, d.afkAt = map[int]string{}, len(hitl)
	if len(hitl) > 0 {
		d.heads[0] = "HITL"
	}
	if len(afk) > 0 {
		d.heads[len(hitl)] = "AFK"
	}
	d.ids = make([]string, len(rows))
	for i, r := range rows {
		d.ids[i] = r.b.ID
	}
	d.cur = slices.Index(d.ids, id)
	if d.cur < 0 {
		d.cur = min(cur, len(rows)-1)
	}
	d.id = d.ids[d.cur]
	return d
}

// sessionsOpen is S: the Sessions modal over the frame; a second S pops it.
func (m Model) sessionsOpen() (tea.Model, tea.Cmd) {
	if n := len(m.modals); n > 0 && m.modals[n-1].sessions {
		return m.pop(), nil
	}
	hitl, afk := m.sessionRows()
	return m.push(m.sessionsDialog(hitl, afk, "", 0)), nil
}

// sessionsSync re-derives every Sessions modal in the stack after a refresh, not only the
// top one (the drop dialog can sit over it): the highlight stays on its session, or clamps
// when that session left.
func (m Model) sessionsSync() Model {
	hitl, afk := m.sessionRows()
	m.modals = slices.Clone(m.modals)
	for i, d := range m.modals {
		if d.sessions {
			nd := m.sessionsDialog(hitl, afk, d.id, d.cur)
			nd.top = d.top // the refresh keeps the window the human is looking at
			m.modals[i] = m.settled(nd)
		}
	}
	return m
}

// sessionsDrop is x: the highlighted session, pinned by bead id, drops through the same
// y/n dialog its tab (or the D modal, for a discussion) raises.
func (m Model) sessionsDrop(id string) (tea.Model, tea.Cmd) {
	b, ok := m.pinned(id)
	if !ok {
		m.setStatus("session " + id + " no longer listed")
		return m, nil
	}
	if b.Kind == contract.KindDiscussion {
		return m.discussionDrop(b)
	}
	return m.dropKey(m.gateData(), b)
}

// SessionRow is one HITL session as `mugicrew session list` prints it: the Sessions modal's
// row, its bead, state word, waiting bit and start time.
type SessionRow struct {
	Bead    bd.Bead
	Session string // the tmux session's name
	State   string
	Waiting bool
	Start   time.Time
	Pane    string // the agent pane's tmux id; "" when the row has no live session
}

// SessionRows reads the beads and sessions afresh and returns the Sessions modal's HITL
// rows through the modal's own row function. The CLI has no record of when a wait began, so
// the waiting rows order by start time. A failed read is an error and no rows.
func SessionRows() ([]SessionRow, error) {
	beads, err := defaultBeadSet()
	if err != nil {
		return nil, err
	}
	sessions, err := readSessions()
	if err != nil {
		return nil, fmt.Errorf("read sessions: %w", err)
	}
	beads, err = withSessionBeads(beads, sessions, bd.ListByID)
	if err != nil {
		return nil, err
	}
	rows := hitlSessionRows(beads, sessions, nil)
	out := make([]SessionRow, len(rows))
	for i, r := range rows {
		out[i] = SessionRow{Bead: r.b, Session: r.session, State: r.state, Waiting: r.waiting, Start: r.start, Pane: sessions[r.b.ID].Pane}
	}
	return out, nil
}

// withSessionBeads adds to beads each session's bead the set lacks (a closed bead outside the
// default set, whose session is still alive: done), read by id through read, the way the
// TUI's load reads its claimed extras; event beads are dropped as defaultBeadSet drops them.
func withSessionBeads(beads []bd.Bead, sessions map[string]session.Info, read func([]string) ([]bd.Bead, error)) ([]bd.Bead, error) {
	have := make(map[string]bool, len(beads))
	for _, b := range beads {
		have[b.ID] = true
	}
	var need []string
	for id, s := range sessions {
		if s.Has() && !have[id] {
			need = append(need, id)
		}
	}
	if len(need) == 0 {
		return beads, nil
	}
	slices.Sort(need)
	got, err := read(need)
	if err != nil {
		return nil, fmt.Errorf("read session beads: %w", err)
	}
	out := slices.Clone(beads)
	for _, b := range got {
		if !b.Event && !have[b.ID] {
			out = append(out, b)
		}
	}
	return out, nil
}
