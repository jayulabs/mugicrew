package tui

// The press-time I/O behind Graph's launch, drop, abort, recover and run-now keys
// (FR4): pure of the Model, each runs inside a tea.Cmd, never in
// render, and goes through the shared session/dispatch/chopper core (FR59).

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/dispatch"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/runnow"
	"jayulabs.org/mugicrew/session"
)

// dropRun is drop's I/O: it runs the shared drop under the bead's launch lock
// (ADR 0440) and returns the status and whether to reload. sess is the session the
// dialog showed.
func dropRun(id, sess string) (string, bool) {
	r, err := launch.Drop(dropIO(), id, sess)
	if err != nil {
		return "drop: " + err.Error(), false
	}
	switch r.Refusal {
	case launch.DropBeadMissing:
		return "drop cancelled: " + id + " is no longer listed", true
	case launch.DropNoSession, launch.DropSessionChanged:
		return "drop cancelled: " + id + "'s session changed, look again", true
	case launch.DropClosing:
		return "drop cancelled: " + id + "'s session is closing", true
	case launch.DropLockBusy:
		return "drop: " + id + "'s launch lock is held (" + r.LockFile + ") — not dropped", false
	}
	if r.DropErr != nil {
		return "drop: " + r.DropErr.Error(), true
	}
	status := "dropped " + id + "'s session"
	if r.StepErr != nil {
		status += "; " + r.Step + ": " + r.StepErr.Error()
	}
	return status, true
}

// dropIO is the shared drop's I/O over the TUI's seams.
func dropIO() launch.DropIO {
	io := launch.RealDrop()
	io.Lock = lockLaunch
	io.Sessions = func() (map[string]session.Info, error) { return readSessions() }
	io.DropSession = func(b bd.Bead, s session.Info) error { return dropSession(b, s) }
	return io
}

// finishIO is the shared finish's I/O over the TUI's seams.
func finishIO() launch.FinishIO {
	io := launch.RealFinish()
	io.Lock = lockLaunch
	io.Sessions = func() (map[string]session.Info, error) { return readSessions() }
	io.Finish = func(b bd.Bead) (bool, error) { return finishSession(b) }
	return io
}

// launchFailed is a failed launch's status; a Surgery's names it idle, since l
// retries it (Spec FR3).
func launchFailed(b bd.Bead, err error) string {
	if b.Kind == contract.KindSurgery {
		return "launch: " + err.Error() + " — Surgery " + b.ID + " idle, l retries"
	}
	return "launch: " + err.Error()
}

// liveAFK is loop's shared live-AFK reader over the TUI's list and probe seams:
// afkHolder's set, and run-now's in-flight set for Dispatch's own-contention test
// (ADR 0054).
func liveAFK() ([]bd.Bead, error) { return loop.LiveAFK(bd.ListAll, probeLiveness)() }

// runTailLines is how many trailing lines of a failed effort's captured output
// the status surfaces for diagnosis (Spec FR12) — enough for a stack/error
// context, not the whole run. ponytail: fixed; a scrollable log pane is OOS (Q5).
const runTailLines = 12

// runNowIO is the shared run-now's I/O over the TUI's seam variables, read at each call so a
// test that swaps a seam reaches it.
func runNowIO() runnow.IO {
	return runnow.IO{
		StampModes: stampModes, Sessions: readSessions, Orphans: readOrphans, LandHold: readLandHold,
		NewView: newPressView, Claim: claimBead, TreeDirty: treeDirty, DropOrphan: dropOrphan,
		Launch: launchIO, CommonDir: commonDir, StartHost: startHost, Hint: causeHint,
	}
}

// RunNowIO is the shared run-now's I/O over the TUI's seams, for the CLI's run-now verb: one
// wiring, so the verb's gates and refusal words are the TUI's.
func RunNowIO() runnow.IO { return runNowIO() }

// claimRunNow is the shared claim over the TUI's seams: the refusal status, or the claimed
// crewmate and Inflight.
func claimRunNow(ctx contract.Ctx, b bd.Bead, crews map[string]contract.Crewmate, force bool) (string, contract.Crewmate, dispatch.Inflight) {
	r := runnow.Claim(runNowIO(), ctx, b, crews, force)
	return r.Status, r.Crew, r.Effort
}

// dropKeptTree is the shared kept-tree drop over the TUI's seams.
func dropKeptTree(b bd.Bead) string { return runnow.DropKeptTree(runNowIO(), b) }

// inheritedPauseHint and chartHeldHint are refusal words causeHint
// and the row hint (runNowWhy) share, so the press-time and up-front gates can't drift.
func inheritedPauseHint(id, anc string) string {
	return id + " is paused via " + anc + " — select it and press p, or run 'bd label remove " + anc + " paused:manual'"
}

func chartHeldHint(id string, held []bd.Bead) string {
	return id + ": Chart not drained — " + bd.HeldHint(held)
}

// landHeldNote is the held-land words the preview and t's refusal share (Spec
// FR 44–45).
func landHeldNote(titles []string) string {
	return "approved; land held by open blocker: " + strings.Join(titles, ", ")
}

// startHost starts the run-now host; a var, as loopVerb is, so the TUI's TestMain
// stubs it and no test forks the tui.test binary (apps/mugicrew/.mugicrew/CREW.md).
var startHost = func(c *exec.Cmd) error { return c.Start() }

// runHostCmd is the shared host command.
func runHostCmd(self, id string, hold, out *os.File) *exec.Cmd {
	return runnow.HostCmd(self, id, hold, out)
}

// spawnRunHost is the shared host spawn over the TUI's seams.
func spawnRunHost(r dispatch.Inflight) (*exec.Cmd, string, error) {
	return runnow.SpawnHost(runNowIO(), r)
}

// waitRunHost is the follow-up Cmd: it Waits on the host and reports from its exit
// status and the tail of its out file (ADR 0332). A TUI that quits first just exits.
func waitRunHost(id string, cmd *exec.Cmd, outPath string) tea.Cmd {
	return func() tea.Msg {
		err := cmd.Wait()
		out, _ := os.ReadFile(outPath)
		return runDoneMsg{status: runStatus(id, err, string(out))}
	}
}

var liftCause = regexp.MustCompile(`paused:[\w-]+`)

// runStatus is the status line for a host that exited with err (nil = 0), per
// ADR 0332's table; out is its run-<id>.out.
func runStatus(id string, err error, out string) string {
	tail := func(s string, n int) string {
		if t := lastLines(out, n); t != "" {
			s += "\n" + t
		}
		return s
	}
	if err == nil {
		return "run " + id + " done"
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return tail("run "+id+" failed: "+err.Error(), runTailLines)
	}
	switch code := ee.ExitCode(); code {
	case -1: // a signal the host did not absorb
		return tail("run "+id+" killed: "+err.Error(), runTailLines)
	case dispatch.RunPreDispatch:
		return tail("run "+id+" failed before dispatch", runTailLines)
	case dispatch.RunNotRun:
		return tail("run "+id+" not run", 1)
	case dispatch.RunLiftFailed:
		cause := liftCause.FindString(lastLines(out, 1))
		if cause == "" {
			cause = "its pause"
		}
		return tail("run "+id+" done; lifting "+cause+" failed — clear it by hand", 1)
	case dispatch.RunAbandoned:
		return tail("run "+id+" abandoned (paused:abandoned)", runTailLines)
	default: // 1, and anything else, 2 included
		return tail("run "+id+" failed: "+err.Error(), runTailLines)
	}
}

// lastLines returns the final n lines of s (fewer if s is shorter), the failure
// tail surfaced in the status.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// launchIO fills the launch package's funcs from the seam variables at each call, so
// a test that swaps a seam reaches the launch.
func launchIO() launch.IO {
	io := launch.Real() // only the seams the TUI's tests swap are overridden
	io.ReadPeers = readPeers
	io.Handover = func(b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
		return handoverClaim(os.Getenv("BEADS_DIR"), b, holder)
	}
	io.PlaceBound, io.ReleaseBound = placeBound, releaseBound
	io.Start, io.Resume, io.Sessions = startSession, resumeSession, readSessions
	io.LiveAFK = liveAFK
	io.Lock, io.DropOrphan, io.ListByID = lockLaunch, dropOrphan, listByID
	io.PublishDrafts, io.Reset = publishDrafts, resetSession
	return io
}

// syncedLaunchIO is launchIO running the HITL launch's sync before a launch's refusals.
func (m Model) syncedLaunchIO() launch.IO {
	io := launchIO()
	io.Sync = m.beforeLaunch
	return io
}
