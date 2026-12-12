// Package runnow is the TUI's run-now (enter on an AFK row) without the TUI: the
// press-time eligibility judgement, the claim and the detached host spawn, shared by
// the TUI key and any CLI caller. The TUI keeps its dialogs and its wait on the host.
package runnow

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/registry"
	"jayulabs.org/mugicrew/route"
	"jayulabs.org/mugicrew/selfexe"
	"jayulabs.org/mugicrew/session"
)

// IO is run-now's I/O: seams so a test fakes each. Hint is the caller's words for a
// not-runnable verdict (the TUI's causeHint), so the refusal wording lives once.
type IO struct {
	StampModes func([]bd.Bead)
	Sessions   func() (map[string]session.Info, error)
	Orphans    func([]bd.Bead) map[string]bool
	LandHold   func() string
	NewView    func(efforts func() *git.EffortSet, seed ...[]bd.Bead) loop.View
	Claim      func(bd.Bead) (*liveness.Hold, error)
	TreeDirty  func(path string) (bool, error)
	DropOrphan func(path string) error
	// WorktreeOn finds the tree holding a branch; nil is contexts.WorktreeOn, the ambient repo.
	WorktreeOn func(owner bd.Bead, branch string) (git.Holder, bool, error)
	Launch     func() launch.IO
	CommonDir  func() (string, error)
	StartHost  func(*exec.Cmd) error
	Hint       func(bd.Bead, loop.Verdict) string
}

// InitiativeRefusal is the refusal for an Initiative, which has no effort to run.
func InitiativeRefusal(id string) string {
	return id + " is an Initiative — a container with no effort to run"
}

// Result is a run-now claim: Status is the refusal in the TUI's words ("" once
// claimed), Crew and Effort the claimed effort.
type Result struct {
	Status string
	Crew   contract.Crewmate
	Effort dispatch.Inflight
}

// Claimed is whether the bead was claimed.
func (r Result) Claimed() bool { return r.Crew != nil }

// Run is the press's background half: the legacy-task refusal, then Claim.
func Run(io IO, ctx contract.Ctx, b bd.Bead, crews map[string]contract.Crewmate, force bool) Result {
	if err := bd.RefuseLegacyTasks(""); err != nil {
		return Result{Status: err.Error()}
	}
	return Claim(io, ctx, b, crews, force)
}

// MemoEfforts wraps read so the first call per press pays for the git and config reads; a
// failed read yields nil, which the view reads afresh and so surfaces as an error.
func MemoEfforts(read func() (*git.EffortSet, error)) func() *git.EffortSet {
	once := sync.OnceValues(read)
	return func() *git.EffortSet {
		set, err := once()
		if err != nil {
			return nil
		}
		return set
	}
}

// Claim is the press-time eligibility re-check, the crewmate lookup, the AFK pool
// check, dispatch's profile gate (an unrunnable Agent Profile pauses b
// paused:profile, a runnable one lifts it, ADR 0123 §3), the kept-tree drop and the
// claim, in that order. force is the one bit for a confirmed run ahead of open
// blockers or behind mainline. A claimed Result has a crewmate and the minted Inflight.
func Claim(io IO, ctx contract.Ctx, b bd.Bead, crews map[string]contract.Crewmate, force bool) Result {
	fail := func(err error) Result { return Result{Status: "run-now: " + err.Error()} }
	refuse := func(s string) Result { return Result{Status: s} }
	// Press-time eligibility is the authoritative gate: bd ready is an I/O read
	// re-checked now, so a one-refresh-stale row can't run a since-drained bead.
	ready, err := bd.Ready()
	if err != nil {
		return fail(err)
	}
	// Widened as the loop's is (Spec D6): bd ready hides an Errand-held Checkpoint.
	open, err := bd.OpenList()
	if err != nil {
		return fail(err)
	}
	ready = loop.Readmit(ready, open)
	if force && !inFrontier(b.ID, ready) { // the human confirmed running it ahead of its open blockers (ADR 0142 §7)
		ready = append(slices.Clip(ready), b)
	}
	// The pause labels come from this fresh read too: a manual pause added, or a
	// foreign-hold lifted, since the last refresh is honoured now.
	if i := slices.IndexFunc(ready, func(r bd.Bead) bool { return r.ID == b.ID }); i >= 0 {
		b.Labels = ready[i].Labels
	}
	inProgress, err := bd.InProgress()
	if err != nil {
		return fail(err)
	}
	io.StampModes(slices.Concat(open, inProgress)) // this press's mode: IsAFKLeaf and CountInflight read it (Spec D4)
	// The paused list plus in-progress rows seed the view, so the inherited-pause walk
	// (ADR 0081 §7) answers them without a bd show; any other hop is read through the view.
	paused, err := bd.PausedList()
	if err != nil {
		return fail(err)
	}
	view := io.NewView(MemoEfforts(bd.EffortRefsAcross), slices.Concat(paused, inProgress), ready)
	in := loop.Inputs{Force: force, SyncHold: eventlog.CurrentSyncStatus().HoldReason(), LandHold: io.LandHold()}
	if bd.SyncRemote() { // the press reads fresh: a stamp written since the last refresh counts
		in.Device = bd.DeviceName()
		in.Gates = func(p bd.Bead) (string, error) { id, _, err := bd.PivotCheckpoint(p.ID); return id, err }
	}
	v, err := loop.Judge(b, loop.ModeRunNow, ready, in, view)
	if err != nil {
		return fail(err)
	}
	if v.Cause == loop.CauseForeignLanding {
		if err := bd.HoldForeign(b, v.Foreign); err != nil && err != error(v.Foreign) { // HoldForeign returns the refusal itself on the call that files the Errand
			return fail(err)
		}
	}
	if !v.Runnable {
		return refuse(io.Hint(b, v))
	}
	e, err := registry.Lookup(b.Kind)
	if err != nil {
		return fail(err)
	}
	crew, ok := crews[e.Owner]
	if !ok {
		return refuse(fmt.Sprintf("run-now: no crewmate %q wired for %s", e.Owner, b.ID))
	}
	// Re-derive the AFK pool's in-flight total from bd and honor the pool BEFORE
	// claiming (Spec FR9). The loop and TUI are separate processes coordinating
	// only through bd, so the trigger reuses the loop's own CountInflight and Pool —
	// the same sources the loop reads, never re-spelled — counting every owner's AFK
	// against the layered pool size (local override, then the Workspace's config.toml,
	// then 3; ADR 0110), re-read on every press.
	// ponytail: this is a check-then-claim across two processes, NOT atomic — bd has no
	// claim-if-under-pool primitive, so loop and TUI reading the same count on one tick
	// can overshoot the pool by one. Accepted: the land lock is the safety rule (ADR 0102), the
	// pool only a throughput/cost budget the next tick re-reads (Spec FR34); NO
	// cross-process lock is added (Spec FR22, ADR 0070 §4).
	root, _ := git.RepoRoot() // unresolved ⇒ "" ⇒ the layers read relative to cwd, never a refusal
	if n, pool := loop.CountInflight(inProgress, io.Orphans(inProgress)), loop.Pool(root); n >= pool {
		return refuse(fmt.Sprintf("AFK pool full (%d/%d) — %s will run once an AFK effort finishes", n, pool, b.ID))
	}
	if refused, err := dispatch.Admit(ctx, b, bd.Pause); err != nil {
		return fail(errors.Join(refused, err))
	} else if refused != nil {
		return refuse("run-now: " + refused.Error() + " — paused " + b.ID)
	}
	// The profile runs again, the loop's lift condition, so a retry lifts its pause now.
	if bd.PausedBy(b, bd.PausedProfile) {
		if err := bd.Unpause(b.ID, bd.PausedProfile); err != nil {
			return fail(err)
		}
		slog.Info("effort.resumed", append(eventlog.BeadAttrs(b), "cause", bd.PausedProfile)...)
	}
	// Claim in_progress BEFORE the dispatch goroutine (spec §6.5/FR16), exactly as
	// the loop does: a concurrent loop tick then sees a truthful busy count and
	// does not double-dispatch. Claim is deliberately the caller's step, NOT inside
	// dispatch.Dispatch, to preserve that "claim before goroutine" invariant.
	if s := DropKeptTree(io, b); s != "" {
		return refuse(s)
	}
	hold, err := io.Claim(b)
	if err != nil {
		return refuse("run-now: claim " + b.ID + ": " + err.Error())
	}
	return Result{Crew: crew, Effort: dispatch.Inflight{ID: dispatch.NewEffortID(), Bead: b, Hold: hold}}
}

// DropKeptTree is the handling of an orphaned tree still holding b's effort/<id>
// before the cut (ADR 0104 §3, ADR 0105 §2): a backstop conflict's kept tree, or a
// stale loop tree no in-flight effort accounts for. A clean one is dropped so the
// retry recuts on the reused branch; a dirty one refuses, naming the tree. Any other
// holder (a session, a live effort, a human checkout) is left to Dispatch's held
// path. It returns the refusal status, "" to go on.
func DropKeptTree(io IO, b bd.Bead) string {
	d, ok, _ := route.OnEffort(b)
	if !ok {
		return ""
	}
	worktreeOn := io.WorktreeOn
	if worktreeOn == nil {
		worktreeOn = contexts.WorktreeOn
	}
	h, ok, err := worktreeOn(contexts.Owner(b, d.Container), d.Branch)
	if err != nil {
		return "run-now: " + err.Error()
	}
	if !ok {
		return ""
	}
	sessions, err := io.Sessions()
	if err != nil || !session.Orphan(h.Path, sessions) {
		return ""
	}
	if id, err := launch.AFKHolder(io.Launch(), d.Branch); err != nil || id != "" {
		return ""
	}
	dirty := false
	if !h.Prunable { // a prunable tree's directory is already gone
		if dirty, err = io.TreeDirty(h.Path); err != nil {
			return "run-now: " + err.Error()
		}
		if c := contexts.ChildTree(contexts.Owner(b, d.Container), h.Path); c != "" && !dirty { // the child holds the nested effort's work
			if dirty, err = io.TreeDirty(c); err != nil {
				return "run-now: " + err.Error()
			}
		}
	}
	if dirty {
		return b.ID + ": " + d.Branch + " is held by an orphaned worktree with uncommitted work, " + h.Path +
			" — commit or discard it there, or 'git worktree remove --force " + h.Path + "', then enter"
	}
	if err := io.DropOrphan(h.Path); err != nil {
		return "run-now: drop orphan: " + err.Error()
	}
	return ""
}

func inFrontier(id string, ready []bd.Bead) bool {
	return slices.ContainsFunc(ready, func(r bd.Bead) bool { return r.ID == id })
}

// HoldFd is the descriptor the host finds its hold on: ExtraFiles[0] is fd 3.
const HoldFd = 3

// HostCmd is the setsid-detached `<self> run <id> --lock-fd=3` (ADR 0330): the
// hold rides ExtraFiles, stdin is nil, and stdout and stderr go to out.
func HostCmd(self, id string, hold, out *os.File) *exec.Cmd {
	c := exec.Command(self, "run", id, fmt.Sprintf("--lock-fd=%d", HoldFd))
	c.ExtraFiles = []*os.File{hold}
	c.Stdout, c.Stderr = out, out
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c
}

// SpawnHost hands the claimed effort r to a detached host running this binary
// (ADR 0330), output on <common>/mugicrew/run-<id>.out opened O_TRUNC. The
// caller's copy of the hold closes once Start returns. On a failure the hold never
// left the caller: run.failed, unclaim, release (ADR 0331).
func SpawnHost(io IO, r dispatch.Inflight) (*exec.Cmd, string, error) {
	cmd, outPath, err := func() (*exec.Cmd, string, error) {
		self, err := selfexe.Path()
		if err != nil {
			return nil, "", err
		}
		common, err := io.CommonDir()
		if err != nil {
			return nil, "", err
		}
		outPath := filepath.Join(common, "mugicrew", "run-"+r.Bead.ID+".out")
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return nil, "", err
		}
		out, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, "", err
		}
		defer out.Close() // the host holds its own copy
		cmd := HostCmd(self, r.Bead.ID, r.Hold.File(), out)
		return cmd, outPath, io.StartHost(cmd)
	}()
	if err != nil {
		slog.Error("run.failed", append(eventlog.BeadAttrs(r.Bead), "effort", r.ID, "err", err.Error())...)
		if uerr := eventlog.RecordClaim(r.Bead, "claim.released", bd.Unclaim(r.Bead.ID), "effort", r.ID); uerr != nil {
			err = errors.Join(err, fmt.Errorf("unclaim: %w", uerr))
		}
		r.Hold.Release()
		return nil, "", err
	}
	r.Hold.Release() // the host owns the flock now
	return cmd, outPath, nil
}
