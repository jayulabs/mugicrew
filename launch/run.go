package launch

import (
	"fmt"
	"slices"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/session"
)

// Inputs are the caller's two answers to the questions a launch may ask: whether a
// blocked or paused bead may start, and whether an orphaned worktree holding its
// branch may be dropped. Neither implies the other.
type Inputs struct {
	AllowHold  bool // the hold is acknowledged
	DropOrphan bool // an orphan may be dropped
	// Takeover is the answer to taking over another Device's idle Errand, Discussion
	// or Checkup claim (Spec mc-wuaek.26 D6); without it such a launch is refused.
	Takeover bool
}

// Result is what the locked launch came to. Outcome.Refused with a zero Refusal and
// nil Hold is a read or lock failure (Outcome.Err names it).
type Result struct {
	Outcome Outcome
	// Action is what the fresh gate chose; zero on a refusal or a failed read.
	Action  Action
	Refusal Refusal // typed refusal from the gate; Holder names a claim's holder
	Holder  string
	// Hold is a blocked or paused bead found under the lock whose hold was not
	// acknowledged: nothing ran.
	Hold *Hold
	// Dropped is the orphaned worktree the launch dropped before its second start.
	Dropped string
}

// Read builds the gate's facts from fresh reads: modes stamped first (without the
// stamp every Approval reads HITL), the bead and its ancestors in list shape (the
// single-bead show read carries no blocker edges), blocker statuses in a second
// read by id (a blocker bd no longer has counts as closed). A failed session read
// is an error, never "no session".
func Read(io IO, id string) (Facts, error) {
	io.StampModes()
	rows, err := io.ListWithAncestors(id)
	if err != nil {
		return Facts{}, fmt.Errorf("read %s: %w", id, err)
	}
	byID := make(map[string]bd.Bead, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	b, ok := byID[id]
	if !ok {
		return Facts{}, fmt.Errorf("read %s: no such bead", id)
	}
	var want []string
	seen := map[string]bool{}
	for cur, hops := b, 0; hops < len(rows)+1; hops++ {
		if seen[cur.ID] {
			break
		}
		seen[cur.ID] = true
		for _, bl := range cur.BlockedBy {
			if !slices.Contains(want, bl) {
				want = append(want, bl)
			}
		}
		next, ok := byID[cur.Parent]
		if cur.Parent == "" || !ok {
			break
		}
		cur = next
	}
	if len(want) > 0 {
		got, err := io.ListByID(want)
		if err != nil {
			return Facts{}, fmt.Errorf("read %s's blockers: %w", id, err)
		}
		for _, g := range got {
			byID[g.ID] = g
		}
	}
	sessions, err := io.Sessions()
	if err != nil {
		return Facts{}, fmt.Errorf("read sessions: %w", err)
	}
	// the lookup reads the map already filled above and never errors
	anc, _ := bd.PausedAncestor(b, func(id string) (bd.Bead, error) { return byID[id], nil })
	return Facts{
		Bead:           b,
		Session:        sessions[id],
		Blockers:       Blockers(b, func(id string) (bd.Bead, bool) { x, ok := byID[id]; return x, ok }),
		PausedAncestor: anc,
	}, nil
}

// Run is the one launch both launchers use: it takes bead id's launch lock (ADR
// 0440), reads fresh, runs the gate and starts or resumes, all under the lock, and
// releases it before returning. It never attaches. A session found under the lock
// wins: alive is Action Reattach with nothing run, exited is resumed, and neither
// meets the hold. A hold the caller has not acknowledged comes back in Result.Hold
// with nothing run. A start git refuses because an orphaned worktree holds the
// branch is retried once after the shared drop when in.DropOrphan.
func Run(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, id string, in Inputs) Result {
	res := Result{Outcome: Outcome{Bead: bd.Bead{ID: id}}}
	fail := func(err error) Result { res.Outcome.Refused, res.Outcome.Err = true, err; return res }
	release, err := io.Lock(id)
	if err != nil {
		return fail(err)
	}
	defer release()
	f, err := Read(io, id)
	if err != nil {
		return fail(err)
	}
	res.Outcome.Bead = f.Bead
	v := Decide(f)
	res.Action, res.Refusal, res.Holder = v.Action, v.Refusal, v.Holder
	switch {
	case v.Refusal != 0:
		res.Outcome.Refused, res.Outcome.Reload = true, true
		return res
	case v.Action == Reattach:
		return res
	case v.Action == Resume:
		res.Outcome = resume(io, ctx, crew, f.Bead, f.Session)
		return res
	case v.Hold != nil && !in.AllowHold:
		res.Hold = v.Hold
		res.Outcome.Refused = true
		return res
	}
	out := SessionAfter(io, ctx, crew, f.Bead, in.Takeover, nil)
	if out.Busy != nil && in.DropOrphan && out.Busy.Holder == HolderOrphan {
		bz, dropped, err := DropOrphan(io, *out.Busy)
		switch {
		case err != nil:
			out.Busy, out.Refused, out.Err = nil, true, fmt.Errorf("drop orphan: %w", err)
		case dropped:
			res.Dropped = bz.Path
			out = SessionAfter(io, ctx, crew, f.Bead, in.Takeover, nil) // one more start
		default:
			out.Busy = &bz // no longer an orphan: left, and its holder named
		}
	}
	res.Outcome = out
	return res
}

// resume resumes b's exited session s. A bound Errand is the exception: its tree went
// with the session and its old transcript names it and its sha, so the guide is
// launched afresh, told the new placement or the landed note (Spec FR 13, 15, 18).
// Every launch refusal runs before the old session goes, and its Drafts stay for the
// new guide's clean exit to publish. A bound Errand whose bead is done only publishes.
func resume(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, b bd.Bead, s session.Info) Outcome {
	if d, err := route.Route(b); err != nil || !d.Reads {
		return ResumeSession(io, ctx, b, s)
	}
	if b.Status != "open" && b.Status != "in_progress" {
		return publishOnly(io, b, s) // nothing left to walk: only its Drafts remain
	}
	out := SessionAfter(io, ctx, crew, b, false, func() error { return io.Reset(b, s) })
	out.Resume = true // a bound Errand with an exited session is resumed whatever its bead status
	return out
}

// publishOnly is an exited bound Errand's launch once its bead is closed: nothing is
// left to walk, so no tree is cut and no claim taken (both would be refused, whatever
// the Checkpoint's fate). The Drafts its guide wrote are published, as its clean exit
// would have, then the session goes with Reset: a failed publish keeps both, so the
// Drafts are never reachable only by a drop that deletes them.
func publishOnly(io IO, b bd.Bead, s session.Info) Outcome {
	out := Outcome{Bead: b, Resume: true}
	if err := io.PublishDrafts(b.ID, eventlog.BeadAttrs(b)); err != nil {
		out.Err = fmt.Errorf("publish drafts: %w", err)
		return out
	}
	if err := io.Reset(b, s); err != nil {
		out.Err = err
		return out
	}
	out.Published, out.Reload = true, true
	return out
}

// DropOrphan is the shared orphan drop: the caller holds the launch lock. It
// re-classifies the tree after a fresh session read and drops it only if it is
// still an orphan; otherwise the tree is left and the returned Busy names its
// holder. A branch held by a live AFK effort or by a session is never dropped, nor
// is a tree whose holder could not be read. It is the only code that drops an
// orphan on launch.
func DropOrphan(io IO, bz Busy) (Busy, bool, error) {
	now := Classify(io, bz.Path, bz.Branch)
	if now.Holder != HolderOrphan {
		return now, false, nil
	}
	if err := io.DropOrphan(now.Path); err != nil {
		return now, false, err
	}
	return now, true, nil
}
