package bd

import (
	"fmt"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/contract"
)

// Pivot graph plumbing (Spec "Zoro pivot triage", Impl Decision 2; ADR 0043): every
// leg that raises, gates, surfaces, or launches a kind:pivot reads and writes it
// through these helpers. The gate is the Checkpoint blocks→pivot edge (FR15: the
// single index); the pivot carries related→Spec and discovered-from→each raiser.
//
// Build-time check (Impl Decision 3): bd accepts a second
// discovered-from edge from an existing pivot to a later raiser, so a merged raise
// needs no comment-marker fallback. bd holds ONE edge per ordered pair: adding a
// different type over an existing edge errors — Blocks/Related do not guard that
// (today's pairs never collide; Supersede owns the remove-then-add).

// depTargets lists the beads one dependency hop from id along edges of typ (every
// type when typ is "") — "down" is what id depends on, "up" is what depends on id.
// `bd dep list --json` rows share the bead object shape, so parseBeads reads them.
func depTargets(id, direction, typ string) ([]Bead, error) {
	rows, err := core.Edges(id, Dir(direction), typ)
	if err != nil {
		return nil, err
	}
	beads := make([]Bead, len(rows))
	for i, r := range rows {
		beads[i] = r.Bead
	}
	return beads, nil
}

// hasTarget reports whether a depTargets read holds the bead id.
func hasTarget(targets []Bead, id string) bool {
	for _, b := range targets {
		if b.ID == id {
			return true
		}
	}
	return false
}

func addEdgeIfAbsent(from, to, typ string) error {
	existing, err := depTargets(from, "down", typ)
	if err != nil {
		return err
	}
	if hasTarget(existing, to) {
		return nil
	}
	return core.AddEdge(from, to, typ)
}

// HasEdge reports whether from already depends on to along an edge of typ — the
// guard a flow handing final edges to a publish batch filters on, since one
// failing batch line rolls back the whole publish.
func HasEdge(from, to, typ string) (bool, error) {
	existing, err := depTargets(from, "down", typ)
	return hasTarget(existing, to), err
}

// RaisePivot is the Go half of the split raise (ADR 0043 §3–4), shared by Franky
// (Build/Conflict) and Usopp (Review): for each open pivot discovered-from bead —
// fresh (a Draft by bead), or an existing same-FR pivot the agent merged into —
// hand checkpoint (explicit: an effort raiser passes its parent) blocks→pivot, pivot
// related→specID and bead's close 'pivoted: <pivot>' to the publish, so the pivot
// and its gate become visible in one batch and the Checkpoint is never briefly
// unfrozen (Spec D6; FR 24). Edges already present are not handed over (one failing
// batch line rolls back the publish), so a merged raise and a re-dispatch both
// converge. A Spec-less Checkpoint (specID "") errors before anything is written
// (Spec D7): no gate freezes it behind a pivot nobody can resolve, and bead's failure
// path pauses it for the human.
// ponytail: a merged-into pivot that was another creator's Draft would dangle if
// that creator's effort failed and its tail deleted it (FR18). Siblings run
// concurrently (ADR 0102), so the serializer is the pivot merge rule (Spec
// D10, ADR 0103): the build and review prompts merge only into a pivot the
// Checkpoint's blocks-edge query lists (published) or their own prior raise, and
// otherwise raise their own; a duplicate is accepted and the sweep closes it
// superseded:. Guard (publish the merged pivot here) if that rule ever loosens.
func RaisePivot(ctx contract.Ctx, bead Bead, checkpoint, specID string, pivots []Bead) error {
	ids := IDs(pivots)
	if specID == "" {
		return fmt.Errorf("checkpoint %s has no Spec (caused-by, or through a Rollback) to relate pivot(s) %v to", checkpoint, ids)
	}
	edges, err := GateEdges(checkpoint, specID, ids)
	if err != nil {
		return err
	}
	return CloseOnPublish(ctx, bead.ID, "pivoted: "+strings.Join(ids, ", "), edges)
}

// GateEdges is the gate a pivot batch hands to a publish: for each pivot id the
// checkpoint blocks→pivot edge, then each pivot related→specID, minus any edge bd
// already holds.
func GateEdges(checkpoint, specID string, pivotIDs []string) ([]Edge, error) {
	var edges []Edge
	for _, id := range pivotIDs {
		if err := edgeIfAbsent(&edges, checkpoint, id, "blocks"); err != nil {
			return nil, err
		}
	}
	for _, id := range pivotIDs {
		if err := edgeIfAbsent(&edges, id, specID, "related"); err != nil {
			return nil, err
		}
	}
	return edges, nil
}

// edgeIfAbsent appends from→to of typ to edges unless bd already holds it.
func edgeIfAbsent(edges *[]Edge, from, to, typ string) error {
	ok, err := HasEdge(from, to, typ)
	if err == nil && !ok {
		*edges = append(*edges, Edge{From: from, To: to, Type: typ})
	}
	return err
}

// Blocks makes blocked depend on blocker (a blocks edge) unless it already does —
// the Checkpoint gate: Blocks(checkpoint, pivot).
func Blocks(blocked, blocker string) error { return addEdgeIfAbsent(blocked, blocker, "blocks") }

// Related adds a related edge from → to unless present — Related(pivot, spec).
func Related(from, to string) error { return addEdgeIfAbsent(from, to, "related") }

// DiscoveredFrom adds a discovered-from edge from → to unless present — the sweep's
// --carries mark, DiscoveredFrom(successor, critique).
func DiscoveredFrom(from, to string) error { return addEdgeIfAbsent(from, to, "discovered-from") }

// OpenPivots is the Checkpoint's direct blocks targets filtered to open
// kind:pivot — the one read behind both gate predicates, Usopp's dedupe, and
// the sweep (FR15). The TUI's Inbox lead grouping reads the same blocks edge off
// its snapshot (tui.pivotGate) instead.
func OpenPivots(checkpointID string) ([]Bead, error) {
	return OpenBlockersOfKind(checkpointID, contract.KindPivot)
}

// OpenBlockersOfKind is id's open blocks targets of kind — a chart-conflict's
// open grilling blockers, the guard that keeps a re-run from stacking a second
// escalation (ADR 0079).
func OpenBlockersOfKind(id string, kind contract.Kind) ([]Bead, error) {
	return openOfKindAlong(id, "down", "blocks", kind)
}

// OpenBlockers is id's open blocks targets of any kind — the land hold (Spec
// D6): the loop's and Jinbe's land guard and the TUI's t refusal read it,
// and name the blockers by title (the I/O-free preview reads its snapshot twin).
func OpenBlockers(id string) ([]Bead, error) {
	targets, err := depTargets(id, "down", "blocks")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(targets, func(b Bead) bool { return !b.Open() }), nil
}

// OpenBlockedBy is the open beads of kind that id blocks (their blocks targets include
// id).
func OpenBlockedBy(id string, kind contract.Kind) ([]Bead, error) {
	deps, err := depTargets(id, "up", "blocks")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(deps, func(b Bead) bool { return !b.Open() || b.Kind != kind }), nil
}

// SplitBlockers is id's blocks targets from one edge read, split into the open ones
// (OpenBlockers) and the closed ones: the landed code a Build waits on, which the open
// list drops (ADR 0420).
func SplitBlockers(id string) (open, closed []Bead, err error) {
	targets, err := depTargets(id, "down", "blocks")
	if err != nil {
		return nil, nil, err
	}
	for _, b := range targets {
		switch {
		case b.Open():
			open = append(open, b)
		case b.Status == "closed":
			closed = append(closed, b)
		}
	}
	return open, closed, nil
}

// PivotsDiscoveredFrom is the open pivots discovered-from a raiser bead — what the
// Franky/Usopp tails read after the agent returns (raise wiring, Impl Decision 3).
func PivotsDiscoveredFrom(id string) ([]Bead, error) {
	return openOfKindAlong(id, "up", "discovered-from", contract.KindPivot)
}

func openOfKindAlong(id, direction, typ string, kind contract.Kind) ([]Bead, error) {
	targets, err := depTargets(id, direction, typ)
	if err != nil {
		return nil, err
	}
	return openChildrenOfKind(targets, kind), nil
}

// PivotCheckpoint walks the gate edge in reverse: the Checkpoint a pivot blocks.
func PivotCheckpoint(pivotID string) (string, bool, error) {
	return kindAlong(pivotID, Up, "blocks", contract.KindCheckpoint)
}

// GateTargets is every bead a pivot blocks, any status — the reverse gate walk
// PivotCheckpoint takes, unfiltered: the loop's backstop supersedes a pivot
// whose every target is closed (ADR 0124).
func GateTargets(pivotID string) ([]Bead, error) { return depTargets(pivotID, "up", "blocks") }

// PivotSpec is the Spec a pivot is related to — Zoro.Launch's second resolved id.
func PivotSpec(pivotID string) (string, bool, error) {
	return kindAlong(pivotID, Down, "related", contract.KindSpec)
}

func kindAlong(id string, direction Dir, typ string, want contract.Kind) (string, bool, error) {
	targets, err := depTargets(id, string(direction), typ)
	if err != nil {
		return "", false, err
	}
	found, ok := firstOfKind(targets, want)
	return found, ok, nil
}

// firstOfKind picks the first bead of the wanted kind, any status — a reverse
// lookup wants the edge's target even once it closed.
func firstOfKind(beads []Bead, want contract.Kind) (string, bool) {
	for _, b := range beads {
		if b.Kind == want {
			return b.ID, true
		}
	}
	return "", false
}

// Supersede records old supersedes→newID (FR47, ADR 0043 §8). Build-time check:
// `bd supersede` on an already-closed old (reconcileSpec closed the
// Spec before the pivot was raised) adds the edge and leaves it closed — no
// dep-add fallback needed.
func Supersede(old, newID string) error {
	superseded, err := depTargets(old, "down", "supersedes")
	if err != nil {
		return err
	}
	all, err := depTargets(old, "down", "")
	if err != nil {
		return err
	}
	if hasTarget(superseded, newID) {
		return nil
	}
	if hasTarget(all, newID) { // bd holds one edge per ordered pair and rejects supersede over it
		if err := core.RemoveEdge(old, newID); err != nil {
			return err
		}
	}
	return core.Supersede(old, newID)
}

// Retire is the reason-first supersede door (Spec D5, ADR 0399): it closes old with
// reason when old is still open, then records old supersedes→newID. An unknown newID is
// refused before any write; a re-run after a crash finds old closed and adds only the
// edge, and an old already carrying the edge is a no-op. The close is forced because bd
// refuses a plain close of a bead with an open blocker while supersede does not (the
// contract suite settles it), and retiring a duplicate must not be refused by ordering.
func Retire(old, newID, reason string) error {
	if _, err := Show(newID); err != nil {
		return fmt.Errorf("retire %s: %w", old, err)
	}
	b, err := Show(old)
	if err != nil {
		return err
	}
	if b.Unclosed() {
		if err := core.Close([]string{old}, reason, true); err != nil {
			return err
		}
	}
	return Supersede(old, newID)
}

// SpawnDiscoveredIfAbsent creates a bead of s.Kind caused-by predID and
// discovered-from originID, unless one of that kind (any status) is already
// discovered-from originID. The sweep's create leg: the predecessor already has a
// successor of the kind (the Spec or Chart being replaced), so
// SpawnSuccessorIfAbsent's caused-by guard would find the old one.
func SpawnDiscoveredIfAbsent(originID, predID string, s Successor) (id string, created bool, err error) {
	found, err := depTargets(originID, "up", "discovered-from")
	if err != nil {
		return "", false, err
	}
	if id, ok := firstOfKind(found, s.Kind); ok {
		return id, false, nil
	}
	spec, err := stampedSpec(predID, s, Edge{Type: "discovered-from", To: originID})
	if err != nil {
		return "", false, err
	}
	id, err = core.Create(spec)
	return id, err == nil, err
}

// SpawnOffshootSignalIfAbsent files a Signal discovered-from originID, placed in the
// origin's open Initiative as `signal offshoot` would place it (see CreateLoopOffshootUnder),
// unless one (any status) already is: external work found mid-run, gated by intake
// like any other (idempotent, so a re-run of the finding bead files it once).
func SpawnOffshootSignalIfAbsent(originID, title, body string) (id string, created bool, err error) {
	return SpawnOffshootSignalUnder(originID, title, body, nil)
}

// SpawnOffshootSignalUnder is SpawnOffshootSignalIfAbsent with the create's Serializer
// (nami passes UnderClaim(<the Chart>)); a nil s is the unserialized form.
func SpawnOffshootSignalUnder(originID, title, body string, s Serializer) (id string, created bool, err error) {
	found, err := depTargets(originID, "up", "discovered-from")
	if err != nil {
		return "", false, err
	}
	if id, ok := firstOfKind(found, contract.KindSignal); ok {
		return id, false, nil
	}
	id, err = CreateLoopOffshootUnder(originID, title, body, s)
	return id, err == nil, err
}

// SpawnOffshootSignalLocked is SpawnOffshootSignalIfAbsent with its guard-then-create inside
// the land lock, under its token: two handlers holding different claims (a landed container
// and its open Landing) cannot both pass the guard (ADR 0429, mugicrew-a-guard-or-body-two-
// held-claims-write-takes-the-land-lock). Callers take it after their git reads have
// returned, so the lock never wraps git.
func SpawnOffshootSignalLocked(originID, title, body string) (id string, created bool, err error) {
	err = WithLandLock(func(land Serializer) error {
		var e error
		id, created, e = SpawnOffshootSignalUnder(originID, title, body, land)
		return e
	})
	return id, created, err
}

// SignalsFrom lists the Signals discovered-from originID, any status: the offshoots a
// bead filed, read to name the one that carries work (the stranded-commits Signal).
func SignalsFrom(originID string) ([]Bead, error) {
	found, err := depTargets(originID, "up", "discovered-from")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(found, func(b Bead) bool { return b.Kind != contract.KindSignal }), nil
}

// CarriersFrom lists the Signals, Specs and Charts discovered-from originID, any status
// (Drafts included): what tracks an ask that originID's close deferred or a sweep moved.
func CarriersFrom(originID string) ([]Bead, error) {
	found, err := depTargets(originID, "up", "discovered-from")
	if err != nil {
		return nil, err
	}
	return carriersOnly(found), nil
}

// carriersOnly keeps the Signals, Specs and Charts of a discovered-from read.
func carriersOnly(found []Bead) []Bead {
	return slices.DeleteFunc(found, func(b Bead) bool {
		return b.Kind != contract.KindSignal && b.Kind != contract.KindSpec && b.Kind != contract.KindChart
	})
}

// signalTitled is the Signal among beads titled exactly title.
func signalTitled(beads []Bead, title string) (string, bool) {
	for _, b := range beads {
		if b.Kind == contract.KindSignal && b.Title == title {
			return b.ID, true
		}
	}
	return "", false
}

// CreateLoopOffshootUnder files the loop's offshoot Signal under s (see OffshootPlacement): one Core.Create of the Signal
// with discovered-from cause and the cause's open Initiative as its parent.
func CreateLoopOffshootUnder(cause, title, body string, s Serializer) (string, error) {
	c, err := Show(cause)
	if err != nil {
		return "", fmt.Errorf("offshoot cause %s: %w", cause, err)
	}
	parent, line, _, _, err := OffshootPlacement(c, Show)
	if err != nil {
		return "", err
	}
	body += "\n\nOrder: none\n" + line
	spec, err := successorSpec("", Successor{Kind: contract.KindSignal, Parent: parent,
		Title: stripTitle(title, "kind", string(contract.KindSignal)), Description: body, Serializer: s},
		Edge{Type: "discovered-from", To: cause})
	if err != nil {
		return "", err
	}
	return core.Create(spec)
}

// SpawnOffshootSignalTitledIfAbsent is SpawnOffshootSignalIfAbsent keyed on the
// title instead of any Signal: the origin may already carry a crewmate's own offshoot
// Signal (a Draft, published or closed) that must not stand in for this one.
func SpawnOffshootSignalTitledIfAbsent(originID, title, body string) (id string, created bool, err error) {
	return SpawnOffshootSignalTitledUnder(originID, title, body, nil)
}

// SpawnOffshootSignalTitledUnder is SpawnOffshootSignalTitledIfAbsent with the create's
// Serializer (jinbe's MR Watch passes UnderClaim(<the Watch>)); a nil s is the
// unserialized form.
func SpawnOffshootSignalTitledUnder(originID, title, body string, s Serializer) (id string, created bool, err error) {
	found, err := depTargets(originID, "up", "discovered-from")
	if err != nil {
		return "", false, err
	}
	title = stripTitle(title, "kind", string(contract.KindSignal))
	if id, ok := signalTitled(found, title); ok {
		return id, false, nil
	}
	id, err = CreateLoopOffshootUnder(originID, title, body, s)
	return id, err == nil, err
}

// OpenChildBeads is a container's open children of every kind — the members a
// sweep closes out.
func OpenChildBeads(id string) ([]Bead, error) {
	kids, err := childBeads(id)
	if err != nil {
		return nil, err
	}
	var out []Bead
	for _, k := range kids {
		if k.Open() {
			out = append(out, k)
		}
	}
	return out, nil
}

// ForceClose closes over bd's refusals (an open blocker, open children) — the
// sweep retiring a frozen Checkpoint and its members, already decided by a human.
func ForceClose(id, reason string) error {
	return ForceCloseAll([]string{id}, reason)
}

// ForceCloseAll is ForceClose over ids in one bd close: the loop's straggler
// backstop retiring a swept Checkpoint's late children, and a swept member's
// tail retiring its non-Signal Drafts (ADR 0124).
func ForceCloseAll(ids []string, reason string) error { return core.Close(ids, reason, true) }

// OrderEdges is id's blocks edges both ways: blockedBy is what id waits on (a
// follow-up's container), blocks is what waits on id (a prerequisite's container).
func OrderEdges(id string) (blockedBy, blocks []Bead, err error) {
	if blockedBy, err = depTargets(id, "down", "blocks"); err != nil {
		return nil, nil, err
	}
	if blocks, err = depTargets(id, "up", "blocks"); err != nil {
		return nil, nil, err
	}
	return blockedBy, blocks, nil
}

// DiscoveredFromSources is the beads id was discovered from: where an offshoot was found.
func DiscoveredFromSources(id string) ([]Bead, error) {
	return depTargets(id, "down", "discovered-from")
}

// BlockersOfKind is id's blocks targets of kind in any status: a Checkpoint's gate
// pivots, closed ones included (the re-approval rule reads their close reasons).
func BlockersOfKind(id string, kind contract.Kind) ([]Bead, error) {
	targets, err := depTargets(id, "down", "blocks")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(targets, func(b Bead) bool { return b.Kind != kind }), nil
}

// Blocking is the beads that wait on id through a blocks edge, closed ones included
// (`bd dep list --direction=up -t blocks`): a Hold Errand's blocked bead, however far it got.
func Blocking(id string) ([]Bead, error) { return depTargets(id, "up", "blocks") }

// DiscoveredFromTargets is the beads id is discovered-from, any status (`bd dep list --direction=down
// -t discovered-from`): where a bead came from.
func DiscoveredFromTargets(id string) ([]Bead, error) {
	return depTargets(id, "down", "discovered-from")
}

// DiscoveredByTargets is the beads discovered-from id, any status (`bd dep list --direction=up
// -t discovered-from`): what a bead raised.
func DiscoveredByTargets(id string) ([]Bead, error) { return depTargets(id, "up", "discovered-from") }

// CausedByTargets is the beads id is caused-by, any status (`bd dep list --direction=down -t
// caused-by`): the Signal a reroute's Ask came from.
func CausedByTargets(id string) ([]Bead, error) { return depTargets(id, "down", "caused-by") }
