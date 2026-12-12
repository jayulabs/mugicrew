package launch

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"jayulabs.org/mugicrew/agentprofile"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/hitlclaim"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/peerliveness"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/session"
)

// IO is what the launch proper reads and writes: a struct of funcs, so a test
// scripts it with no Model, tmux or bd. Real wires the production calls.
type IO struct {
	Legacy func() error // the dispatch guard, run before anything acts
	Show   func(id string) (bd.Bead, error)
	// Sync is the sync a launch that takes no claim runs before its refusals, so a
	// stamp another Device just pushed counts; a claiming launch's claim cycle is its
	// sync (Spec mc-wuaek.21 D4). Nil runs none.
	Sync func()
	// Branch refuses a launch onto the branch of a container another Device stamped.
	Branch       func(b bd.Bead) error
	Claim        func(id string) error // the refereed HITL claim
	Unclaim      func(id string) error
	ReadPeers    func() (map[string]peerliveness.Record, error)
	Handover     func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error)
	PlaceBound   func(b bd.Bead) (session.BoundTree, bool, error)
	ReleaseBound func(id string)
	Start        func(b bd.Bead, ac contract.AgentCommand) error
	Resume       func(b bd.Bead, s session.Info, h contract.Harness) error
	Sessions     func() (map[string]session.Info, error)
	LiveAFK      func() ([]bd.Bead, error)
	StampModes   func() // before LiveAFK: the AFK test reads the mode snapshot
	// The locked launch (Run):
	Lock              func(id string) (release func(), err error) // the per-bead launch lock (ADR 0440)
	DropOrphan        func(wt string) error
	ListWithAncestors func(id string) ([]bd.Bead, error) // list shape: rows carry blocker edges
	ListByID          func(ids []string) ([]bd.Bead, error)
	// An exited bound Errand's resume (Spec FR 13, 15, 18):
	PublishDrafts func(id string, attrs []any) error
	Reset         func(b bd.Bead, s session.Info) error // the session goes, its Drafts stay
}

// Real is the production wiring.
func Real() IO {
	return IO{
		Legacy:    func() error { return bd.RefuseLegacyTasks("") },
		Show:      bd.Show,
		Branch:    BranchRefusal,
		Claim:     hitlclaim.Take,
		Unclaim:   bd.Unclaim,
		ReadPeers: peerliveness.Read,
		Handover: func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
			return chopper.HandoverClaim(os.Getenv("BEADS_DIR"), b, holder)
		},
		PlaceBound:   session.PlaceBound,
		ReleaseBound: session.ReleaseBound,
		Start:        session.Start,
		Resume:       session.Resume,
		Sessions:     session.Sessions,
		LiveAFK:      loop.LiveAFK(bd.ListAll, liveness.Alive),
		StampModes:   loop.StampModeSnapshotsFromOpen,

		Lock:              launchlock.Lock,
		DropOrphan:        session.DropOrphan,
		ListWithAncestors: bd.ListWithAncestors,
		ListByID:          bd.ListByID,
		PublishDrafts:     session.PublishDrafts,
		Reset:             session.Reset,
	}
}

// HolderKind is who holds a branch git refused as busy.
type HolderKind int

const (
	// HolderUnknown is any holder, or failed read, that cannot be called an
	// orphan: never dropped.
	HolderUnknown HolderKind = iota
	// HolderAFK is a live AFK effort; Busy.Bead names it.
	HolderAFK
	// HolderSession is another bead's HITL session; Busy.Bead names it.
	HolderSession
	// HolderOrphan is a mugicrew worktree no session claims.
	HolderOrphan
)

// Busy is a start git refused because a worktree holds the branch.
type Busy struct {
	Path   string // the holding worktree
	Branch string
	Holder HolderKind
	Bead   string // the holder's bead, for HolderAFK and HolderSession
}

// Outcome is what a launch or resume came to. Err nil is success.
type Outcome struct {
	Bead    bd.Bead
	Context bd.Bead // Bead's container, which carries the context: label a leaf lacks; zero when unresolved
	Resume  bool
	Refused bool // nothing ran and nothing changed (an unrunnable profile, a claim held)
	Reload  bool // refused on a stale snapshot
	// Takeover is set on a refusal that a yes to taking over another Device's idle claim
	// would lift; Err carries the TUI's wording, and each launcher words its own from this.
	Takeover *TakeoverRefusal
	Branch   string
	Err      error
	Busy     *Busy // set when git refused the branch as held; the claim is already released
	// Published is an exited bound Errand whose bead is done: its Drafts were
	// published and its session dropped, and no session was started.
	Published bool
}

// Owner is the bead whose context: label picks the repo Bead's branch lives in.
func (o Outcome) Owner() bd.Bead {
	if o.Context.ID != "" {
		return o.Context
	}
	return o.Bead
}

// ResumeSession resumes b's exited session s on the profile it recorded.
func ResumeSession(io IO, ctx contract.Ctx, b bd.Bead, s session.Info) Outcome {
	out := Outcome{Bead: b, Resume: true}
	if io.Sync != nil {
		io.Sync()
	}
	if err := io.Legacy(); err != nil {
		out.Refused, out.Err = true, err
		return out
	}
	pctx, err := resumeCtx(ctx, b, s.Profile)
	if err != nil {
		out.Refused, out.Err = true, err
		return out
	}
	out.Err = io.Resume(b, s, pctx.Harness())
	return out
}

// Session is the launch proper for a fresh session: SessionAfter with no takeover
// asked and nothing to clear.
func Session(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, b bd.Bead) Outcome {
	return SessionAfter(io, ctx, crew, b, false, nil)
}

// SessionAfter is the launch proper for a fresh session: a fresh read, legacy guard,
// another Device's branch, Agent Profile, the takeover of another Device's idle claim
// when takeover (its y/N was answered), owner routing, claim, clear (when non-nil:
// after every refusal and before the start; a failed clear refuses), start, and
// unclaim on a failed start. It never attaches.
func SessionAfter(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, b bd.Bead, takeover bool, clear func() error) Outcome {
	if fresh, err := io.Show(b.ID); err == nil { // the bead as it is now, not as the snapshot read it
		b = fresh
	}
	out := Outcome{Bead: b}
	refuse := func(err error) Outcome { out.Refused, out.Err = true, err; return out }
	// The bead is claimed first, as AFK dispatch does: a failed claim starts
	// nothing, and a failed start releases the claim (ADR 0034). A Surgery's
	// filing already claimed it, and an idle in_progress Errand is resumed.
	claim := Claims(b)
	resume := Rejoins(b)
	out.Resume = resume           // an idle claim rejoined (an exited bound Errand's resume) is a resume, not a fresh launch
	if !claim && io.Sync != nil { // a claiming launch's claim cycle is its sync (Spec mc-wuaek.21 D4)
		// before the refusals: a stamp the other Device just pushed counts
		io.Sync()
		if fresh, err := io.Show(b.ID); err == nil { // the sync may have brought another Device's claim
			b = fresh
			out.Bead = b
		}
	}
	if err := io.Legacy(); err != nil { // before the claim: a refusal acts on nothing
		return refuse(err)
	}
	if err := io.Branch(b); err != nil { // before the claim: another Device's branch is never claimed onto
		return refuse(err)
	}
	pctx, profile, err := launchCtx(ctx, b) // before the claim: a refusal neither claims nor pauses
	if err != nil {
		return refuse(err)
	}
	if resume && bd.ClaimedElsewhere(b.Assignee) { // always gated on the fresh bead, whatever the snapshot showed
		if !takeover {
			return unaskedTakeoverRefusal(io, b)
		}
		if o := handoverRefusal(io, b); o != nil {
			return *o
		}
		if fresh, err := io.Show(b.ID); err == nil {
			b = fresh
			out.Bead = b
		}
	}
	defer io.ReleaseBound(b.ID) // a bound Errand's cut tree no Start took (a refusal, a failed claim)
	lc, err := CommandFor(io, pctx, crew, b)
	if err != nil { // before the claim: a bound Errand's fate refusal acts on nothing
		return refuse(err)
	}
	c, ok := lc.(contract.AgentCommand)
	switch {
	case !ok:
		out.Err = fmt.Errorf("unknown command %T", lc)
		return out
	case len(c.Argv) == 0:
		out.Err = errors.New("empty command")
		return out
	}
	c.Profile = profile
	if claim {
		if o := claimRefusal(io, b); o != nil {
			return *o
		}
	}
	if clear != nil {
		if err := clear(); err != nil {
			if claim {
				_ = io.Unclaim(b.ID)
			}
			out.Resume = true
			return refuse(err)
		}
	}
	d, _ := route.Route(b) // Start routes too: a route error never reaches the busy check
	if d.Reads {
		d.Branch = "" // a bound Errand's tree only reads its Checkpoint's branch: never busy on it, never a holder of it
	}
	err = io.Start(b, c)
	if err != nil && claim {
		_ = io.Unclaim(b.ID) // ponytail: a failed release strands the claim; bd unclaim by hand
	}
	out.Context, out.Branch, out.Err = contexts.Owner(b, d.Container), d.Branch, err
	if h, busy := contexts.Busy(out.Owner(), err, d.Branch); busy {
		bz := Classify(io, h.Path, d.Branch)
		out.Busy = &bz
	}
	return out
}

// claimRefusal takes b's HITL claim through the refereed seam and answers the launch
// it refuses, nil when the claim is won (Spec mc-wuaek.21 D4).
func claimRefusal(io IO, b bd.Bead) *Outcome {
	err := io.Claim(b.ID)
	if err == nil {
		return nil
	}
	var held *bd.HeldError
	var refusal *hitlclaim.Refusal
	switch {
	case errors.As(err, &refusal):
		return &Outcome{Bead: b, Refused: true, Reload: refusal.Reload, Err: refusal}
	case errors.As(err, &held):
		return &Outcome{Bead: b, Refused: true, Reload: true, Err: fmt.Errorf("%s is claimed by %s — not launched", b.ID, held.Holder)}
	case errors.Is(err, bd.ErrClaimedSince):
		return &Outcome{Bead: b, Refused: true, Reload: true, Err: fmt.Errorf("%s was claimed since the last refresh — not launched", b.ID)}
	}
	return &Outcome{Bead: b, Err: fmt.Errorf("claim: %w", err)}
}

// TakeoverRefusal is a resume of another actor's idle claim the caller did not ask to
// take over, which asking would lift. Its Error is the TUI's wording; the CLI words
// its own from the fields.
type TakeoverRefusal struct {
	Bead, Holder string
	Reading      string // the holder's liveness reading, e.g. "no session on desk"
}

func (r *TakeoverRefusal) Error() string {
	return fmt.Sprintf("%s is claimed by %s (%s) — press enter again to take over", r.Bead, r.Holder, r.Reading)
}

// unaskedTakeoverRefusal refuses a resume of another actor's claim the caller did not
// ask to take over: one line with the reading, and a reload. A no-session reading says
// to press enter again, which asks.
func unaskedTakeoverRefusal(io IO, b bd.Bead) Outcome {
	out := Outcome{Bead: b, Refused: true, Reload: true}
	recs, err := io.ReadPeers()
	if err != nil {
		out.Err = fmt.Errorf("%s is claimed by %s — not taken over: reading its Device's liveness: %w", b.ID, b.Assignee, err)
		return out
	}
	res := peerliveness.Reading(b, recs, time.Now())
	if res.State == peerliveness.NoSession {
		out.Takeover = &TakeoverRefusal{Bead: b.ID, Holder: b.Assignee, Reading: res.Text()}
		out.Err = out.Takeover
		return out
	}
	out.Err = fmt.Errorf("%s is claimed by %s (%s) — not taken over", b.ID, b.Assignee, res.Text())
	return out
}

// handoverRefusal takes b's claim from its holder through the refereed handover and
// answers the launch it refuses, nil when the claim is won. It re-reads the holder's
// liveness under the launch lock: only a fresh no-session reading is taken over (Spec
// mc-wuaek.26 D6).
func handoverRefusal(io IO, b bd.Bead) *Outcome {
	recs, err := io.ReadPeers()
	if err != nil {
		return &Outcome{Bead: b, Refused: true, Err: fmt.Errorf("%s is claimed by %s — not taken over: reading its Device's liveness: %w", b.ID, b.Assignee, err)}
	}
	if res := peerliveness.Reading(b, recs, time.Now()); res.State != peerliveness.NoSession {
		return &Outcome{Bead: b, Refused: true, Reload: true, Err: fmt.Errorf("%s is claimed by %s (%s) — not taken over", b.ID, b.Assignee, res.Text())}
	}
	hout, err := io.Handover(b, b.Assignee)
	refusal := graphsync.HandoverRefusal(hout, err, b.ID, b.Assignee)
	if refusal == nil {
		return nil
	}
	return &Outcome{Bead: b, Refused: true, Reload: hout == graphsync.HandoverLost, Err: refusal}
}

// Claims is whether launching b takes a claim: not a Surgery, whose filing holds
// it, nor an in_progress Errand, Discussion or Checkup, which is rejoined.
func Claims(b bd.Bead) bool {
	return b.Kind != contract.KindSurgery && !Rejoins(b)
}

// Rejoins is whether launching b rejoins its idle claim: an in_progress Errand,
// Discussion or Checkup.
func Rejoins(b bd.Bead) bool {
	return (b.Kind == contract.KindErrand || b.Kind == contract.KindDiscussion || b.Kind == contract.KindCheckup) && b.Status == "in_progress"
}

// BranchRefusal refuses b when its work needs the branch of a container another
// Device stamped; it reads the graph, so it sees a stamp written since the last
// refresh. Nil when b may launch.
func BranchRefusal(b bd.Bead) error {
	owner, err := bd.BranchOwner(b, bd.DeviceName(), bd.BranchResolver{
		Get: bd.Show,
		Gates: func(p bd.Bead) (string, error) {
			id, _, err := bd.PivotCheckpoint(p.ID)
			return id, err
		},
	})
	if err != nil {
		return err
	}
	if owner != "" {
		return BranchOn(owner)
	}
	return nil
}

// BranchOn is the refusal naming the Device whose branch a launch would claim onto.
type BranchOn string

func (e BranchOn) Error() string { return bd.BranchOnLine(string(e)) }

// Classify names who holds the branch's worktree wt: a live AFK effort, another
// bead's session, an orphan, else unknown. A failed AFK or session read, or a
// holder that is not a mugicrew worktree, is unknown and never an orphan.
func Classify(io IO, wt, branch string) Busy {
	bz := Busy{Path: wt, Branch: branch}
	io.StampModes()
	afk, afkErr := AFKHolder(io, branch)
	if afk != "" {
		bz.Holder, bz.Bead = HolderAFK, afk
		return bz
	}
	sessions, sessErr := io.Sessions()
	if id := session.HolderBead(wt, sessions); id != "" {
		bz.Holder, bz.Bead = HolderSession, id
		return bz
	}
	if afkErr == nil && sessErr == nil && session.Orphan(wt, sessions) {
		bz.Holder = HolderOrphan
	}
	return bz
}

// AFKHolder is the live AFK effort whose tree is on branch, "" if none: the loop's
// tree is a mugicrew-wt-* worktree with no session, yet no orphan. It reads a fresh
// bead list, so an effort claimed since the last refresh still counts.
func AFKHolder(io IO, branch string) (string, error) {
	live, err := io.LiveAFK()
	if err != nil {
		return "", err
	}
	for _, b := range live {
		if d, err := route.Route(b); err == nil && !d.Reads && d.Branch == branch {
			return b.ID, nil
		}
	}
	return "", nil
}

// CommandFor returns the command the human runs to launch a bead (spec §9.3).
// Every HITL kind — a Signal included (ADR 0039 §6; the `signal triage` verb is
// CLI-only) — resolves to its registry owner and returns that crewmate's Launch command
// directly, so an agent launch carries the harness's pre-assigned
// session id. A bound Errand's tree is cut first through io.PlaceBound, so its prompt
// names it.
func CommandFor(io IO, ctx contract.Ctx, crew map[string]contract.Crewmate, b bd.Bead) (contract.LaunchCommand, error) {
	owner, err := launchOwner(crew, b.Kind)
	if err != nil {
		return nil, err
	}
	if b.Kind == contract.KindRemnant { // the owner follows the landed container's kind (ADR 0434 point 2)
		if owner, err = remnantLaunchOwner(crew, b); err != nil {
			return nil, err
		}
	}
	cb := contract.Bead{ID: b.ID, Kind: b.Kind}
	if b.Kind == contract.KindErrand { // a bound Errand's tree is cut first: the prompt names it
		t, ok, err := io.PlaceBound(b)
		if err != nil {
			return nil, err
		}
		if ok {
			cb.Tree, cb.Sha, cb.Landed = t.Path, t.Sha, t.Landed
		}
	}
	return crew[owner].Launch(contract.WithClosingLine(ctx), cb)
}

// launchOwner resolves a kind to its registry owner and checks the owner is wired
// in crew: the pre-Launch checks the enter-time launch path makes, I/O-free.
func launchOwner(crew map[string]contract.Crewmate, k contract.Kind) (string, error) {
	e, err := registry.Lookup(k)
	if err != nil {
		return "", err
	}
	if _, ok := crew[e.Owner]; !ok {
		return "", fmt.Errorf("no crewmate %q wired for kind %q", e.Owner, k)
	}
	return e.Owner, nil
}

// remnantLaunchOwner is the crewmate that runs a Remnant: Nami when its landed container
// is a Chart, else the registry's Zoro.
func remnantLaunchOwner(crew map[string]contract.Crewmate, b bd.Bead) (string, error) {
	landedKind := contract.KindCheckpoint
	if id, ok, err := bd.RemnantLanded(b.ID); err != nil {
		return "", err
	} else if ok {
		landed, err := bd.Show(id)
		if err != nil {
			return "", err
		}
		landedKind = landed.Kind
	}
	owner := registry.RemnantOwner(landedKind)
	if _, ok := crew[owner]; !ok {
		return "", fmt.Errorf("no crewmate %q wired for a %s's Remnant", owner, landedKind)
	}
	return owner, nil
}

// profiled is main's Ctx (ADR 0125) as far as launching goes: a HITL launch
// resolves its kind's Agent Profile, a resume its session's recorded @profile,
// each with a harness built for it. A Ctx that isn't one runs everything on its
// own harness.
type profiled interface {
	dispatch.Profiled
	ForProfile(name string) (contract.Ctx, error)
}

// launchCtx is the ctx b's HITL launch runs with and its profile name ("" = the
// built-in); an unrunnable profile is refused.
func launchCtx(ctx contract.Ctx, b bd.Bead) (contract.Ctx, string, error) {
	p, ok := ctx.(profiled)
	if !ok {
		return ctx, "", nil
	}
	pctx, name, err := p.ForKind(b.Kind)
	return pctx, name, RefuseProfile(b, name, "hitl", err)
}

// resumeCtx is the ctx b's resume of a session recorded on profile runs with.
func resumeCtx(ctx contract.Ctx, b bd.Bead, profile string) (contract.Ctx, error) {
	p, ok := ctx.(profiled)
	if !ok {
		return ctx, nil
	}
	pctx, err := p.ForProfile(profile)
	return pctx, RefuseProfile(b, profile, "resume", err)
}

// RefuseProfile logs an unrunnable profile's refusal once (ADR 0123) and returns
// the flash, "profile <name>: <reason>"; nil when err is.
func RefuseProfile(b bd.Bead, name, launch string, err error) error {
	if err == nil {
		return nil
	}
	slog.Warn("profile.unusable", append(append(eventlog.BeadAttrs(b), "profile", name), agentprofile.ReasonAttrs(err, launch)...)...)
	return fmt.Errorf("profile %s: %w", name, err)
}
