//go:build unix

package bdserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// LockWait caps the wait for bd's start mutex: well below the ~10 s one queued
// bd start holds it (ADR 0473 §3). A var so tests shorten it.
var LockWait = 3 * time.Second

// HoldStartLock takes an exclusive flock on beadsDir's dolt-server.lock, bd's start mutex, waiting
// up to LockWait. While it is held no bd call can autostart a server. The returned release drops it.
func HoldStartLock(beadsDir string) (release func(), err error) {
	lock, err := os.OpenFile(filepath.Join(beadsDir, "dolt-server.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening dolt-server.lock: %w", err)
	}
	deadline := time.Now().Add(LockWait)
	for {
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return func() { lock.Close() }, nil // closing drops the flock
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			lock.Close()
			return nil, fmt.Errorf("locking dolt-server.lock: %w", err)
		}
		if time.Now().After(deadline) {
			lock.Close()
			return nil, fmt.Errorf("dolt-server.lock still held after %s (a bd start is queued)", LockWait)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Repoint writes dolt-server.pid and dolt-server.port in beadsDir to pid and port
// while holding an exclusive flock on dolt-server.lock, bd's start mutex. Under
// the lock it re-runs probe and refuses, writing nothing, unless the holder is
// still pid, still bd-spawned and still on exactly the one loopback port. It is
// idempotent: files that already say so are rewritten with the same bytes.
func Repoint(beadsDir string, pid, port int, probe func(string) Verdict) error {
	if !RewriteSupported {
		return errors.New("the rewrite is Manual on this OS; wrote nothing")
	}
	release, err := HoldStartLock(beadsDir)
	if err != nil {
		return fmt.Errorf("%w; wrote nothing", err)
	}
	defer release()
	v := probe(beadsDir)
	switch {
	case !v.Safe():
		return fmt.Errorf("pid %d is not a bd-spawned holder on exactly one loopback port; wrote nothing", pid)
	case v.Holder != pid:
		return fmt.Errorf("the holder is now pid %d, not %d; wrote nothing", v.Holder, pid)
	case !v.BdSpawned:
		return fmt.Errorf("pid %d is no longer bd-spawned; wrote nothing", pid)
	case len(v.Ports) != 1 || v.Ports[0] != port:
		return fmt.Errorf("pid %d no longer listens on exactly 127.0.0.1:%d (it has %v); wrote nothing", pid, port, v.Ports)
	}
	if err := writeAtomic(filepath.Join(beadsDir, "dolt-server.pid"), strconv.Itoa(pid)); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(beadsDir, "dolt-server.port"), strconv.Itoa(port))
}

// writeAtomic is bd's writePortFile: a temp file, then a rename; decimal, no newline.
func writeAtomic(path, text string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// StoreHolders is the pid of every process holding the Dolt store at dir (its noms LOCK's
// FLOCK WRITE owners). A store with no lock file yet has none.
func StoreHolders(dir string) ([]int, error) {
	return lockOwners(filepath.Join(dir, ".dolt", "noms", "LOCK"))
}
