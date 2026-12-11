// Package withdraw is the verbs that drop unfinished work from the bead graph
// (Spec mc-5rttm D6, ADR 0310, ADR 0342): Withdraw closes any unclosed chain head or
// Errand with its caused-by predecessors and everything under them (a chain's withdraw
// also sweeps the Errands ordered after it), and Cancel closes a whole
// Initiative, withdrawing each member Errand unless it is released (ADR 0349).
// Plan is their read-only view. The verbs own the act and its events; package bd
// stays event-blind and supplies the sets (bd.WithdrawSet, bd.CancelSet,
// bd.OrderedAfter).
package withdraw

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"syscall"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/session"
)

// Kind is which verb a Plan is for.
type Kind string

const (
	KindWithdraw Kind = "withdraw"
	KindCancel   Kind = "cancel"
)

// RefusalKind names why a verb refuses.
type RefusalKind string

const (
	InFlight      RefusalKind = "in-flight"
	OrderedAfter  RefusalKind = "ordered-after"
	OpenLanding   RefusalKind = "open-landing"
	ReleaseLocked RefusalKind = "release-locked"

	// A Build withdraw's refusals (Spec mc-3cnhf.86): its Checkpoint landed, has an
	// open pivot, or would be left with no Build that built.
	LandedCheckpoint RefusalKind = "landed-checkpoint"
	OpenPivot        RefusalKind = "open-pivot"
	LastUnbuiltBuild RefusalKind = "last-unbuilt-build"
)

// Refusal is one blocker: the beads in the way and the fix for them.
type Refusal struct {
	Kind  RefusalKind
	Beads []string
	Fix   string
	MR    string // the Merge Request an open-landing refusal is about (!<iid>), if any
}

// Reason is the refusal's name in the event log's reason attr.
func (r Refusal) Reason(k Kind) string {
	switch r.Kind {
	case InFlight:
		return "in-flight effort"
	case OpenLanding:
		return "open Landing"
	case LandedCheckpoint:
		return "Checkpoint landed"
	case OpenPivot:
		return "open pivot"
	case LastUnbuiltBuild:
		return "last unbuilt Build"
	case ReleaseLocked:
		return "release refused: Require Initiatives"
	}
	return "ordered after the chain"
}

// Plan is the read-only view of a verb: what it would close and what refuses it.
// Building one writes nothing and records no event.
type Plan struct {
	Kind      Kind
	Target    string
	Set       []bd.Bead // leaves first, target last
	Refusals  []Refusal
	Chains    []Chain   // cancel: every unclosed member chain, released ones included
	Errands   []bd.Bead // cancel: every unclosed member Errand, released ones included (ADR 0349)
	Locked    []Lock    // cancel: member chains that must close, not be released
	Withdrawn []string  // cancel: the member Errands Set closes withdrawn, ahead of the rest
	Released  []string  // cancel: the chain heads and member Errands --release names, kept out of Set

	// Swept, Before, LeftOpen and Releases are a withdraw's Errand sweep (Spec
	// mc-xw3ez D3, mc-d5zdj D2): the Errands closed with the set (before the target in
	// Set, swept ones first), the Errands spared, and the Checkpoints whose land hold
	// the withdraw lets go.
	Swept    []bd.Swept
	Before   []bd.BeforeClosed
	LeftOpen []bd.Held
	Releases []string

	// LatchReleases is a Latch withdraw's display-only list: the open beads the Latch
	// blocks, which the close releases. None of them is written (Spec mc-3cnhf.16 D6).
	LatchReleases []string

	// BuildReleases is a Build withdraw's display-only list: the open Builds ordered
	// after the closing Build, which the close releases and writes nothing to.
	BuildReleases []string
	// ErrandReleases is a Build withdraw's display-only list of the open Errands the
	// withdrawn Builds blocked: released and left open, their work dropped. Kept apart
	// from BuildReleases so the Also toggle stays Builds-only.
	ErrandReleases []string

	// DroppedFRs and Amendments are a Build withdraw's drop: the FR numbers (sorted,
	// once each) and the exact AMENDMENT comments the verb writes on the Spec, one per FR.
	DroppedFRs []int
	Amendments []string

	// Critiques are the open Critiques of the Build's Checkpoint whose FR: line names a
	// dropped FR; the verb closes them withdrawn, after the Amendments (Spec FR 13).
	Critiques []string

	// Inventory is the cleanup the verb would perform (Spec D4), for the dialog to
	// tag rows from and the CLI to print before a discard.
	Inventory Inventory
}

// Chain is one unclosed member chain of a cancelled Initiative: its head and the
// beads a withdraw of it would close.
type Chain struct {
	Head  bd.Bead
	Beads []string
}

// Lock is a member chain whose release is refused, and why.
type Lock struct {
	Head, Why string
}

// Result is what a verb did.
type Result struct {
	Closed   []string
	Released []string
	// Swept, Before, LeftOpen and Holds are a withdraw's Errand sweep, as Plan names
	// them: Holds are the Checkpoints whose land hold it released.
	Swept    []bd.Swept
	Before   []bd.BeforeClosed
	LeftOpen []bd.Held
	Holds    []string
	// LatchReleases is a Latch withdraw's released beads, as Plan names them.
	LatchReleases []string
	// BuildReleases is a Build withdraw's released Builds, as Plan names them.
	BuildReleases []string
	// ErrandReleases is a Build withdraw's released Errands, as Plan names them.
	ErrandReleases []string
	// DroppedFRs and Amendments are a Build withdraw's drop, as Plan names them.
	DroppedFRs []int
	Amendments []string
	// Critiques are the Critiques the drop closed withdrawn, as Plan names them.
	Critiques []string
	// Removed and Kept are cleanup's outcome (Spec D5): what it took down and what
	// it left, with the holder or error. A kept item never undoes the close.
	Removed, Kept []Item
}

// Opts are a verb's inputs.
type Opts struct {
	// InFlight reports whether a bead has an effort running (the CLI's
	// loop.IsActiveAFKEffort or a live session); nil means none does.
	InFlight func(bd.Bead) bool
	// Reread, when set, supplies a fresh InFlight; the verb calls it for the
	// re-check under the fence, so the test never runs on a table read before the
	// fence was taken.
	Reread func() (func(bd.Bead) bool, error)
	// Release names the member chain heads a cancel releases out of the
	// Initiative instead of closing; every other unclosed chain closes.
	Release []string
	// Discard lets the verb close a chain whose inventory loses work (uncommitted
	// files, unintegrated or never-landed commits); without it the verb stops with
	// a *DiscardRequiredError and closes nothing.
	Discard bool
	// Why is a cancel's reason for dropping the Initiative; the Initiative closes
	// cancelled: <Why>. A cancel refuses an empty or whitespace-only Why; a
	// withdraw ignores it.
	Why string
	// FRs and NoFR say what a single-Build withdraw drops: exactly one is set (Spec
	// mc-3cnhf.86 FR 6). FRs is the whole FR numbers dropped; NoFR is a redundant
	// Build whose FRs are covered elsewhere. A chain or Errand withdraw refuses both.
	FRs  []int
	NoFR bool
	// Also names more Builds of the target's Checkpoint that drop in the same call,
	// under its FRs and why (Spec mc-3cnhf.86 FR 15). The target closes last.
	Also []string
}

// LiveOpts are the Opts of a human-run verb: a bead is in flight when it is an
// active AFK effort or has an alive session, read from the session table now and
// again under the fence. A table that can't be read fails rather than guess.
func LiveOpts(read func() (map[string]session.Info, error)) (Opts, error) {
	now := func() (func(bd.Bead) bool, error) {
		sessions, err := read()
		if err != nil {
			return nil, err
		}
		return func(b bd.Bead) bool {
			return loop.IsActiveAFKEffort(b) || sessions[b.ID].State == session.Alive
		}, nil
	}
	in, err := now()
	return Opts{InFlight: in, Reread: now}, err
}

// RefusedError is a verb refused with nothing written: each Refusal names its
// beads and the fix.
type RefusedError struct {
	Verb, Target string
	Refusals     []Refusal
	DropPlan
}

// DropPlan is a Build withdraw's plan as an error shows it; every field is empty for
// any other verb.
type DropPlan struct {
	Closing        []string // the Builds that would close
	Releases       []string // the Builds ordered after it that it releases
	ErrandReleases []string // the Errands it releases, their work dropped
	Amendments     []string // the Amendments it would write
	Critiques      []string // the Critiques it would close
}

func (e *RefusedError) Error() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s refused:", e.Verb, e.Target)
	for _, r := range e.Refusals {
		fmt.Fprintf(&sb, "\n  %s: %s", r.Kind, strings.Join(r.Beads, ", "))
		if r.MR != "" {
			fmt.Fprintf(&sb, " (%s)", r.MR)
		}
		fmt.Fprintf(&sb, "\n    fix: %s", r.Fix)
	}
	sb.WriteString(e.DropPlan.lines())
	return sb.String()
}

// lines renders the plan for an error: the Builds closing (whenever Closing is set),
// the Builds released, the Errands released, the Amendments written and the Critiques
// closed, each on its own line led by a newline. It is empty for any other verb.
func (d DropPlan) lines() string {
	closing, releases, errands, amendments, critiques := d.Closing, d.Releases, d.ErrandReleases, d.Amendments, d.Critiques
	var sb strings.Builder
	if len(closing) > 0 {
		fmt.Fprintf(&sb, "\nclosing %s", strings.Join(closing, " "))
	}
	if len(releases) > 0 {
		fmt.Fprintf(&sb, "\nreleasing %s", strings.Join(releases, " "))
	}
	if len(errands) > 0 {
		fmt.Fprintf(&sb, "\nreleasing Errands (work dropped, left open): %s", strings.Join(errands, " "))
	}
	for _, a := range amendments {
		fmt.Fprintf(&sb, "\nwould write: %s", a)
	}
	if len(critiques) > 0 {
		fmt.Fprintf(&sb, "\nwould close Critiques: %s", strings.Join(critiques, " "))
	}
	return sb.String()
}

// seams, vars so the tests stub the non-bead ones.
var (
	acquire  = liveness.Acquire
	required = bd.RequireInitiativesOn

	strategyName = git.LandStrategyName
	repoDirOf    = contexts.RepoDirOf
	projectOf    = git.Repo.ForgeProject
	getMR        = forge.GetMR
)

// PlanOf reads the graph and plans the verb target names: cancel for an Initiative,
// withdraw (a chain head or an Errand) otherwise. A target that is no unclosed chain head, Errand or Initiative is a
// plain error, not a Refusal.
func PlanOf(target string, o Opts) (Plan, error) {
	all, err := bd.ListAll()
	if err != nil {
		return Plan{}, err
	}
	p, err := plan(target, all, o)
	if err != nil {
		return Plan{}, err
	}
	p.Inventory, err = takeInventory(p.Set, o)
	return p, err
}

func plan(target string, all []bd.Bead, o Opts) (Plan, error) {
	i := slices.IndexFunc(all, func(b bd.Bead) bool { return b.ID == target })
	if i < 0 {
		return Plan{}, fmt.Errorf("%s is not a bead", target)
	}
	t := all[i]
	p := Plan{Target: target}
	switch {
	case t.Kind == contract.KindInitiative && t.Unclosed():
		p.Kind = KindCancel
		if err := planRelease(&p, all, o.Release); err != nil {
			return Plan{}, err
		}
		p.Set = bd.CancelSet(target, all, p.Released...)
		// The member Errands close first, withdrawn: <initiative>; p.Withdrawn names them.
		var errands, rest []bd.Bead
		for _, b := range p.Set {
			if b.Kind == contract.KindErrand && b.Parent == target {
				errands = append(errands, b)
			} else {
				rest = append(rest, b)
			}
		}
		p.Withdrawn = bd.IDs(errands)
		p.Set = append(errands, rest...)
	case bd.IsWithdrawable(t, all):
		if len(o.Release) > 0 {
			return Plan{}, fmt.Errorf("--release applies to an Initiative cancel, not a withdraw of %s", target)
		}
		if t.Kind == contract.KindBuild {
			if err := planBuild(&p, t, all, o); err != nil {
				return Plan{}, err
			}
			break
		}
		if len(o.Also) > 0 {
			return Plan{}, fmt.Errorf("withdraw %s: more Builds can be named only for a Build withdraw, not a %s", target, t.Kind)
		}
		if len(o.FRs) > 0 || o.NoFR {
			return Plan{}, fmt.Errorf("--fr and --no-fr apply to a Build withdraw, not a withdraw of %s", target)
		}
		if bd.IsDefogKind(t.Kind) { // dropped alone: no sweep, no releases, the Chart and siblings untouched
			if cc, open := bd.OpenChartConflictIn(target, all); open {
				return Plan{}, bd.ChartConflictRefusal("withdraw", target, cc)
			}
			p.Kind, p.Set = KindWithdraw, []bd.Bead{t}
			break
		}
		if t.Kind == contract.KindLatch { // dropped alone: what it blocks is released, not swept or refused
			p.Kind, p.Set = KindWithdraw, []bd.Bead{t}
			p.LatchReleases = bd.IDs(bd.Filter(all, func(x bd.Bead) bool { return x.Unclosed() && slices.Contains(x.BlockedBy, target) }))
			break
		}
		p.Kind, p.Set = KindWithdraw, bd.WithdrawSet(target, all)
		sw := bd.SweepErrands(p.Set, all, t.Kind != contract.KindErrand)
		p.Swept, p.Before, p.LeftOpen, p.Releases = sw.Swept, sw.Before, sw.LeftOpen, sw.Releases
		errands := make([]bd.Bead, 0, len(sw.Swept)+len(sw.Before))
		for _, w := range sw.Swept {
			errands = append(errands, w.Bead)
		}
		for _, w := range sw.Before {
			errands = append(errands, w.Bead)
		}
		p.Set = append(errands, p.Set...) // swept, then before-closed Errands first; the target stays last
	default:
		return Plan{}, fmt.Errorf("%s is not a chain head, an Errand, a Latch, a Build or a defog bead: only an unclosed Signal, Chart, Spec, Checkpoint or Rollback with nothing caused by it, an unclosed Errand, an unclosed Build, an unclosed Latch, an unclosed grilling, research or prototype, or an unclosed Initiative, can be dropped", target)
	}
	if o.InFlight != nil {
		p.Refusals = append(p.Refusals, inFlightRefusals(bd.Filter(p.Set, o.InFlight))...)
	}
	landing := p.Set
	if t.Kind == contract.KindBuild { // a Build parents no Landing: its Checkpoint's are the ones that matter
		landing = bd.Filter(all, func(x bd.Bead) bool { return x.ID == t.Parent })
	}
	rs, err := landingRefusals(landing, all, p.Kind)
	if err != nil {
		return Plan{}, err
	}
	p.Refusals = append(p.Refusals, rs...)
	after := bd.IDs(bd.Filter(bd.OrderedAfter(p.Set, all), func(x bd.Bead) bool {
		return t.Kind != contract.KindLatch && t.Kind != contract.KindBuild && !slices.Contains(p.Releases, x.ID) && !(x.Kind == contract.KindErrand && slices.Contains(p.Released, x.ID))
	}))
	if len(after) > 0 {
		p.Refusals = append(p.Refusals, Refusal{Kind: OrderedAfter, Beads: after, Fix: "they are ordered after a bead this would close: withdraw them first, or drop that ordering with bd dep remove"})
	}
	return p, nil
}

// planBuild plans a single-Build withdraw (Spec mc-3cnhf.86): the Build alone, no
// sweep, no ordered-after refusal; the open Builds ordered after it are released.
// A bad input is a plain error, a refusal carries its fix, and nothing is written.
func planBuild(p *Plan, t bd.Bead, all []bd.Bead, o Opts) error {
	switch {
	case len(o.FRs) > 0 == o.NoFR:
		return fmt.Errorf("withdraw %s: name the dropped FRs with --fr <n>, or --no-fr for a redundant Build, not both and not neither", t.ID)
	case strings.TrimSpace(o.Why) == "":
		return fmt.Errorf("withdraw %s: a why is required", t.ID)
	}
	if len(o.FRs) > 0 {
		if err := planDrop(p, t, o); err != nil {
			return err
		}
	}
	p.Kind, p.Set = KindWithdraw, nil
	for _, id := range o.Also {
		if id == t.ID || slices.ContainsFunc(p.Set, func(x bd.Bead) bool { return x.ID == id }) {
			continue
		}
		i := slices.IndexFunc(all, func(x bd.Bead) bool { return x.ID == id })
		if i < 0 {
			return fmt.Errorf("withdraw %s: %s is not a bead", t.ID, id)
		}
		x := all[i]
		if x.Kind == contract.KindBuild && !x.Unclosed() && x.Parent == t.Parent && strings.HasPrefix(x.CloseReason, bd.WithdrawnReason) {
			continue // a re-run after a partial failure: this Also Build is already withdrawn
		}
		if x.Kind != contract.KindBuild || !x.Unclosed() || x.Draft() || x.Parent != t.Parent {
			return fmt.Errorf("withdraw %s: %s is not an unclosed, published Build of the same Checkpoint", t.ID, id)
		}
		p.Set = append(p.Set, x)
	}
	p.Set = append(p.Set, t) // the target closes last
	released := bd.Filter(all, func(x bd.Bead) bool {
		return x.Unclosed() && !slices.ContainsFunc(p.Set, func(c bd.Bead) bool { return c.ID == x.ID }) &&
			slices.ContainsFunc(p.Set, func(c bd.Bead) bool { return slices.Contains(x.BlockedBy, c.ID) })
	})
	// An Errand ordered after: build is released, not closed: its work is dropped, so
	// the plan sorts it apart for the human to withdraw with its own withdraw.
	p.ErrandReleases = bd.IDs(bd.Filter(released, func(x bd.Bead) bool { return x.Kind == contract.KindErrand }))
	p.BuildReleases = bd.IDs(bd.Filter(released, func(x bd.Bead) bool { return x.Kind != contract.KindErrand }))
	p.Critiques = bd.IDs(bd.Filter(all, func(x bd.Bead) bool {
		return x.Kind == contract.KindCritique && x.Parent == t.Parent && x.Unclosed() && !x.Draft() &&
			bd.NamesDroppedFR(x.Description, p.DroppedFRs)
	}))
	cp := slices.IndexFunc(all, func(x bd.Bead) bool { return x.ID == t.Parent })
	if cp < 0 {
		return nil
	}
	c := all[cp]
	if !c.Unclosed() {
		p.Refusals = append(p.Refusals, Refusal{Kind: LandedCheckpoint, Beads: []string{c.ID}, Fix: "a landed Checkpoint's Spec is never amended; file a new Signal for the change"})
		return nil
	}
	pivots, err := bd.OpenPivots(c.ID)
	if err != nil {
		return &planFailure{err}
	}
	if len(pivots) > 0 {
		p.Refusals = append(p.Refusals, Refusal{Kind: OpenPivot, Beads: bd.IDs(pivots), Fix: "triage the pivot first: pivot triage is the only writer of the Spec while the Checkpoint is frozen"})
	}
	var unclosed, built int
	for _, x := range all {
		if x.Kind != contract.KindBuild || x.Parent != c.ID {
			continue
		}
		if x.Unclosed() {
			unclosed++
		} else if strings.HasPrefix(x.CloseReason, bd.BuiltReason) {
			built++
		}
	}
	if unclosed == len(p.Set) && built == 0 {
		p.Refusals = append(p.Refusals, Refusal{Kind: LastUnbuiltBuild, Beads: bd.IDs(p.Set), Fix: "mugicrew withdraw " + c.ID})
	}
	return nil
}

// planDrop fills p.DroppedFRs and p.Amendments from o.FRs, each checked against the
// Spec's numbered FRs. A Spec-less Checkpoint, an unknown FR, or an FR another Build
// already dropped is a plain error; an FR this Build itself dropped (a re-run after a
// crash) is accepted, and its Amendment is written once.
func planDrop(p *Plan, t bd.Bead, o Opts) error {
	spec, ok, err := bd.SlicedSpecOf(t.Parent)
	if err != nil {
		return &planFailure{err}
	}
	if !ok {
		return fmt.Errorf("withdraw %s: --fr needs a Spec, and %s has none (a Rollback successor, Renumber or Surgery): use --no-fr", t.ID, t.Parent)
	}
	sb, err := bd.Show(spec)
	if err != nil {
		return &planFailure{err}
	}
	cs, err := bd.Comments(spec)
	if err != nil {
		return &planFailure{err}
	}
	have, dropped := bd.SpecFRs(sb.Description), bd.DroppedFRs(cs)
	for _, n := range o.FRs {
		switch by := dropped[n]; {
		case !slices.Contains(have, n):
			return fmt.Errorf("withdraw %s: --fr %d is not a numbered Functional Requirement of %s", t.ID, n, spec)
		case by != "" && by != t.ID:
			return fmt.Errorf("withdraw %s: FR %d is already dropped by %s", t.ID, n, by)
		}
	}
	p.DroppedFRs = slices.Compact(slices.Sorted(slices.Values(o.FRs)))
	for _, n := range p.DroppedFRs {
		p.Amendments = append(p.Amendments, bd.DropAmendment(t.ID, n, o.Why))
	}
	return nil
}

// planRelease fills p.Chains, p.Errands, p.Locked (under Require Initiatives every
// unclosed member except an Errand, ADR 0349) and p.Released, and refuses a --release
// naming a locked head. A name that is no unclosed member chain head or member Errand
// of the Initiative is a plain error.
func planRelease(p *Plan, all []bd.Bead, release []string) error {
	for _, m := range all {
		if m.Parent == p.Target && bd.IsChainHead(m, all) {
			p.Chains = append(p.Chains, Chain{m, bd.IDs(bd.WithdrawSet(m.ID, all))})
		}
		if isMemberErrand(m, p.Target) {
			p.Errands = append(p.Errands, m)
		}
	}
	if required() {
		for _, m := range all {
			if m.Parent == p.Target && m.Unclosed() {
				if why := bd.ReleaseRequiredWhy(m); why != "" {
					p.Locked = append(p.Locked, Lock{m.ID, why})
				}
			}
		}
	}
	for _, h := range release {
		i := slices.IndexFunc(all, func(b bd.Bead) bool { return b.ID == h })
		if i < 0 || all[i].Parent != p.Target || !bd.IsChainHead(all[i], all) && !isMemberErrand(all[i], p.Target) {
			return fmt.Errorf("--release %s: not an unclosed member chain head or member Errand of %s", h, p.Target)
		}
		if j := slices.IndexFunc(p.Locked, func(l Lock) bool { return l.Head == h }); j >= 0 {
			p.Refusals = append(p.Refusals, Refusal{Kind: ReleaseLocked, Beads: []string{h}, Fix: p.Locked[j].Why})
		} else if !slices.Contains(p.Released, h) {
			p.Released = append(p.Released, h)
		}
	}
	return nil
}

// isMemberErrand reports whether m is an unclosed Errand directly under initiative.
func isMemberErrand(m bd.Bead, initiative string) bool {
	return m.Kind == contract.KindErrand && m.Parent == initiative && m.Unclosed()
}

// Withdraw closes head (a chain head or an Errand), its unclosed caused-by predecessors
// and every unclosed bead under them, leaves first and head last, with reason
// withdrawn and no successor. The Errands ordered after what it closes close first,
// with reason withdrawn: <head>.
func Withdraw(head string, o Opts) (Result, error) { return run(head, KindWithdraw, o) }

// Cancel closes an Initiative's unclosed member Errands first, with reason
// withdrawn: <initiative>, then its member chains, with reason cancelled:
// <initiative>, and the Initiative last and alone, with reason cancelled: <o.Why>.
// An empty or whitespace-only Why is refused before anything is planned or closed.
func Cancel(initiative string, o Opts) (Result, error) {
	if strings.TrimSpace(o.Why) == "" {
		return Result{}, fmt.Errorf("cancel %s: a why is required", initiative)
	}
	return run(initiative, KindCancel, o)
}

func run(target string, want Kind, o Opts) (Result, error) {
	all, err := bd.ListAll()
	if err != nil {
		return Result{}, failed(want, bd.Bead{ID: target}, "read", err, nil, nil)
	}
	p, err := plan(target, all, o)
	if err != nil {
		var pe *planFailure
		if errors.As(err, &pe) { // a read that failed, not a bad target
			return Result{}, failed(want, bd.Bead{ID: target}, "plan", err, nil, nil)
		}
		return Result{}, err
	}
	if p.Kind != want {
		return Result{}, fmt.Errorf("%s: %s is a %s target, use that verb", want, target, p.Kind)
	}
	if len(p.Refusals) > 0 {
		return Result{}, refuse(p)
	}
	// The fence (Spec D3): from here no claim can take a bead about to close.
	t := p.Set[len(p.Set)-1]
	f, blocked, err := fence(p.Set)
	if err != nil {
		f.drop()
		return Result{}, failed(want, t, "fence", err, nil, nil)
	}
	if blocked != "" {
		f.drop()
		fix := inFlightFix
		if i := slices.IndexFunc(p.Set, func(x bd.Bead) bool { return x.ID == blocked }); i >= 0 && isHITL(p.Set[i]) {
			fix = sessionFix
		}
		p.Refusals = []Refusal{{Kind: InFlight, Beads: []string{blocked}, Fix: fix}}
		return Result{}, refuse(p)
	}
	all, err = bd.ListAll()
	if err != nil {
		f.drop()
		return Result{}, failed(want, t, "fence", err, nil, nil)
	}
	if o.Reread != nil {
		if o.InFlight, err = o.Reread(); err != nil {
			f.drop()
			return Result{}, failed(want, t, "fence", err, nil, nil)
		}
	}
	p2, err := plan(target, all, o)
	if err == nil && !slices.Equal(bd.IDs(p2.Set), bd.IDs(p.Set)) {
		err = errors.New("the closing set changed under the fence, try again")
	}
	if err != nil {
		f.drop()
		return Result{}, failed(want, t, "fence", err, nil, nil)
	}
	p = p2
	if len(p.Refusals) > 0 {
		f.drop()
		return Result{}, refuse(p)
	}
	inv, err := takeInventory(p.Set, o)
	if err != nil {
		f.drop()
		return Result{}, failed(p.Kind, t, "inventory", err, nil, nil)
	}
	if inv.Loses() && !o.Discard { // the CLI's safeguard, a view: nothing is logged
		f.drop()
		return Result{}, &DiscardRequiredError{Verb: string(p.Kind), Target: target, Inventory: inv, DropPlan: DropPlan{Closing: buildClosing(p), Releases: p.BuildReleases, ErrandReleases: p.ErrandReleases, Amendments: p.Amendments, Critiques: p.Critiques}}
	}
	for i, h := range p.Released {
		if err := bd.ReleaseChainUnder(h, bd.AcceptedRace("0466", "3: withdraw release")); err != nil {
			f.drop()
			return Result{Released: p.Released[:i]}, failed(p.Kind, t, "release "+h, err, nil, p.Released[:i])
		}
	}
	// A Build withdraw's drop: each FR's Amendment goes on the Spec before the Build
	// closes, so a closed Build means the drop finished and a re-run converges.
	if len(p.Amendments) > 0 {
		spec, _, err := bd.SlicedSpecOf(t.Parent)
		if err != nil {
			f.drop()
			return Result{}, failed(p.Kind, t, "amend", err, nil, nil)
		}
		for i, n := range p.DroppedFRs {
			if err := bd.CommentOnce(spec, bd.DropAmendmentPrefix(target, n), p.Amendments[i]); err != nil {
				f.drop()
				return Result{}, failed(p.Kind, t, fmt.Sprintf("amend FR %d", n), err, nil, nil)
			}
		}
	}
	if len(p.Critiques) > 0 { // after the Amendments, before the Build(s): a re-run skips the closed ones
		if err := bd.ForceCloseAll(p.Critiques, bd.WithdrawnReason); err != nil {
			f.drop()
			return Result{}, failed(p.Kind, t, "close critiques", err, p.Critiques, nil)
		}
	}
	ids := bd.IDs(p.Set)
	reason := bd.WithdrawnReason
	if p.Kind == KindCancel {
		reason = "cancelled: " + target
	}
	// a cancel closes the Initiative itself last and alone, with the human's why
	var last string
	if p.Kind == KindCancel {
		last = "cancelled: " + o.Why
	}
	// D4: the swept and before-closed Errands (a cancel's member Errands) close first
	// with the reason naming the target, then the rest.
	errands := slices.Clone(p.Withdrawn)
	for _, w := range p.Swept {
		errands = append(errands, w.Bead.ID)
	}
	swept := slices.Clone(errands)
	for _, w := range p.Before {
		errands = append(errands, w.Bead.ID)
	}
	if len(errands) > 0 {
		if err := bd.ForceCloseAll(errands, "withdrawn: "+target); err != nil {
			f.dropAfterClose()
			return Result{}, failed(p.Kind, t, "close", err, ids, nil)
		}
	}
	rest := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(errands, id) })
	if t.Kind == contract.KindBuild && len(rest) > 1 { // the Also Builds close first, the target last
		if err := bd.ForceCloseAll(rest[:len(rest)-1], reason); err != nil {
			f.dropAfterClose()
			return Result{}, failed(p.Kind, t, "close", err, ids, nil)
		}
		rest = rest[len(rest)-1:]
	}
	if last != "" {
		rest = rest[:len(rest)-1] // the Initiative is the set's last bead
	}
	if len(rest) > 0 || last == "" {
		if err := bd.ForceCloseAll(rest, reason); err != nil {
			f.dropAfterClose()
			return Result{Released: p.Released}, failed(p.Kind, t, "close", err, ids, p.Released)
		}
	}
	if last != "" {
		if err := bd.ForceCloseAll([]string{target}, last); err != nil {
			f.dropAfterClose()
			return Result{Released: p.Released}, failed(p.Kind, t, "close", err, ids, p.Released)
		}
	}
	attrs := append(eventlog.BeadAttrs(t), "closed", ids, "reason", reason)
	if p.Kind == KindCancel {
		attrs = append(attrs, "released", append([]string{}, p.Released...))
	} else {
		attrs = append(attrs, "swept", append([]string{}, swept...),
			"swept_before", append([]string{}, errands[len(swept):]...), "left_open", bd.IDs(heldErrands(p.LeftOpen)))
		if len(p.Releases) > 0 {
			attrs = append(attrs, "released", p.Releases)
		}
		if t.Kind == contract.KindBuild {
			attrs = append(attrs, "why", o.Why, "released", append([]string{}, p.BuildReleases...), "released_errands", append([]string{}, p.ErrandReleases...), "dropped_frs", append([]int{}, p.DroppedFRs...), "critiques", append([]string{}, p.Critiques...))
		}
	}
	slog.Info(string(p.Kind)+".done", attrs...)
	removed, kept := cleanup(inv, target, p.Set)
	f.release() // D6: close → cleanup → release, so no claim lands on a bead mid-cleanup
	return Result{Closed: ids, Released: p.Released, Swept: p.Swept, Before: p.Before, LeftOpen: p.LeftOpen, Holds: p.Releases, LatchReleases: p.LatchReleases, BuildReleases: p.BuildReleases, ErrandReleases: p.ErrandReleases, DroppedFRs: p.DroppedFRs, Amendments: p.Amendments, Critiques: p.Critiques, Removed: removed, Kept: kept}, nil
}

const (
	inFlightFix = "abort the running effort first (x in the TUI, or mugicrew abort), then try again"
	sessionFix  = "finish or drop its session first (x in the TUI), then try again"
)

// inFlightRefusals is one InFlight Refusal per fix: a HITL bead (an Errand) is walked
// in a session, any other busy bead is an AFK effort.
func inFlightRefusals(busy []bd.Bead) []Refusal {
	var afk, hitl []bd.Bead
	for _, b := range busy {
		if isHITL(b) {
			hitl = append(hitl, b)
		} else {
			afk = append(afk, b)
		}
	}
	var out []Refusal
	if len(afk) > 0 {
		out = append(out, Refusal{Kind: InFlight, Beads: bd.IDs(afk), Fix: inFlightFix})
	}
	if len(hitl) > 0 {
		out = append(out, Refusal{Kind: InFlight, Beads: bd.IDs(hitl), Fix: sessionFix})
	}
	return out
}

func heldErrands(hs []bd.Held) []bd.Bead {
	out := make([]bd.Bead, len(hs))
	for i, h := range hs {
		out[i] = h.Bead
	}
	return out
}

// refuse records <verb>.refused on the target and returns p's refusals as an error.
func refuse(p Plan) error {
	var reasons, blocking, mrs []string
	for _, r := range p.Refusals {
		if !slices.Contains(reasons, r.Reason(p.Kind)) {
			reasons = append(reasons, r.Reason(p.Kind))
		}
		blocking = append(blocking, r.Beads...)
		if r.MR != "" {
			mrs = append(mrs, r.MR)
		}
	}
	t := p.Set[len(p.Set)-1]
	attrs := append(eventlog.BeadAttrs(t), "reason", strings.Join(reasons, "; "), "blocking", blocking)
	if len(mrs) > 0 {
		attrs = append(attrs, "mr", strings.Join(mrs, ", "))
	}
	slog.Warn(string(p.Kind)+".refused", attrs...)
	e := &RefusedError{Verb: string(p.Kind), Target: p.Target, Refusals: p.Refusals}
	e.DropPlan = DropPlan{Closing: buildClosing(p), Releases: p.BuildReleases, ErrandReleases: p.ErrandReleases, Amendments: p.Amendments, Critiques: p.Critiques}
	return e
}

// buildClosing is the Builds a Build withdraw closes; nil for any other verb.
func buildClosing(p Plan) []string {
	if len(p.Set) == 0 || p.Set[len(p.Set)-1].Kind != contract.KindBuild {
		return nil
	}
	return bd.IDs(p.Set)
}

// held is the verb's fence: a liveness hold on every bead of the closing set and
// a status CAS on each open HITL one.
type held struct {
	holds []*liveness.Hold
	cas   []string
}

// fence takes the holds and CAS claims over set. A bead another dispatcher holds
// or claimed (a CAS mismatch) is returned as blocked; any other failure to take a
// hold (no lock dir) or a claim (bd broke) is err. Either way everything taken so far is still in f for drop to undo.
func fence(set []bd.Bead) (f *held, blocked string, err error) {
	f = &held{}
	for _, b := range set {
		h, err := acquire(b.ID)
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
			return f, b.ID, nil
		}
		if err != nil {
			return f, "", fmt.Errorf("hold %s: %w", b.ID, err)
		}
		f.holds = append(f.holds, h)
	}
	for _, b := range set {
		if b.Status != "open" || !isHITL(b) {
			continue
		}
		if err := bd.Claim(b.ID); err != nil {
			if errors.Is(err, bd.ErrClaimedSince) || errors.As(err, new(*bd.HeldError)) {
				return f, b.ID, nil
			}
			return f, "", fmt.Errorf("claim %s: %w", b.ID, err)
		}
		f.cas = append(f.cas, b.ID)
	}
	return f, "", nil
}

// release drops the holds; the CAS claims stay (their beads are closed).
func (f *held) release() {
	for _, h := range f.holds {
		h.Release()
	}
}

// drop undoes the fence: the CAS claims back to open, then the holds released.
func (f *held) drop() { f.dropExcept(nil) }

// dropAfterClose is drop after a close that failed part-way: bd close is not
// atomic and bd unclaim resets a bead to open, so a CAS'd bead a re-read finds
// closed stays closed. A re-read that fails unclaims them all.
func (f *held) dropAfterClose() {
	now, err := bd.ListAll()
	if err != nil {
		f.drop()
		return
	}
	var closed []string
	for _, b := range now {
		if !b.Unclosed() && slices.Contains(f.cas, b.ID) {
			closed = append(closed, b.ID)
		}
	}
	f.dropExcept(closed)
}

func (f *held) dropExcept(skip []string) {
	for _, id := range f.cas {
		if slices.Contains(skip, id) {
			continue
		}
		_ = bd.Unclaim(id) // best effort: a bead that did not revert is a bd fault to surface by hand
	}
	f.release()
}

func isHITL(b bd.Bead) bool {
	return registry.IsMode(b.ID, b.Kind, b.Labels, registry.HITL)
}

// failed records <verb>.failed at Error and returns err. On a close, closed names
// the ids a re-read finds closed after all (bd close is not atomic). A cancel also
// names the chains it had released by then.
func failed(k Kind, t bd.Bead, step string, err error, tried, released []string) error {
	attrs := append(eventlog.BeadAttrs(t), "step", step, "err", err.Error())
	if tried != nil {
		now, _ := bd.ListAll()
		done := []string{}
		for _, b := range now {
			if !b.Unclosed() && slices.Contains(tried, b.ID) {
				done = append(done, b.ID)
			}
		}
		attrs = append(attrs, "closed", done)
	}
	if k == KindCancel {
		attrs = append(attrs, "released", append([]string{}, released...))
	}
	slog.Error(string(k)+".failed", attrs...)
	return err
}

// landingRefusals is Spec D2: an open Landing in the set, or a Landing (the
// container's newest) or Rollback whose recorded MR the Forge may still merge,
// refuses so the Forge cannot merge work the graph dropped. The MR is confirmed by
// a Forge read, never a write; a failed read refuses too. The local land strategy
// has no MR, so only the open Landing applies.
func landingRefusals(set, all []bd.Bead, verb Kind) ([]Refusal, error) {
	var out []Refusal
	var maybe []bd.Bead // Landings and Rollbacks whose MR may be open
	for _, m := range set {
		var kids []bd.Bead
		for _, x := range all {
			if x.Parent == m.ID && x.Kind == contract.KindLanding {
				kids = append(kids, x)
			}
		}
		l, ok := bd.NewestLanding(kids)
		switch {
		case ok && l.Open():
			rf := Refusal{Kind: OpenLanding, Beads: []string{l.ID}, Fix: "let the Landing finish or close it"}
			if path, iid := git.RecordedMRPath(l.Description); iid != 0 {
				rf.MR = git.MRRef(path, iid)
				rf.Fix = fmt.Sprintf("close %s on the Forge, then %s again, or %s", rf.MR, verb, rf.Fix)
			}
			out = append(out, rf)
		case ok && mrMayBeOpen(l):
			maybe = append(maybe, l)
		}
		if m.Kind == contract.KindRollback && git.RecordedMR(m.Description) != 0 {
			maybe = append(maybe, m)
		}
	}
	if len(maybe) == 0 {
		return out, nil
	}
	name, err := strategyName()
	if err != nil {
		return nil, &planFailure{err}
	}
	if name != git.LandStrategyGitlab {
		return out, nil
	}
	for _, m := range maybe {
		path, iid := git.RecordedMRPath(m.Description)
		ref := git.MRRef(path, iid)
		var r git.Repo
		switch m.Kind {
		case contract.KindLanding:
			c, _ := containerOf(m, set)
			r, _ = repoDirOf(c)
		default:
			r, _ = repoDirOf(decidingBead(m, all))
		}
		proj, err := git.SameHostProject(r, projectOf)
		if err == nil {
			var mr *forge.MR
			if mr, err = getMR(proj, iid); err == nil {
				if mr.State == forge.StateOpened {
					out = append(out, Refusal{OpenLanding, []string{m.ID},
						fmt.Sprintf("close %s on the Forge, then %s again", ref, verb), ref})
				}
				continue
			}
		}
		out = append(out, Refusal{OpenLanding, []string{m.ID},
			fmt.Sprintf("can't confirm %s is closed (%v): check the Forge, then %s again", ref, err, verb), ref})
	}
	return out, nil
}

// planFailure is a plan that could not be read (the land strategy), which run
// records as <verb>.failed step plan; a bad target is a plain error with no event.
type planFailure struct{ err error }

func (e *planFailure) Error() string { return e.err.Error() }
func (e *planFailure) Unwrap() error { return e.err }

// decidingBead is the one bead a Rollback's context and repo are read from, as
// Jinbe reads them: the Rollback when it carries a repo: stamp, else the
// Checkpoint it rolled back (a bare Rollback copies no labels, ADR 0157).
func decidingBead(rb bd.Bead, all []bd.Bead) bd.Bead {
	if bd.RepoStampOf(rb) != "" {
		return rb
	}
	for _, id := range rb.Related {
		i := slices.IndexFunc(all, func(x bd.Bead) bool { return x.ID == id && x.Kind == contract.KindCheckpoint })
		if i >= 0 {
			return all[i]
		}
	}
	return rb
}

// mrMayBeOpen reads the graph proxy: l records an MR: line and did not close
// landed: or obsolete: merge request closed.
func mrMayBeOpen(l bd.Bead) bool {
	return git.RecordedMR(l.Description) != 0 &&
		!strings.HasPrefix(l.CloseReason, "landed: ") && !strings.HasPrefix(l.CloseReason, "obsolete: merge request closed")
}

// containerOf is the member of set that parents l.
func containerOf(l bd.Bead, set []bd.Bead) (bd.Bead, bool) {
	i := slices.IndexFunc(set, func(x bd.Bead) bool { return x.ID == l.Parent })
	if i < 0 {
		return bd.Bead{}, false
	}
	return set[i], true
}
