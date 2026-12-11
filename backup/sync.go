package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/location"
)

// Outcome is what one Sync did.
type Outcome int

const (
	Held     Outcome = iota // another push holds the lock; nothing done
	NoRemote                // no backup remote configured
	Nothing                 // nothing unpushed
	Pushed                  // pushed and recorded
	Failed                  // an attempt failed and was recorded
	Refused                 // the graph does not own its remotes here; nothing was touched
)

// InstallHint points a user without a backup remote at the docs that add one.
const InstallHint = "no backup remote: see install.md's Backup section"

// ErrNoRemote is Sync's error when the graph has no backup remote.
var ErrNoRemote = errors.New(InstallHint)

// ErrRefused is Sync's error (wrapped around the reason) when the graph's location
// record does not name this path and this Device: a copy never pushes.
var ErrRefused = errors.New("backup push refused")

// CheckLocation is location.Check; a var so tests stub it.
var CheckLocation = location.Check

// userEnv and passwordEnv are the credential file's variables (mugicrew's
// convention for the user; Dolt reads only the password).
const (
	userEnv     = "DOLT_REMOTE_USER"
	passwordEnv = "DOLT_REMOTE_PASSWORD"
)

// ErrForceRefused is SyncForce's error when the destination already has main: the
// backup remote is the Work log's tamper evidence, and no Dolt version can deny
// one remotesapi user force pushes, so the client refuses (--force only seeds).
var ErrForceRefused = errors.New("--force only seeds a backup remote that has no main; " +
	"this one has main, and the backup remote is the Work log's tamper evidence, so it is not overwritten from a Device")

// Sync is one backup push of the graph at beadsDir under trigger (eventlog.BackupCLI
// or BackupLoop): lock, Remote, the backup relay, Unpushed, the destination push, then the event. A held lock, a
// missing remote and nothing unpushed write no event. err is set for NoRemote
// (InstallHint), for Refused (ErrRefused, recorded as backup.refused: the graph is a copy
// or unowned, so nothing past the remote read is touched) and for Failed (the scrubbed error, already recorded as
// backup.failed, whether the lock, the Remote or Unpushed read, or the push failed).
//
// Sync has no means to force: the loop's job runs it. SyncForce is the human's
// forced push (`mugicrew backup push --force`).
func Sync(beadsDir, trigger string) (Outcome, error) { return sync(beadsDir, trigger, false) }

// SyncForce is Sync with --force on the destination push alone (not the server's
// push to the relay, the pull or the mark push), and only to seed: when the
// destination already has main it refuses with ErrForceRefused before any push to the
// destination (the server's push to the local relay still runs first; nothing reaches the
// destination).
// It also skips the nothing-unpushed short-circuit: a seed can arrive with the
// mark already equal to main.
func SyncForce(beadsDir, trigger string) (Outcome, error) { return sync(beadsDir, trigger, true) }

func sync(beadsDir, trigger string, force bool) (Outcome, error) {
	lock, err := takeLock()
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return Held, nil
		}
		return failed(trigger, err)
	}
	defer lock.Close() // closing drops the flock
	return syncUnder(lock, beadsDir, trigger, force)
}

// TakeLock takes the non-blocking backup lock, for a caller (Bounding) that holds it across a
// push and more; syscall.EWOULDBLOCK means another push holds it.
func TakeLock() (*os.File, error) { return takeLock() }

// SyncHolding is Sync for a caller that already holds the backup lock (TakeLock): the same
// code path as `mugicrew backup push`, minus taking the lock.
func SyncHolding(lock *os.File, beadsDir, trigger string) (Outcome, error) {
	return syncUnder(lock, beadsDir, trigger, false)
}

func syncUnder(lock *os.File, beadsDir, trigger string, force bool) (Outcome, error) {
	url, ok, err := Remote(beadsDir)
	if err != nil {
		return failed(trigger, err)
	} else if !ok {
		return NoRemote, ErrNoRemote
	}
	v, err := CheckLocation(beadsDir)
	reason := ""
	if err != nil { // a location that cannot be worked out fails closed, as sync does
		v, reason = location.Verdict{Kind: location.Unowned}, "location unreadable: "+strings.SplitN(err.Error(), "\n", 2)[0]
	} else if !v.Owned() {
		reason = v.Reason()
	}
	if reason != "" {
		eventlog.RecordBackupRefused(trigger, reason, v.RecordedPath, v.CurrentPath)
		return Refused, fmt.Errorf("%w: %s", ErrRefused, reason)
	}
	rl := relayAt(filepath.Join(filepath.Dir(lock.Name())))
	if err := rl.ensureRemote(beadsDir); err != nil {
		return failed(trigger, err)
	}
	if !rl.hasChunks() {
		var seedCreds Creds // the credentials matter only to a seed from the destination
		if LiveShallow(beadsDir) {
			if seedCreds, err = ReadCreds(); err != nil {
				return failed(trigger, err)
			}
		}
		if err := rl.seed(beadsDir, url, seedCreds); err != nil {
			return failed(trigger, err, seedCreds.Password)
		}
	}
	if _, err := SQL(beadsDir, pushCall()); err != nil {
		return failed(trigger, err)
	}
	n, _, err := Unpushed(beadsDir)
	if err != nil {
		return failed(trigger, err)
	}
	if n == 0 && !force {
		return Nothing, nil
	}
	creds, err := ReadCreds()
	if err != nil {
		return failed(trigger, err)
	}
	start := time.Now()
	if err := rl.ensureClone(url); err != nil {
		return failed(trigger, err, creds.Password)
	}
	if force {
		has, err := rl.destHasBranch(creds)
		if err != nil {
			return failed(trigger, err, creds.Password)
		}
		if has {
			return failed(trigger, ErrForceRefused, creds.Password)
		}
	}
	if err := rl.pushDestination(creds, force); err != nil {
		return failed(trigger, err, creds.Password)
	}
	if err := rl.mark(); err != nil {
		return failed(trigger, err, creds.Password)
	}
	if _, err := SQL(beadsDir, "CALL DOLT_FETCH("+Quote(RelayRemote)+")"); err != nil {
		return failed(trigger, err, creds.Password)
	}
	eventlog.RecordBackupPushed(trigger, n, time.Since(start))
	return Pushed, nil
}

// failed records err, scrubbed, as backup.failed and returns it as Failed.
func failed(trigger string, err error, passwords ...string) (Outcome, error) {
	err = errors.New(Scrub(err.Error(), passwords...))
	eventlog.RecordBackupFailed(trigger, err)
	return Failed, err
}

// takeLock takes the non-blocking push lock under the git common dir's mugicrew/.
func takeLock() (*os.File, error) {
	dir, err := git.CommonDir()
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	path := filepath.Join(dir, "mugicrew", "backup.lock")
	return FlockNB(path)
}

var credURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s@]*@`)

// RedactURL masks any user:pass@ in s, so no credential shows in a row or a log.
func RedactURL(s string) string {
	return credURL.ReplaceAllString(s, "${1}***@")
}

// Scrub drops each password given and the process environment's, and any
// user:pass@ from a URL, out of Dolt's error.
func Scrub(s string, passwords ...string) string {
	passwords = append(passwords, os.Getenv(passwordEnv))
	for _, p := range passwords {
		if p != "" {
			s = strings.ReplaceAll(s, p, "***")
		}
	}
	return RedactURL(s)
}
