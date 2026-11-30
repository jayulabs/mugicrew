package backup

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// relay is the backup relay's two parts under the git common dir's mugicrew/.
type relay struct{ root, store, clone string }

func relayAt(mugicrewDir string) relay {
	root := filepath.Join(mugicrewDir, "backup-relay")
	return relay{root: root, store: filepath.Join(root, "store"), clone: filepath.Join(root, "clone")}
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
	rows, err := query(beadsDir, "select url from dolt_remotes where name = "+quote(RelayRemote))
	if err != nil {
		return err
	}
	if len(rows) > 0 && len(rows[0]) > 0 {
		if rows[0][0] == r.storeURL() {
			return nil
		}
		if _, err := SQL(beadsDir, "CALL DOLT_REMOTE('remove', "+quote(RelayRemote)+")"); err != nil {
			return err
		}
		if err := os.RemoveAll(r.clone); err != nil {
			return err
		}
	}
	_, err = SQL(beadsDir, "CALL DOLT_REMOTE('add', "+quote(RelayRemote)+", "+quote(r.storeURL())+")")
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
	if _, err := Dolt(r.root, nil, "clone", r.storeURL(), filepath.Base(r.clone)); err != nil {
		return err
	}
	return r.pull(url)
}

// pull points the clone's backup remote at url (the graph's own remote stays the
// one place a human sets it) and pulls the store's main.
func (r relay) pull(url string) error {
	Dolt(r.clone, nil, "remote", "remove", RemoteName) // absent on a fresh clone
	if _, err := Dolt(r.clone, nil, "remote", "add", RemoteName, url); err != nil {
		return err
	}
	_, err := Dolt(r.clone, nil, "pull", "origin", Branch)
	return err
}

// pushDestination pushes main to the destination from the clone. The password
// is in this one child's environment only; --user only when a user is set.
func (r relay) pushDestination(c Creds, force bool) error {
	args := []string{"push"}
	if force {
		args = append(args, "--force")
	}
	if c.User != "" {
		args = append(args, "--user", c.User)
	}
	args = append(args, RemoteName, Branch)
	var env []string
	if c.Password != "" {
		env = []string{passwordEnv + "=" + c.Password}
	}
	_, err := Dolt(r.clone, env, args...)
	return err
}

// mark records the pushed commit as the store's pushed branch.
func (r relay) mark() error {
	_, err := Dolt(r.clone, nil, "push", "origin", Branch+":"+PushedBranch)
	return err
}
