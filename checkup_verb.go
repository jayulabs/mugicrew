package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/hitlclaim"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/peerliveness"
	"jayulabs.org/mugicrew/session"
)

// checkupIO is runCheckup's chopper and session seams, a var so main's tests script
// them; its bd reads and writes go through bd itself, which a test seeds with a
// bdtest graph.
type checkupIO struct {
	Refusal func(target bd.Bead) error
	Launch  func(checkupID string, detach bool) error
}

var checkupSeams = checkupIO{
	Refusal: chopper.CheckupRefusal,
	Launch:  launchCheckup,
}

const checkupUsage = "usage: mugicrew checkup <bead> [--problem \"<one line>\"] [--detach]"

// runCheckup is `mugicrew checkup <bead> [--problem P]` (ADR 0274 §1): it reads the
// target, refuses or finds-or-files its Checkup, fences the target with
// paused:checkup, then starts (or resumes) the HITL session and attaches the
// terminal. With --detach it starts or resumes the session, skips the attach, prints
// one line naming the Checkup and exits 0. Every refusal is exit 1; there is no --force.
func runCheckup(argv []string, out, errw io.Writer) int {
	if len(argv) > 0 && argv[0] == "close" {
		return runCheckupClose(argv[1:], errw)
	}
	fs := flag.NewFlagSet("checkup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	problem := fs.String("problem", "", "the symptom, one line")
	detach := fs.Bool("detach", false, "start or resume the session without attaching")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil {
		fmt.Fprintln(errw, checkupUsage)
		return 1
	}
	ckID, err := checkup(checkupSeams, id, *problem, *detach)
	if err != nil {
		fmt.Fprintln(errw, err)
		return 1
	}
	if *detach {
		fmt.Fprintf(out, "%s: session running, detached\n", ckID)
	}
	return 0
}

var checkupCloseUsage = fmt.Sprintf("usage: mugicrew checkup close <checkup> --reason \"%s <what changed>\" | \"%s <why>\"",
	chopper.ReasonRepaired, chopper.ReasonNotABeadFault)

// runCheckupClose is `mugicrew checkup close <checkup> --reason R`: Chopper's one
// Checkup close. It refuses a bead that is not an open Checkup and any reason but
// repaired: or not a bead fault: with a detail (dropped is the TUI's), writing
// nothing; every refusal is exit 1. Otherwise it closes through the shared closer.
func runCheckupClose(argv []string, errw io.Writer) int {
	fs := flag.NewFlagSet("checkup close", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	reason := fs.String("reason", "", "the close reason")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil || !chopper.SessionReasonOK(*reason) {
		fmt.Fprintln(errw, checkupCloseUsage)
		return 1
	}
	var ck bd.Bead
	rows, err := bd.ListByID([]string{id})
	if err == nil && len(rows) == 0 {
		err = fmt.Errorf("no such bead %s", id)
	}
	if err == nil {
		ck = rows[0]
	}
	if err == nil && ck.Kind != contract.KindCheckup {
		err = fmt.Errorf("%s is a %s, not a Checkup", id, ck.Kind)
	}
	if err == nil && !ck.Open() {
		err = fmt.Errorf("%s is already closed", id)
	}
	if err != nil {
		fmt.Fprintln(errw, err)
		fmt.Fprintln(errw, checkupCloseUsage)
		return 1
	}
	if err := chopper.CloseCheckup(chopper.CheckupClosing{Close: bd.Close, OpenOn: bd.OpenCheckupOn, Unpause: bd.Unpause}, ck, *reason); err != nil {
		fmt.Fprintln(errw, err)
		return 1
	}
	return 0
}

// checkup files or finds the target's Checkup, fences the target and launches the
// session; it returns the Checkup's id.
func checkup(x checkupIO, id, problem string, detach bool) (string, error) {
	target, err := bd.Show(id)
	if err != nil {
		return "", err
	}
	ckID, err := chopper.FileCheckup(chopper.CheckupFiling{Refusal: x.Refusal, OpenOn: bd.OpenCheckupOn, New: bd.NewCheckupUnder, Fence: bd.Pause}, target, problem)
	if err != nil {
		return "", err
	}
	return ckID, x.Launch(ckID, detach)
}

// checkupLaunchIO is launchCheckup's seams, a var so main's tests script them.
type checkupLaunchIO struct {
	Lock    func(id string) (release func(), err error)
	Prepare func(id string) error // read, claim, start or resume: everything under the lock
	Attach  func(id string) error
}

var checkupLaunchSeams = checkupLaunchIO{
	Lock:    launchlock.Lock,
	Prepare: prepareCheckup,
	Attach:  attachSession,
}

// launchCheckup starts the Checkup's HITL session on the repo's tmux server, or
// resumes an exited one, and attaches this terminal to it. It holds the bead's
// launch lock around its own read, claim and start, so it cannot delete a racing
// launcher's Drafts, and releases it before attaching, so an attached terminal
// never blocks another launcher (ADR 0440 (mugicrew-every-hitl-launch-holds-a-per-
// bead-launch-lock…) §2, §5). It stays off the shared launch path.
func launchCheckup(id string, detach bool) error {
	return launchCheckupWith(checkupLaunchSeams, id, detach)
}

// With detach the session is started or resumed and the attach is skipped.
func launchCheckupWith(x checkupLaunchIO, id string, detach bool) error {
	release, err := x.Lock(id)
	if err != nil {
		return err
	}
	err = x.Prepare(id)
	release()
	if err != nil {
		return err
	}
	if detach {
		return nil
	}
	return x.Attach(id)
}

// attachSession attaches this terminal: by switch-client from inside the private
// server, else by an attach-session as bare mugicrew does.
func attachSession(id string) error {
	if inside, err := session.Inside(); err == nil && inside {
		return session.SwitchTo(id)
	}
	return session.Attach(id)
}

// prepareCheckup reads the Checkup and its session and starts or resumes it.
func prepareCheckup(id string) error {
	b, err := bd.Show(id)
	if err != nil {
		return err
	}
	all, err := session.Sessions()
	if err != nil {
		return err
	}
	ctx := newCtx()
	switch s := all[id]; s.State {
	case session.Alive:
	case session.Exited:
		pctx, err := ctx.ForProfile(s.Profile)
		if err := launch.RefuseProfile(b, s.Profile, "resume", err); err != nil {
			return err
		}
		if err := session.Resume(b, s, pctx.Harness()); err != nil {
			return err
		}
	default:
		if err := startCheckup(ctx, b); err != nil {
			return err
		}
	}
	return nil
}

// startCheckup claims b (unless it is an idle in_progress Checkup being rejoined)
// and starts its session; a failed start releases the claim (ADR 0034).
func startCheckup(ctx appCtx, b bd.Bead) error {
	pctx, profile, err := ctx.ForKind(b.Kind)
	if err := launch.RefuseProfile(b, profile, "hitl", err); err != nil {
		return err
	}
	if b.Status == "in_progress" && bd.ClaimedElsewhere(b.Assignee) {
		if err := takeOverCheckup(takeoverSeams, b); err != nil {
			return err
		}
	}
	lc, err := chopper.Chopper{}.Launch(contract.WithClosingLine(pctx), contract.Bead{ID: b.ID, Kind: b.Kind})
	if err != nil {
		return err
	}
	ac, ok := lc.(contract.AgentCommand)
	if !ok {
		return fmt.Errorf("checkup: expected an agent command, got %T", lc)
	}
	ac.Profile = profile
	claim := b.Status != "in_progress"
	if claim {
		if err := hitlclaim.Take(b.ID); err != nil {
			var held *bd.HeldError
			var refusal *hitlclaim.Refusal
			if errors.As(err, &refusal) {
				return refusal
			}
			if errors.As(err, &held) {
				return fmt.Errorf("%s is claimed by %s — not launched", b.ID, held.Holder)
			}
			return fmt.Errorf("claim: %w", err)
		}
	}
	if err := session.Start(b, ac); err != nil {
		if claim {
			_ = bd.Unclaim(b.ID) // ponytail: a failed release strands the claim; bd unclaim by hand
		}
		return err
	}
	return nil
}

// takeoverIO is takeOverCheckup's seams, a var so main's tests script them.
type takeoverIO struct {
	Records  func() (map[string]peerliveness.Record, error)
	Now      func() time.Time
	Hold     func() string
	Confirm  func(prompt string) bool
	Handover func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error)
}

var takeoverSeams = takeoverIO{
	Records: peerliveness.Read,
	Now:     time.Now,
	Hold:    func() string { return eventlog.CurrentSyncStatus().HoldReason() },
	Confirm: func(prompt string) bool {
		fmt.Fprint(os.Stderr, prompt)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		return strings.EqualFold(strings.TrimSpace(line), "y")
	},
	Handover: func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
		return chopper.HandoverClaim(os.Getenv("BEADS_DIR"), b, holder)
	},
}

// takeOverCheckup is the CLI arm of the handover (Spec mc-wuaek.26 D6): b is an in_progress
// Checkup another Device's actor claims. A fresh no-session reading asks "take over <id> from
// <device>? [y/N]" and y hands the claim over; any other reading refuses in one line naming
// it. n, a held sync, or a lost handover leaves the claim as it was, and the launch is refused.
func takeOverCheckup(x takeoverIO, b bd.Bead) error {
	recs, err := x.Records()
	if err != nil {
		return fmt.Errorf("%s is claimed by %s — not taken over: reading its Device's liveness: %w", b.ID, b.Assignee, err)
	}
	res := peerliveness.Reading(b, recs, x.Now())
	if res.State != peerliveness.NoSession {
		return fmt.Errorf("%s is claimed by %s (%s) — not taken over", b.ID, b.Assignee, res.Text())
	}
	if why := x.Hold(); why != "" {
		return errors.New(why)
	}
	if !x.Confirm(fmt.Sprintf("take over %s from %s? [y/N] ", b.ID, res.Device)) {
		return fmt.Errorf("%s stays claimed by %s — not taken over", b.ID, b.Assignee)
	}
	out, err := x.Handover(b, b.Assignee)
	return graphsync.HandoverRefusal(out, err, b.ID, b.Assignee)
}
