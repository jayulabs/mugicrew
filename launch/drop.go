package launch

import (
	"errors"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

// DropIO is Drop's I/O: the lock, the fresh reads and the writes, seams so a test
// fakes each.
type DropIO struct {
	Lock         func(id string) (release func(), err error)
	Show         func(id string) (bd.Bead, error)
	Sessions     func() (map[string]session.Info, error)
	DropSession  func(b bd.Bead, s session.Info) error
	Record       func(b bd.Bead, sess, state string, err error)
	Close        func(id, reason string) error
	CloseCheckup func(b bd.Bead) error
	Unclaim      func(id string) error
}

// CloseDroppedCheckup drops b through the chopper closer: closed dropped, then
// paused:checkup lifted from each related bead no other open Checkup still holds.
// The TUI and the CLI drop both close a Checkup through it.
func CloseDroppedCheckup(b bd.Bead) error {
	return chopper.CloseCheckup(chopper.CheckupClosing{Close: bd.Close, OpenOn: bd.OpenCheckupOn, Unpause: bd.Unpause}, b, chopper.ReasonDropped)
}

// RealDrop is the production wiring, over the launch lock.
func RealDrop() DropIO {
	return DropIO{
		Lock:         launchlock.Lock,
		Show:         bd.Show,
		Sessions:     session.Sessions,
		DropSession:  session.Drop,
		Record:       eventlog.RecordHitlDropped,
		Close:        bd.Close,
		CloseCheckup: CloseDroppedCheckup,
		Unclaim:      bd.Unclaim,
	}
}

// DropRefusal is why a drop did nothing.
type DropRefusal int

const (
	DropNotRefused     DropRefusal = iota
	DropNoSession                  // the bead has no session now
	DropClosing                    // the session's hitl-run close is running
	DropBeadMissing                // bd has no such bead
	DropLockBusy                   // the launch lock was still held after its wait
	DropSessionChanged             // the session is no longer the one the caller named
)

// DropResult is what a drop did. Dropped is true once the session was killed; Step
// and StepErr name the follow-up (close, unclaim) that failed after, with the drop
// still counted. DropErr is session.Drop's own failure (Dropped false).
type DropResult struct {
	Refusal  DropRefusal
	Dropped  bool
	Session  string
	LockFile string // the lock file, for DropLockBusy
	DropErr  error
	Step     string
	StepErr  error
}

// Drop drops id's HITL session under id's launch lock (ADR 0440), held for the whole
// drop. Inside it the bead and its session are read afresh; a non-empty expect that
// is no longer the current session refuses DropSessionChanged. The body is the TUI's
// drop: kill the session, record hitl.dropped, then close a Discussion dropped, close
// a Checkup, or unclaim an in-progress non-Surgery bead (a Surgery stays in progress).
// An Auto-exit-armed session is dropped, not finished. The error is a failed read or
// lock, not a refusal.
func Drop(io DropIO, id, expect string) (DropResult, error) {
	release, err := io.Lock(id)
	if err != nil {
		var busy *launchlock.BusyError
		if errors.As(err, &busy) {
			return DropResult{Refusal: DropLockBusy, LockFile: busy.Path}, nil
		}
		return DropResult{}, err
	}
	defer release()
	b, err := io.Show(id)
	if err != nil {
		if bd.IsNotFound(err) {
			return DropResult{Refusal: DropBeadMissing}, nil
		}
		return DropResult{}, err
	}
	all, err := io.Sessions()
	if err != nil {
		return DropResult{}, err
	}
	s, has := all[id]
	switch {
	case !has || !s.Has():
		return DropResult{Refusal: DropNoSession}, nil
	case expect != "" && s.Session != expect:
		return DropResult{Refusal: DropSessionChanged, Session: s.Session}, nil
	case s.Closing:
		return DropResult{Refusal: DropClosing, Session: s.Session}, nil
	}
	res := DropResult{Session: s.Session}
	err = io.DropSession(b, s)
	io.Record(b, s.Session, string(s.State), err)
	// A failure after the kill (Drafts, tree) leaves the session gone: the drop
	// counts, the failure is a step, and the follow-up below still runs.
	var after *session.AfterKillError
	postKill := errors.As(err, &after)
	if err != nil && !postKill {
		res.DropErr = err
		return res, nil
	}
	res.Dropped = true
	// Release the launch's claim back to open (Spec FR12); a Surgery stays
	// in_progress, idle, since its filing holds the claim. A discussion closes as
	// dropped instead (ADR 0194 §4).
	step := func(name string, err error) {
		if err != nil && res.StepErr == nil {
			res.Step, res.StepErr = name, err
		}
	}
	if postKill {
		step("remove tree", err)
	}
	switch {
	case b.Kind == contract.KindDiscussion:
		step("close", io.Close(id, "dropped"))
	case b.Kind == contract.KindCheckup:
		step("close", io.CloseCheckup(b))
	case b.Status == "in_progress" && b.Kind != contract.KindSurgery:
		step("unclaim", io.Unclaim(id))
	}
	return res, nil
}
