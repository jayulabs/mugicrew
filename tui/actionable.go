package tui

// The reader behind `mugicrew actionable` (Spec mc-gufqi.11 D1-D3, D5): the Execute tab's
// Actionable rows, got from a fresh strict read and the tab's own actionBands, with no band
// rule re-derived here.

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

// Ref names a container: the Chart, Checkpoint or Initiative a row sits under.
type Ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

// Row is one Actionable row as the verb prints it: the band slice it came from, its state
// word, its tmux session name when it has one and its container, nil when the row is itself
// the container or sits under none.
type Row struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	Band      string  `json:"band"`
	State     string  `json:"state"`
	Session   *string `json:"session"`
	Container *Ref    `json:"container"`
}

// ExecRow is an Execute row: a Row and why it is listed under its Checkpoint (member, gates,
// before land, after land, stranded), nil when its container is nil.
type ExecRow struct {
	Row
	Relation *string `json:"relation"`
}

// IdeaRow is an Ideate row: a Row, and for an Initiative row whether it is drained, so a
// waiting cut session on a drained Initiative is told from one on an undrained Initiative.
// Drained is nil on a Signal row.
type IdeaRow struct {
	Row
	Drained *bool `json:"drained,omitempty"`
}

// MRRow is a Merge Requests row: the MR Watch, its MR ref as the tab prints it (nil when the
// Watch records none), the recorded MR link (nil when none), its Chart or Checkpoint (a closed
// one included) and the tab's status word (nil when the tab prints none). Due and Failing are
// set only when Status is closing out. Not an Actionable row: it has no band or state word.
type MRRow struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	MR        *string `json:"mr"`
	URL       *string `json:"url"`
	Container *Ref    `json:"container"`
	Status    *string `json:"status"`
	Due       *int    `json:"due,omitempty"`
	Failing   *int    `json:"failing,omitempty"`
}

// readLandLog reads the event log's events for the given bead ids, a seam so tests pin it and
// assert it is never read when no MR status needs it.
var readLandLog = func(ids []string) ([]eventlog.Event, error) {
	path, err := eventlog.Resolve()
	if err != nil {
		return nil, err
	}
	return eventlog.ReadWhere(path, math.MaxInt64, ids, func(ev eventlog.Event) bool { return slices.Contains(ids, ev.Bead) })
}

// probeLaunch is the non-blocking launch-lock probe, a seam so tests pin it.
var probeLaunch = launchlock.Probe

// Report is the verb's whole read: every array is non-nil.
type Report struct {
	Actor         string    `json:"actor"`
	LandStrategy  *string   `json:"land_strategy"`
	LandError     *string   `json:"land_error"`
	Ideate        []IdeaRow `json:"ideate"`
	Defog         []Row     `json:"defog"`
	Execute       []ExecRow `json:"execute"`
	MergeRequests []MRRow   `json:"merge_requests"`
}

// defaultBeadSet is the TUI's first-load bead set, read fresh: every unclosed bead plus the
// closed lineage the bands need (bd.DefaultIDs read by id), the fresh open row winning over a
// closed copy, event beads dropped (history, not work: defogCharts and the Initiative arm
// do not guard Event).
func defaultBeadSet() ([]bd.Bead, error) {
	open, err := bd.OpenSet()
	if err != nil {
		return nil, err
	}
	ids, err := bd.DefaultIDs()
	if err != nil {
		return nil, err
	}
	got, err := bd.ListByID(ids)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(open))
	for _, b := range open {
		seen[b.ID] = true
	}
	beads := slices.Clone(open)
	for _, b := range got {
		if !seen[b.ID] {
			beads = append(beads, b)
		}
	}
	return slices.DeleteFunc(beads, func(b bd.Bead) bool { return b.Event }), nil
}

// Actionable reads the Workspace afresh and writes nothing: it never calls recordClient,
// setBars, bd.Ready or loop.Orphans. A failed bd read, a real session read error or a
// degraded actor read is an error and no Report; tmux absent is an empty session table.
func Actionable() (Report, error) {
	beads, err := defaultBeadSet()
	if err != nil {
		return Report{}, err
	}
	stampModes(beads) // without it an Approval reads HITL under auto-approve or gitlab
	ancestors, err := readAncestors(beads)
	if err != nil {
		return Report{}, err
	}
	sessions, err := readSessions()
	if err != nil {
		return Report{}, fmt.Errorf("read sessions: %w", err)
	}
	actor, degraded := bd.Actor() // the cached value the gone test compares against
	if degraded {
		return Report{}, errors.New("the bd actor could not be read (degraded): refusing rows whose gone test ran against an unknown actor")
	}
	// The behind-mainline leg's facts, through the TUI refresh's own readers; unlike its slow
	// tier a failed read is an error here (Spec mc-gufqi.13 FR 10).
	// readRefs also builds the EffortSet, discarded here: the cost is accepted for reader parity.
	_, tips, err := readRefs()
	if err != nil {
		return Report{}, fmt.Errorf("read checkpoint tips: %w", err)
	}
	behind, err := readBehindBeadsStrict(beads)
	if err != nil {
		return Report{}, err
	}
	blockLanded, contains, err := readBehindStrict(beads, behind, tips)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Actor: actor, Ideate: []IdeaRow{}, Defog: []Row{}, Execute: []ExecRow{}, MergeRequests: []MRRow{}}
	g := graphData{beads: beads, idx: newSnapIndex(beads), sessions: sessions, ancestors: ancestors,
		cpTips: tips, behind: behind, blockLanded: blockLanded, contains: contains}
	if name, err := readLandStrategy(); err != nil {
		msg := err.Error()
		rep.LandError, g.landErr = &msg, err
	} else {
		rep.LandStrategy, g.landName = &name, name
	}
	// A bead another launcher is starting (claimed, HITL, no session, launch lock held) is
	// launching, as in a TUI, so every band site drops it (ADR 0458 §2). Only those are probed.
	for i := range beads {
		b := &beads[i]
		if b.Status != "in_progress" || !isHITL(b) || sessions[b.ID].Has() {
			continue
		}
		held, err := probeLaunch(b.ID)
		if err != nil {
			return Report{}, fmt.Errorf("probe launch lock of %s: %w", b.ID, err)
		}
		if held {
			if g.launching == nil {
				g.launching = map[string]bool{}
			}
			g.launching[b.ID] = true
		}
	}
	iw, id, ifr, ip := g.ideaBands()
	for i, rows := range [][]ideaRow{iw, id, ifr, ip} {
		for _, r := range rows {
			rep.Ideate = append(rep.Ideate, g.ideaRowOf(bandNames[i], r))
		}
	}
	dw, dd, df, dp := g.defogBands()
	for i, rows := range [][]dRow{dw, dd, df, dp} {
		for _, r := range rows {
			rep.Defog = append(rep.Defog, g.leafRow(bandNames[i], r.b, r.chart))
		}
	}
	wait, dead, front, paused := g.actionBands()
	for i, rows := range [][]eRow{wait, dead, front, paused} {
		for _, r := range rows {
			rep.Execute = append(rep.Execute, g.execRow(bandNames[i], r))
		}
	}
	mrs, err := g.mergeRequests()
	if err != nil {
		return Report{}, err
	}
	rep.MergeRequests = mrs
	return rep, nil
}

// bandNames name the four band slices in the order every tab's bands return them.
var bandNames = [4]string{"waiting", "dead", "ready", "paused"}

// mergeRequests is the Defog then Execute Merge Requests rows (mrRows unchanged), with the
// status words mrStatus gives the tabs. stabilizing for an open Landing that is retrying is
// known only from the event log, read only for those Landings and only under gitlab.
func (g graphData) mergeRequests() ([]MRRow, error) {
	var rows []eRow
	for _, k := range []contract.Kind{contract.KindChart, contract.KindCheckpoint} {
		r, _ := g.mrRows(k) // nothing unless gitlab
		rows = append(rows, r...)
	}
	var landings []string
	for _, r := range rows {
		if l := g.openLanding(r.cp); l != nil && !slices.Contains(landings, l.ID) {
			landings = append(landings, l.ID)
		}
	}
	if len(landings) > 0 {
		evs, err := readLandLog(landings)
		if err != nil {
			return nil, fmt.Errorf("read event log: %w", err)
		}
		g.landEv = landEvents(evs)
	}
	out := []MRRow{}
	for _, r := range rows {
		row := MRRow{ID: r.b.ID, Title: r.b.Title, Kind: string(r.b.Kind),
			Container: &Ref{ID: r.cp.ID, Title: r.cp.Title, Kind: string(r.cp.Kind)}}
		if ref := mrRef(r.b, r.cp); ref != "" {
			row.MR = &ref
		}
		if url := git.RecordedMRLink(r.b.Description); url != "" {
			row.URL = &url
		}
		status, due, failing := g.mrStatus(r.b, r.cp)
		if status != "" {
			row.Status = &status
		}
		if status == mrClosingOut {
			row.Due, row.Failing = &due, &failing
		}
		out = append(out, row)
	}
	return out, nil
}

// leafRow is the fields every tab's Actionable row shares, for bead b in band.
func (g graphData) leafRow(band string, b *bd.Bead, cont *bd.Bead) Row {
	r := Row{ID: b.ID, Title: b.Title, Kind: string(b.Kind), Band: band}
	if band != "paused" || isHITL(b) && !b.Container {
		r.State = leafWords[g.leafState(b)]
	} else {
		// State is "paused" for an AFK child, a Checkpoint or a Checkpoint member, or
		// "behind-mainline" when listed by the leg alone with no own paused:* label (FR 8, 9).
		r.State = "paused"
		if g.heldBehindMainline(b) {
			r.State = "behind-mainline"
		}
	}
	if s := g.sessions[b.ID]; s.Has() {
		name := s.Session
		r.Session = &name
	}
	if cont != nil && cont.ID != b.ID { // a row that is itself the container has none
		r.Container = &Ref{ID: cont.ID, Title: cont.Title, Kind: string(cont.Kind)}
	}
	return r
}

func (g graphData) execRow(band string, e eRow) ExecRow {
	out := ExecRow{Row: g.leafRow(band, e.b, e.cp)}
	if out.Container != nil {
		rel := e.rel
		out.Relation = &rel
	}
	return out
}

// ideaRowOf maps one ideaBands row. A Signal row is a leaf under its parent Initiative, null
// when it has none. An Initiative row is its own container; its state word is the band arm
// that placed it, read from the row and the session alone (ADR 0457 §2).
func (g graphData) ideaRowOf(band string, r ideaRow) IdeaRow {
	if r.init == nil {
		var cont *bd.Bead
		if j := g.beadIndex(r.b.Parent); j >= 0 && g.beads[j].Kind == contract.KindInitiative {
			cont = &g.beads[j]
		}
		return IdeaRow{Row: g.leafRow(band, r.b, cont)}
	}
	row := g.leafRow(band, r.init, nil)
	s := g.sessions[r.init.ID]
	switch band {
	case "waiting":
		row.State = leafWords[sTurn]
		if humanWait(s, false) == session.WaitAsk {
			row.State = leafWords[sAsk]
		}
	case "dead":
		row.State = leafWords[sGone]
		if s.State == session.Exited {
			row.State = leafWords[sExited]
		}
	case "ready":
		row.State = "drained"
	default:
		row.State = "paused"
	}
	d := r.drained
	return IdeaRow{Row: row, Drained: &d}
}
