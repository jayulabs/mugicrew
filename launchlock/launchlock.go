// Package launchlock is the per-bead launch lock (ADR 0440): every HITL launch of a
// bead holds a flock on <git-common-dir>/mugicrew/launch-<id>.lock across its fresh
// read, its reattach/resume/launch choice, its claim and its session start, and drops
// it before attaching. It is not the per-effort flock (ADR 0154), which means "an AFK
// effort is live". The kernel drops the lock when its holder dies.
package launchlock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/git"
)

// wait bounds a launcher's wait on a held lock (ADR 0440 §4), as the land lock's is.
// A var so tests inject a short one.
var wait = 60 * time.Second

const poll = 50 * time.Millisecond

// SetWait shortens (or restores) the wait, for a test; it returns the restore.
func SetWait(d time.Duration) (restore func()) {
	old := wait
	wait = d
	return func() { wait = old }
}

// ErrBusy is what a launcher that waited out the budget gets.
var ErrBusy = errors.New("a launch of this bead is still in progress")

// BusyError is the error Lock returns past the wait: ErrBusy, carrying the lock file.
type BusyError struct {
	Path string // the lock file still held
	Wait time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("%v: %s still held after %s", ErrBusy, e.Path, e.Wait)
}

// Is makes errors.Is(err, ErrBusy) hold.
func (e *BusyError) Is(target error) bool { return target == ErrBusy }

func path(id string) (string, error) {
	dir, err := git.CommonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mugicrew", "launch-"+id+".lock"), nil
}

func open(id string) (*os.File, string, error) {
	p, err := path(id)
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, "", err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	return f, p, err
}

// With runs fn under id's launch lock: Lock, fn, then the release. See Lock.
func With(id string, fn func() error) error {
	release, err := Lock(id)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// Lock takes id's launch lock and returns its release. A launcher that finds it
// held polls until the holder releases, then takes it (and, re-reading the bead,
// reports reattached or already running). Still held past the wait, it returns an
// *BusyError (an ErrBusy) that names the lock file, and nothing is left held. Never
// nest it for one id: each call opens its own fd and would wait on its caller. The
// fd is close-on-exec, and closing it is the release.
func Lock(id string) (release func(), err error) {
	f, p, err := open(id)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EINTR {
			f.Close()
			return nil, fmt.Errorf("launch lock %s: %w", p, err)
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, &BusyError{Path: p, Wait: wait}
		}
		time.Sleep(poll)
	}
}

// Held reports whether a launch of id holds the lock now. A lock file that cannot be
// opened reads as not held.
func Held(id string) bool {
	f, _, err := open(id)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err == syscall.EWOULDBLOCK
	}
	return false
}

// Probe reports whether a launch of id holds the lock now, for a reader that must not
// launch, wait or leave a trace (Spec mc-gufqi.11 D4). It opens the lock file without
// creating it and tries LOCK_EX|LOCK_NB once: acquired is released at once (not held),
// would-block is held, a missing file is not held. Any other error is returned. It is one
// attempt, so a launcher polling Lock sees it as at most one more poll.
func Probe(id string) (held bool, err error) {
	p, err := path(id)
	if err != nil {
		return false, err
	}
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("launch lock %s: %w", p, err)
	}
	defer f.Close()
	switch err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err {
	case nil:
		return false, nil // closing f releases it
	case syscall.EWOULDBLOCK:
		return true, nil
	default:
		return false, fmt.Errorf("launch lock %s: %w", p, err)
	}
}

// ErrSessionHeld is what Hold returns when a session of the bead already holds its
// session lock.
var ErrSessionHeld = errors.New("a session of this bead is already running")

func sessionPath(id string) (string, error) {
	dir, err := git.CommonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "mugicrew", "session-"+id+".lock"), nil
}

func openSession(id string) (*os.File, string, error) {
	p, err := sessionPath(id)
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, "", err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	return f, p, err
}

// Hold takes id's session lock without waiting and returns its release. The lock is a
// flock on session-<id>.lock, separate from the launch lock so ADR 0440's launch wait
// never stretches across a session's life (Spec D7): a CLI triage holds it from exec
// until the session exits, so another Device reads it live. Held, it returns an error
// wrapping ErrSessionHeld. The fd is close-on-exec and the kernel drops the lock if the
// holder dies.
func Hold(id string) (release func(), err error) {
	f, p, err := openSession(id)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, fmt.Errorf("%w: %s", ErrSessionHeld, p)
		}
		return nil, fmt.Errorf("session lock %s: %w", p, err)
	}
	return func() { f.Close() }, nil
}

// SessionHeld reports whether a session of id holds its session lock now, read like
// Held: a lock file that cannot be opened reads as not held.
func SessionHeld(id string) bool {
	f, _, err := openSession(id)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err == syscall.EWOULDBLOCK
	}
	return false
}
