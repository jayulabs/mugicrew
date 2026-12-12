package launch

import (
	"errors"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

// FinishIO is Finish's I/O: the lock, the fresh reads and the finish write, seams so a
// test fakes each.
type FinishIO struct {
	Lock     func(id string) (release func(), err error)
	Show     func(id string) (bd.Bead, error)
	Sessions func() (map[string]session.Info, error)
	Finish   func(b bd.Bead) (armed bool, err error)
}

// RealFinish is the production wiring, over the launch lock.
func RealFinish() FinishIO {
	return FinishIO{Lock: launchlock.Lock, Show: bd.Show, Sessions: session.Sessions, Finish: session.Finish}
}

// FinishRefusal is why a finish did nothing.
type FinishRefusal int

const (
	FinishNotRefused  FinishRefusal = iota
	FinishNoSession                 // the bead has no session now
	FinishUnarmed                   // the session is not armed for Auto-exit
	FinishBeadMissing               // bd has no such bead
	FinishLockBusy                  // the launch lock was still held after its wait
	FinishDisarmed                  // the session disarmed between the read and the write
)

// FinishResult is what a finish did. Finished is true once the deadline was pulled
// forward to now.
type FinishResult struct {
	Refusal  FinishRefusal
	Finished bool
	Session  string
	LockFile string // the lock file, for FinishLockBusy
}

// Finish pulls id's armed Auto-exit deadline forward to now under id's launch lock (ADR
// 0440), held for the whole finish, so it can't race a drop or relaunch of the same
// bead. Inside it the bead and its session are read afresh. hitl-run's clock then runs
// the clean close. It never drops: an unarmed or disarmed session is refused, left
// alone. The error is a failed read, lock or write, not a refusal.
func Finish(io FinishIO, id string) (FinishResult, error) {
	release, err := io.Lock(id)
	if err != nil {
		var busy *launchlock.BusyError
		if errors.As(err, &busy) {
			return FinishResult{Refusal: FinishLockBusy, LockFile: busy.Path}, nil
		}
		return FinishResult{}, err
	}
	defer release()
	b, err := io.Show(id)
	if err != nil {
		if bd.IsNotFound(err) {
			return FinishResult{Refusal: FinishBeadMissing}, nil
		}
		return FinishResult{}, err
	}
	all, err := io.Sessions()
	if err != nil {
		return FinishResult{}, err
	}
	s, has := all[id]
	switch {
	case !has || !s.Has():
		return FinishResult{Refusal: FinishNoSession}, nil
	case !s.Armed():
		return FinishResult{Refusal: FinishUnarmed, Session: s.Session}, nil
	}
	armed, err := io.Finish(b)
	if err != nil {
		return FinishResult{Session: s.Session}, err
	}
	if !armed {
		return FinishResult{Refusal: FinishDisarmed, Session: s.Session}, nil
	}
	return FinishResult{Finished: true, Session: s.Session}, nil
}
