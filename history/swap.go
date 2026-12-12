package history

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
	"jayulabs.org/mugicrew/location"
)

// Steps of the live-store swap, named in the record and history.failed.
const (
	StepRead    = "read"    // read the old store: metadata, bd count, head, remotes
	StepClone   = "clone"   // cut the live store from the backup relay
	StepStop    = "stop"    // stop the server
	StepLock    = "lock"    // take bd's start mutex
	StepSwap    = "swap"    // move the old store aside, the re-cut in
	StepStart   = "start"   // start the server
	StepMigrate = "migrate" // bd migrate schema
	StepCount   = "count"   // bd count equals the old store's
	StepHead    = "head"    // main's head equals the old store's
	StepCommit  = "commit"  // delete the old store
)

// Seams, vars so tests inject a fault at each swap step.
var (
	// bdRun is one bd CLI call against beadsDir's graph, returning trimmed stdout.
	bdRun = func(beadsDir string, args ...string) (string, error) {
		cmd := exec.Command("bd", args...)
		cmd.Dir = filepath.Dir(beadsDir)
		cmd.Env = append(os.Environ(), "BEADS_DIR="+beadsDir)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if msg == "" {
				msg = strings.TrimSpace(out.String())
			}
			return "", fmt.Errorf("bd %s: %w: %s", strings.Join(args, " "), err, msg)
		}
		return strings.TrimSpace(out.String()), nil
	}
	// holdStart blocks any bd call from autostarting a server until its release runs.
	holdStart = bdserver.HoldStartLock
	// storeHolders is the pids holding the store at a dir, a var so tests report a server.
	storeHolders = bdserver.StoreHolders
	readdRemotes = readdRemotesTo
	swap         = swapLive
	rename       = os.Rename
)

// dolt database dir of the live store, and the dirs the swap uses beside it. Neither sits
// under the server's data dir: a restarted server would serve a store left there.
func liveStore(beadsDir, db string) string { return filepath.Join(beadsDir, "dolt", db) }
func recutDir(beadsDir string) string      { return filepath.Join(beadsDir, "history-recut") }
func asideDir(beadsDir string) string      { return filepath.Join(beadsDir, "history-aside") }

type remote struct{ name, url string }

// remotesOf is the live store's remotes, to re-add after the re-cut drops them.
func remotesOf(beadsDir string) ([]remote, error) {
	rows, err := backup.Query(beadsDir, "select name, url from dolt_remotes")
	if err != nil {
		return nil, err
	}
	var rs []remote
	for _, r := range rows {
		if len(r) == 2 {
			rs = append(rs, remote{r[0], r[1]})
		}
	}
	return rs, nil
}

// readdRemotesTo re-adds the remotes the old store had (the relays' by their own repair), fetches
// the relays, so remotes/backup_relay/pushed reads again, then dolt gc's the live store.
func readdRemotesTo(beadsDir, mugicrewDir string, old []remote) error {
	// the re-cut was cloned from the relay, so it carries an origin at the relay's store: make
	// its remotes the old store's, dropping any the old store lacked or had at another URL
	cur, err := remotesOf(beadsDir)
	if err != nil {
		return err
	}
	have := map[string]string{}
	for _, r := range old {
		have[r.name] = r.url
	}
	for _, c := range cur {
		if c.name == backup.RelayRemote || c.name == backup.SyncRelayRemote {
			continue
		}
		if url, ok := have[c.name]; ok && url == c.url {
			delete(have, c.name) // already as it was
			continue
		}
		if _, err := backup.SQL(beadsDir, "CALL DOLT_REMOTE('remove', "+backup.Quote(c.name)+")"); err != nil {
			return fmt.Errorf("drop remote %s: %w", c.name, err)
		}
	}
	for _, r := range old {
		if r.name == backup.RelayRemote || r.name == backup.SyncRelayRemote {
			continue
		}
		if _, ok := have[r.name]; !ok {
			continue
		}
		if _, err := backup.SQL(beadsDir, "CALL DOLT_REMOTE('add', "+backup.Quote(r.name)+", "+backup.Quote(r.url)+")"); err != nil {
			return fmt.Errorf("re-add remote %s: %w", r.name, err)
		}
	}
	if err := readdRelays(beadsDir, mugicrewDir); err != nil {
		return err
	}
	_, err = backup.SQL(beadsDir, "CALL DOLT_GC()")
	return err
}

// swapError is a failed swap: the step, and, when the rollback failed too, where the old store sits.
type swapError struct {
	step     string
	err      error
	setAside string
}

func (e *swapError) Error() string { return e.err.Error() }
func (e *swapError) Unwrap() error { return e.err }

// errBusy is swapLive's answer when idle says a session went live: nothing was stopped or moved.
var errBusy = errors.New("a session is live")

// swapLive replaces the live store with one re-cut to depth commits from the backup relay's
// store (Spec D4 step 4), with the server stopped, unless idle (when set) says a session is
// live. The old store is kept aside until the new one has started, migrated, matched the old
// bd count and main's head, and had its remotes restored; any failure puts it back. A *swapError reports the failing step.
func swapLive(beadsDir, mugicrewDir string, rl backup.Relay, depth int, idle func() bool) (err error) {
	db, err := bd.DoltDatabase(beadsDir)
	if err != nil {
		return &swapError{step: StepRead, err: err}
	}
	wantCount, err := bdRun(beadsDir, "count")
	if err != nil {
		return &swapError{step: StepRead, err: err}
	}
	old, err := remotesOf(beadsDir)
	if err != nil {
		return &swapError{step: StepRead, err: err}
	}

	// cut the new store while the server still runs
	scratch := recutDir(beadsDir)
	if err := os.RemoveAll(scratch); err != nil {
		return &swapError{step: StepClone, err: err}
	}
	defer os.RemoveAll(scratch)
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return &swapError{step: StepClone, err: err}
	}
	if _, err := backup.Dolt(scratch, nil, "clone", "--depth", strconv.Itoa(depth), rl.StoreURL(), db); err != nil {
		return &swapError{step: StepClone, err: fmt.Errorf("clone --depth %d: %w", depth, err)}
	}
	fresh := filepath.Join(scratch, db)
	// the swap replaces the database dir at the same path, so the location record rides along;
	// an old store with no record leaves the fresh one with none
	if err := location.Carry(liveStore(beadsDir, db), fresh); err != nil {
		return &swapError{step: StepClone, err: fmt.Errorf("carry the location record: %w", err)}
	}

	if idle != nil && !idle() { // the last word, before the one step that interrupts a session
		return errBusy
	}
	live, aside := liveStore(beadsDir, db), filepath.Join(asideDir(beadsDir), db)
	if err := os.RemoveAll(asideDir(beadsDir)); err != nil {
		return &swapError{step: StepClone, err: err}
	}
	if err := os.MkdirAll(asideDir(beadsDir), 0o755); err != nil {
		return &swapError{step: StepClone, err: err}
	}

	if _, err := bdRun(beadsDir, "dolt", "stop"); err != nil {
		return &swapError{step: StepStop, err: err}
	}
	// with the server down, a bd call would autostart one on the store about to move, and the
	// commit would delete files it serves: hold bd's start mutex until our own start
	unlock, err := holdStart(beadsDir)
	if err != nil {
		se := &swapError{step: StepLock, err: err}
		if _, e := bdRun(beadsDir, "dolt", "start"); e != nil {
			se.err = fmt.Errorf("%w (and the server did not restart: %v)", err, e)
		}
		return se
	}
	release := func() { // idempotent: the start needs the mutex free
		if unlock != nil {
			unlock()
			unlock = nil
		}
	}
	defer release()
	moved := false
	// rollback puts the old store back and the server up; failing that it leaves the old
	// store aside and says where.
	rollback := func(step string, cause error) error {
		se := &swapError{step: step, err: cause}
		bdRun(beadsDir, "dolt", "stop") // a no-op when the failure was before the start
		if moved {
			// under bd's start mutex, so no bd call can autostart a server on the re-cut while it
			// is deleted; a mutex still held from before our start is kept
			var held []int
			for try := 0; try < rollbackHolderTries; try++ {
				if unlock == nil {
					u, e := holdStart(beadsDir)
					if e != nil {
						se.err = fmt.Errorf("%w (and the rollback failed: %v)", cause, e)
						se.setAside = aside
						return se
					}
					unlock = u
				}
				pids, e := storeHolders(live)
				if errors.Is(e, bdserver.ErrUnsupported) { // no holder known
					held = nil
					break
				}
				if e != nil {
					se.err = fmt.Errorf("%w (and the rollback failed: check the live store for a server: %v)", cause, e)
					se.setAside = aside
					return se
				}
				if held = pids; len(held) == 0 {
					break
				}
				if try < rollbackHolderTries-1 { // a server autostarted between the stop and the lock
					release()
					bdRun(beadsDir, "dolt", "stop")
				}
			}
			if len(held) > 0 {
				se.err = fmt.Errorf("%w (and the rollback failed: a server (pid %v) held the live store)", cause, held)
				se.setAside = aside
				return se
			}
			if e := os.RemoveAll(live); e != nil {
				se.err = fmt.Errorf("%w (and the rollback failed: %v)", cause, e)
				se.setAside = aside
				return se
			}
			if e := rename(aside, live); e != nil {
				se.err = fmt.Errorf("%w (and the rollback failed: %v)", cause, e)
				se.setAside = aside
				return se
			}
		}
		os.Remove(asideDir(beadsDir)) // empty again: the old store is back
		release()
		if _, e := bdRun(beadsDir, "dolt", "start"); e != nil {
			se.err = fmt.Errorf("%w (and the server did not restart: %v)", cause, e)
			return se
		}
		if e := servesLive(live); e != nil { // one more stop and start
			bdRun(beadsDir, "dolt", "stop")
			_, e2 := bdRun(beadsDir, "dolt", "start")
			if e2 == nil {
				e = servesLive(live)
			} else {
				e = e2
			}
			if e != nil {
				se.err = fmt.Errorf("%w (and the server did not restart on the restored store: %v)", cause, e)
			}
		}
		return se
	}

	// a server autostarted during the stop's poll window serves the live store: moving it
	// would leave that server on files the commit deletes
	if pids, err := storeHolders(live); err != nil && !errors.Is(err, bdserver.ErrUnsupported) {
		return rollback(StepSwap, fmt.Errorf("check the live store for a server: %w", err))
	} else if len(pids) > 0 {
		return rollback(StepSwap, fmt.Errorf("a server (pid %v) started on the live store during the stop; nothing moved", pids))
	}

	// the new store must hold everything the old one did: a write after the push would be
	// lost. Main's head is read from the stopped store, so no write can land after it.
	wantHead, err := headIn(live)
	if err != nil {
		return rollback(StepHead, err)
	}
	if got, err := headIn(fresh); err != nil || got != wantHead {
		if err == nil {
			err = fmt.Errorf("the live store moved on since the backup push (main %s, re-cut %s)", short(wantHead), short(got))
		}
		return rollback(StepHead, err)
	}
	if err := rename(live, aside); err != nil {
		return rollback(StepSwap, err)
	}
	moved = true
	if err := rename(fresh, live); err != nil {
		return rollback(StepSwap, err)
	}
	release() // bd dolt start takes the mutex itself
	if _, err := bdRun(beadsDir, "dolt", "start"); err != nil {
		return rollback(StepStart, err)
	}
	if _, err := bdRun(beadsDir, "migrate", "schema"); err != nil { // before any other bd command
		return rollback(StepMigrate, err)
	}
	got, err := bdRun(beadsDir, "count")
	if err != nil {
		return rollback(StepCount, err)
	}
	if got != wantCount {
		return rollback(StepCount, fmt.Errorf("bd count is %s after the re-cut, was %s", got, wantCount))
	}
	if err := readdRemotes(beadsDir, mugicrewDir, old); err != nil {
		return rollback(StepRemotes, err)
	}
	// the server must serve the re-cut at the live path, not the old store's files in aside
	if pids, err := storeHolders(live); err != nil && !errors.Is(err, bdserver.ErrUnsupported) {
		return rollback(StepStart, fmt.Errorf("check the server serves the re-cut: %w", err))
	} else if err == nil && len(pids) == 0 {
		return rollback(StepStart, errors.New("no server holds the re-cut store at the live path"))
	}
	if err := os.RemoveAll(asideDir(beadsDir)); err != nil {
		// the new store is proven and serving: only the disk is not yet reclaimed
		return &swapError{step: StepCommit, err: err}
	}
	return nil
}

// rollbackHolderTries is how many times the rollback checks the live store for a server.
const rollbackHolderTries = 3

// servesLive is nil when a server holds the store at live, or when the OS cannot tell.
func servesLive(live string) error {
	pids, err := storeHolders(live)
	if errors.Is(err, bdserver.ErrUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		return errors.New("no server holds the live store")
	}
	return nil
}

func short(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

// headIn is main's head hash of the store at dir, read without a server.
func headIn(dir string) (string, error) {
	out, err := backup.Dolt(dir, nil, "sql", "-r", "csv", "-q", "select dolt_hashof('main')")
	if err != nil {
		return "", fmt.Errorf("read main's head: %w", err)
	}
	rows, err := backup.ParseRows(out)
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		return "", fmt.Errorf("read main's head: %w", orUnread(err))
	}
	return rows[0][0], nil
}
