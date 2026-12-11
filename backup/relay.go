package backup

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// RelayRemote is the fixed name of the graph's remote that points at the backup
// relay's bare store, and PushedBranch the mark the clone pushes there once the
// destination push has succeeded.
const (
	RelayRemote  = "backup_relay"
	PushedBranch = "pushed"
)

// Dolt runs one dolt CLI command with dir as its working directory and extra
// appended to the environment, returning its combined output; a var so tests stub
// it. The inherited DOLT_REMOTE_PASSWORD is always dropped, so the only password
// a child sees is one passed in extra.
var Dolt = doltCLI

func doltCLI(dir string, extra []string, args ...string) (string, error) {
	cmd := exec.Command("dolt", args...)
	cmd.Dir = dir
	cmd.Env = append(without(os.Environ(), passwordEnv), extra...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(out.String()); msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", err
	}
	return out.String(), nil
}

func without(env []string, key string) []string {
	var kept []string
	for _, e := range env {
		if !strings.HasPrefix(e, key+"=") {
			kept = append(kept, e)
		}
	}
	return kept
}

// relay is a relay's two parts under the git common dir's mugicrew/, and the
// names its mechanics are parameterized by: remote is the graph's remote that
// points at the store, pushed the mark branch the clone pushes there, dest the
// clone's remote for the destination, and branch the branch moved end to end.
// The backup and a sync relay differ only in these and in the store path.
type relay struct {
	root, store, clone           string
	remote, pushed, dest, branch string
}

// relayIn builds a relay under mugicrewDir/dir with the given names.
func relayIn(mugicrewDir, dir, remote, pushed, dest, branch string) relay {
	root := filepath.Join(mugicrewDir, dir)
	return relay{root: root, store: filepath.Join(root, "store"), clone: filepath.Join(root, "clone"),
		remote: remote, pushed: pushed, dest: dest, branch: branch}
}

// relayAt is the backup's relay: today's names.
func relayAt(mugicrewDir string) relay {
	return relayIn(mugicrewDir, "backup-relay", RelayRemote, PushedBranch, RemoteName, Branch)
}

func (r relay) storeURL() string { return "file://" + r.store }

// ensureRemote makes the graph's backup_relay remote point at this relay's
// store, adding it when missing and re-pointing it when it names another URL.
// A store that is gone takes the clone with it: the clone is rebuilt from the
// store the server's next push creates.
func (r relay) ensureRemote(beadsDir string) error {
	if err := os.MkdirAll(r.root, 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(r.store); err != nil {
		if err := os.RemoveAll(r.clone); err != nil {
			return err
		}
	}
	rows, err := Query(beadsDir, "select url from dolt_remotes where name = "+Quote(r.remote))
	if err != nil {
		return err
	}
	if len(rows) > 0 && len(rows[0]) > 0 {
		if rows[0][0] == r.storeURL() {
			return nil
		}
		if _, err := SQL(beadsDir, "CALL DOLT_REMOTE('remove', "+Quote(r.remote)+")"); err != nil {
			return err
		}
		if err := os.RemoveAll(r.clone); err != nil {
			return err
		}
	}
	_, err = SQL(beadsDir, "CALL DOLT_REMOTE('add', "+Quote(r.remote)+", "+Quote(r.storeURL())+")")
	return err
}

// ensureClone makes the CLI clone exist, pointing its backup remote at url, and
// able to pull the store's main; a clone that cannot is discarded and rebuilt.
func (r relay) ensureClone(url string) error {
	if _, err := os.Stat(filepath.Join(r.clone, ".dolt")); err == nil {
		if err := r.pull(url); err == nil {
			return nil
		}
		if err := os.RemoveAll(r.clone); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(r.clone); err != nil {
		return err
	}
	args := []string{"clone", r.storeURL(), filepath.Base(r.clone)}
	if r.shallow() {
		// a plain clone of a bounded store does not know which chunks it lacks, so a later pull of
		// commits sharing them asks the store for chunks it holds as ghosts; a --depth clone does
		args = []string{"clone", "--depth", "1", r.storeURL(), filepath.Base(r.clone)}
	}
	if _, err := Dolt(r.root, nil, args...); err != nil {
		return err
	}
	return r.pull(url)
}

// hasChunks reports whether the store holds a Dolt manifest. The directory alone does not say:
// DOLT_REMOTE('add') on a file:// url creates it empty, so a first push finds it present.
func (r relay) hasChunks() bool {
	_, err := os.Stat(filepath.Join(r.store, "manifest"))
	return err == nil
}

// shallow reports whether the store was re-cut with a --depth clone (it holds ghost chunks).
func (r relay) shallow() bool {
	_, err := os.Stat(filepath.Join(r.store, "ghostObjects.txt"))
	return err == nil
}

// pull points the clone's backup remote at url (the graph's own remote stays the
// one place a human sets it) and pulls the store's main.
func (r relay) pull(url string) error {
	Dolt(r.clone, nil, "remote", "remove", r.dest) // absent on a fresh clone
	if _, err := Dolt(r.clone, nil, "remote", "add", r.dest, url); err != nil {
		return err
	}
	_, err := Dolt(r.clone, nil, "pull", "origin", r.branch)
	return err
}

// pushDestination pushes main to the destination from the clone. The password
// is in this one child's environment only; --user only when a user is set.
func (r relay) pushDestination(c Creds, force bool) error {
	args := []string{"push"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, userArgs(c)...)
	args = append(args, r.dest, r.branch)
	env := passwordEnvOf(c)
	_, err := Dolt(r.clone, env, args...)
	return err
}

// destHasBranch reports whether the destination already has the branch: it
// fetches the destination into the clone, then reads the clone's remote
// branches. Dolt has no ls-remote, and an empty destination fetches cleanly.
func (r relay) destHasBranch(c Creds) (bool, error) {
	args := append([]string{"fetch"}, userArgs(c)...)
	if _, err := Dolt(r.clone, passwordEnvOf(c), append(args, r.dest)...); err != nil {
		return false, err
	}
	out, err := Dolt(r.clone, nil, "branch", "-r")
	if err != nil {
		return false, err
	}
	want := "remotes/" + r.dest + "/" + r.branch
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "* ")) == want {
			return true, nil
		}
	}
	return false, nil
}

// mark records the pushed commit as the store's pushed branch.
func (r relay) mark() error {
	_, err := Dolt(r.clone, nil, "push", "origin", r.branch+":"+r.pushed)
	return err
}

// userArgs is --user <user> when c names a user, else nothing.
func userArgs(c Creds) []string {
	if c.User != "" {
		return []string{"--user", c.User}
	}
	return nil
}

// passwordEnvOf is the child environment carrying c's password, nil without one.
func passwordEnvOf(c Creds) []string {
	if c.Password != "" {
		return []string{passwordEnv + "=" + c.Password}
	}
	return nil
}

// LiveShallow reports whether the graph's live store is a --depth copy; a var so tests fake it.
var LiveShallow = func(beadsDir string) bool { return bd.StoreShallow(beadsDir) }

// seed gives a missing store its first chunks without a push from the shallow live store, which
// Dolt refuses into an empty store: a dolt clone --depth 1 of the destination, gc'd, whose
// .dolt/noms becomes the store (AdoptClone). The server's push then adds the newer
// commits. It does nothing when the store exists. When the live store is whole, or the
// destination holds no Dolt data yet (nothing to seed from), it leaves an empty directory for
// the server's push to initialize: a push to a remote whose path is gone fails outright.
func (r relay) seed(beadsDir, url string, c Creds) error {
	if r.hasChunks() {
		return nil
	}
	if !LiveShallow(beadsDir) {
		return os.MkdirAll(r.store, 0o755)
	}
	if err := os.MkdirAll(r.root, 0o755); err != nil {
		return err
	}
	scratch := r.store + ".seed"
	if err := os.RemoveAll(scratch); err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	depth, err := liveDepth(beadsDir)
	if err != nil {
		return fmt.Errorf("seed the relay store: %w", err)
	}
	args := append([]string{"clone", "--depth", strconv.Itoa(depth)}, userArgs(c)...)
	if out, err := Dolt(r.root, passwordEnvOf(c), append(args, url, filepath.Base(scratch))...); err != nil {
		if strings.Contains(out+err.Error(), "contains no Dolt data") {
			return os.MkdirAll(r.store, 0o755)
		}
		return fmt.Errorf("seed the relay store: %w", err)
	}
	if err := AdoptClone(scratch, r.store); err != nil {
		return fmt.Errorf("seed the relay store: %w", err)
	}
	return nil
}

// AdoptClone makes the dolt clone at scratch the bare store at store: it gcs the clone (Dolt
// refuses a store holding a chunk journal as a file:// remote), moves any store already there
// aside, renames the clone's .dolt/noms into its place and records the boundary date in the
// OldestFile beside it. Any failure before the swap leaves the store as it was.
func AdoptClone(scratch, store string) error {
	if _, err := Dolt(scratch, nil, "gc"); err != nil {
		return fmt.Errorf("gc the clone: %w", err)
	}
	noms := filepath.Join(scratch, ".dolt", "noms")
	if _, err := os.Stat(noms); err != nil {
		return err
	}
	oldest, err := CloneOldest(scratch)
	if err != nil {
		return err
	}
	aside := store + ".old"
	if err := os.RemoveAll(aside); err != nil {
		return err
	}
	if err := os.Rename(store, aside); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(noms, store); err != nil {
		if rerr := os.Rename(aside, store); rerr != nil && !os.IsNotExist(rerr) {
			return fmt.Errorf("%w (and the store could not be put back from %s: %v)", err, aside, rerr)
		}
		return err
	}
	if err := os.RemoveAll(aside); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(filepath.Dir(store), OldestFile), []byte(oldest.UTC().Format(SQLTime)), 0o644)
}

// liveDepth is how many commits main holds on the live server: the depth a seed needs for the
// relay to hold everything a swap's dolt clone --depth from it can ask for (the live store is
// itself shallow, so this counts only what it holds).
func liveDepth(beadsDir string) (int, error) {
	rows, err := Query(beadsDir, "select count(*) from dolt_log('main')")
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		if err == nil {
			err = fmt.Errorf("unreadable output")
		}
		return 0, fmt.Errorf("count the live store's commits: %w", err)
	}
	n, err := strconv.Atoi(rows[0][0])
	if err != nil || n < 1 {
		return 0, fmt.Errorf("count the live store's commits: unreadable %q", rows[0][0])
	}
	return n, nil
}

// SQLTime is the layout of a commit date in a relay's OldestFile and in dolt_log queries.
const SQLTime = "2006-01-02 15:04:05"

// OldestFile is the file in a relay's root that records the date of its store's oldest commit
// (the boundary commit) as of its last seed or re-cut. A shallow store's working clone
// (--depth 1) holds only the head, so the store's own age cannot be read from the clone.
const OldestFile = "oldest"

// ParseDate reads a commit date as dolt prints it.
func ParseDate(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", time.RFC3339Nano, "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unreadable commit date %q", s)
}

// CloneOldest is the date of the oldest commit on main in the dolt clone at dir.
func CloneOldest(dir string) (time.Time, error) {
	csv, err := Dolt(dir, nil, "sql", "-r", "csv", "-q", "select min(date) from dolt_log('main')")
	if err != nil {
		return time.Time{}, fmt.Errorf("read the clone's oldest commit: %w", err)
	}
	rows, err := ParseRows(csv)
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		if err == nil {
			err = fmt.Errorf("unreadable output")
		}
		return time.Time{}, fmt.Errorf("read the clone's oldest commit: %w", err)
	}
	return ParseDate(rows[0][0])
}
