package bddirect

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// Floor is how long a gated process goes without a read cycle, whatever the probe says (FR4).
const Floor = 30 * time.Second

// SlowSpacing is the least time between the TUI's slow reads (ADR 0497): a change inside it
// leaves the read pending until it is up.
const SlowSpacing = 60 * time.Second

// ErrNotPinned is what a Guard wraps when the bd version or graph schema is not the pinned
// pair: unlike any other Guard failure, it settles the process on the bd reads for good.
var ErrNotPinned = errors.New("bd or schema is not the pinned pair")

// Source is the direct side of the gate: the probe, the read cycle and the defer check. *Reads
// is the real one.
type Source interface {
	Probe(ctx context.Context) (string, error)
	Cycle(ctx context.Context, reads ...Read) (Cycle, error)
	ExpiredDefer(ctx context.Context) ([]string, error)
}

// SlowSource is the slow tier's side of a Source (ADR 0497): the TUI's source has it, the loop's
// has not. *Reads is the real one.
type SlowSource interface {
	SlowCycle(ctx context.Context, pick func(bd.Skeleton) []string) (SlowCycle, error)
	ByIDs(ctx context.Context, ids []string) ([]bd.Bead, error)
}

// Gate is the gated read cycle a process shares between its loop and its TUI (Spec mc-f1ym4
// D3): each tick it probes on its own, and runs the direct reads only when the hash moved or
// the floor is due. Any direct failure is that tick's fallback to the ungated bd reads; polling
// never sees an error from the direct path (FR24). One goroutine drives a Gate.
type Gate struct {
	Src      Source
	Fallback bd.Reader // today's ungated reads: the fallback and the unpinned path
	// Guard settles once per process whether the direct path may open (bd version and schema
	// against the pin). A failure wrapping ErrNotPinned is final; any other is retried next tick.
	Guard func(ctx context.Context) error
	Now   func() time.Time
	// Warn and Info log; nil is slog's default logger.
	Warn, Info func(msg string, args ...any)

	verified, unpinned bool
	guardFailed        bool // the last Guard failure has been warned about
	down               bool // the last tick used the fallback
	have               bool // a read cycle has stored a probe and rows
	probe              string
	readAt             time.Time
	deferAt            time.Time // when the defer check last came due, on its own clock
	haveDeferAt        bool
	rows               map[Read][]bd.Bead
	slowHave           bool // a slow read has stored its probe
	slowProbe          string
	slowAt             time.Time
}

// Result is one tick's sets. Floor is true when this tick's direct read cycle ran with the
// floor due. DeferDue is the loop's cue for the expired-defer check: Floor of its own, a 30 s
// clock that a change-driven or skipped read does not reset. A fallback tick has neither.
type Result struct {
	Rows     map[Read][]bd.Bead
	Floor    bool
	DeferDue bool
}

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Gate) warn(msg string, args ...any) {
	if g.Warn != nil {
		g.Warn(msg, args...)
		return
	}
	slog.Warn(msg, args...)
}

func (g *Gate) info(msg string, args ...any) {
	if g.Info != nil {
		g.Info(msg, args...)
		return
	}
	slog.Info(msg, args...)
}

// Read returns the requested reads' rows for this tick, each slice a copy the caller may edit.
func (g *Gate) Read(ctx context.Context, reads ...Read) (Result, error) {
	if !g.unpinned && !g.verified && g.Guard != nil {
		switch err := g.Guard(ctx); {
		case err == nil:
			if g.guardFailed {
				g.info("bd.direct_guard_recovered")
			}
			g.verified, g.guardFailed = true, false
		case errors.Is(err, ErrNotPinned):
			g.unpinned = true
			g.warn("bd.direct_unpinned", "err", err.Error())
		default: // retried next tick; warn once, not every tick
			if !g.guardFailed {
				g.warn("bd.direct_guard_failed", "err", err.Error())
			}
			g.guardFailed = true
		}
	}
	if g.unpinned || (g.Guard != nil && !g.verified) {
		return g.fallback(reads)
	}
	res, err := g.direct(ctx, reads)
	if err != nil {
		g.lost(err)
		return g.fallback(reads)
	}
	if g.down {
		g.info("bd.direct_recovered")
		g.down = false
	}
	return res, nil
}

// lost records a direct failure: one warning per outage, and the next Read never trusts the
// hash it stored before it.
func (g *Gate) lost(err error) {
	if !g.down {
		g.warn("bd.direct_lost", "err", err.Error())
	}
	g.down = true
}

// Direct reports whether the slow tier may read direct now: the last hot tick was a direct
// one, and the source has the slow reads. Otherwise the TUI keeps today's bd slow read on
// today's 30 s cadence.
func (g *Gate) Direct() bool {
	_, ok := g.Src.(SlowSource)
	return ok && g.have && !g.down && !g.unpinned && (g.Guard == nil || g.verified)
}

// SlowDue is whether a direct slow read is due: the probe moved since the last slow read and
// SlowSpacing has passed (none yet: due at once). It is false in fallback, where the caller's
// own cadence rules.
func (g *Gate) SlowDue() bool {
	if !g.Direct() {
		return false
	}
	if !g.slowHave {
		return true
	}
	return g.probe != g.slowProbe && g.now().Sub(g.slowAt) >= SlowSpacing
}

// Slow is the direct slow read, whatever the spacing: the caller decides when (SlowDue, or an
// on-demand trigger). ok is false when the caller must read through bd.
func (g *Gate) Slow(ctx context.Context, pick func(bd.Skeleton) []string) (SlowCycle, bool) {
	if !g.Direct() {
		return SlowCycle{}, false
	}
	c, err := g.Src.(SlowSource).SlowCycle(ctx, pick)
	if err != nil {
		g.lost(err)
		return SlowCycle{}, false
	}
	g.slowHave, g.slowProbe, g.slowAt = true, c.Probe, g.now()
	return c, true
}

// ByIDs is the direct hydrate of ids for a local trigger (ADR 0497, a claimed or dropped-out
// bead); ok is false when the caller must read through bd.
func (g *Gate) ByIDs(ctx context.Context, ids []string) ([]bd.Bead, bool) {
	if !g.Direct() {
		return nil, false
	}
	got, err := g.Src.(SlowSource).ByIDs(ctx, ids)
	if err != nil {
		g.lost(err)
		return nil, false
	}
	return got, true
}

func (g *Gate) direct(ctx context.Context, reads []Read) (Result, error) {
	h, err := g.Src.Probe(ctx)
	if err != nil {
		return Result{}, err
	}
	now := g.now()
	floor := g.have && now.Sub(g.readAt) >= Floor
	deferDue := g.haveDeferAt && now.Sub(g.deferAt) >= Floor
	// The defer clock advances only on a tick that hands DeferDue to the caller, so a failed
	// cycle does not cost the check a window.
	advance := func() {
		if !g.haveDeferAt || deferDue {
			g.deferAt, g.haveDeferAt = now, true
		}
	}
	// A tick after an outage never trusts the hash it stored before it (FR20).
	if g.have && !g.down && !floor && h == g.probe && g.holds(reads) {
		advance()
		return Result{Rows: g.copy(reads), DeferDue: deferDue}, nil
	}
	c, err := g.Src.Cycle(ctx, reads...)
	if err != nil {
		return Result{}, err
	}
	g.have, g.probe, g.readAt, g.rows = true, c.Probe, g.now(), c.Rows
	advance()
	return Result{Rows: g.copy(reads), Floor: floor, DeferDue: deferDue}, nil
}

// sets is the row sets a Read yields: OpenReady is one read, two sets.
func sets(r Read) []Read {
	if r == OpenReady {
		return []Read{OpenSet, Ready}
	}
	return []Read{r}
}

func (g *Gate) holds(reads []Read) bool {
	for _, r := range reads {
		for _, set := range sets(r) {
			if _, ok := g.rows[set]; !ok {
				return false
			}
		}
	}
	return true
}

func (g *Gate) copy(reads []Read) map[Read][]bd.Bead {
	out := make(map[Read][]bd.Bead, len(reads)+1)
	for _, r := range reads {
		for _, set := range sets(r) {
			out[set] = slices.Clone(g.rows[set])
		}
	}
	return out
}

// fallback is today's ungated bd reads for this tick.
func (g *Gate) fallback(reads []Read) (Result, error) {
	out := make(map[Read][]bd.Bead, len(reads))
	for _, r := range reads {
		var beads []bd.Bead
		var err error
		switch r {
		case OpenReady: // the fallback is today's two bd reads
			if out[OpenSet], err = g.Fallback.OpenSet(); err == nil {
				out[Ready], err = g.Fallback.Ready()
			}
			if err != nil {
				return Result{}, err
			}
			continue
		case OpenSet:
			beads, err = g.Fallback.OpenSet()
		case OpenList:
			beads, err = g.Fallback.OpenList()
		case InProgress:
			beads, err = g.Fallback.InProgress()
		case PausedList:
			beads, err = g.Fallback.PausedList()
		case Ready:
			beads, err = g.Fallback.Ready()
		default:
			err = fmt.Errorf("bddirect: unknown read %q", r)
		}
		if err != nil {
			return Result{}, err
		}
		out[r] = beads
	}
	return Result{Rows: out}, nil
}

// Start is the process's path choice: nil, the ungated bd reads at today's cadence, for a graph
// that is not in dolt server mode (FR22); otherwise a Gate over one read-only connection, whose
// Guard checks the bd version and schema before the direct path first runs (FR23).
// bdVersion answers `bd version`'s output.
func Start(beadsDir string, fallback bd.Reader, bdVersion func() (string, error)) *Gate {
	if beadsDir == "" {
		return nil
	}
	db, err := Open(beadsDir)
	if err != nil {
		if !errors.Is(err, ErrNoDirect) {
			slog.Warn("bd.direct_unavailable", "err", err.Error())
		}
		return nil
	}
	g := &Gate{Src: NewReads(db), Fallback: fallback}
	var out string // bd version's output, run once: only the schema read needs the server
	g.Guard = func(ctx context.Context) error {
		if out == "" {
			v, err := bdVersion()
			if err != nil {
				return err
			}
			out = v
		}
		schema, err := Schema(ctx, db)
		if err != nil {
			return err
		}
		if err := CheckVersion(out, schema); err != nil {
			return fmt.Errorf("%w: %v", ErrNotPinned, err)
		}
		return nil
	}
	return g
}
