package backup

import (
	"os"
	"path/filepath"
	"syscall"
)

// SyncRelayRemote is the graph's remote that points at the sync relay's bare
// store, and SyncRemoteName the graph's sync remote (the one place its URL is set).
const (
	SyncRelayRemote = "sync_relay"
	SyncRemoteName  = "sync"
	// SyncInboundBranch is the branch of the store the relay clone puts the sync
	// remote's main on; the server fetches it as remotes/sync_relay/remote.
	SyncInboundBranch = "remote"
)

// Relay is a relay other packages drive: the backup's mechanics with another
// remote name, store path and branch names (ADR 0455 §2).
type Relay struct{ r relay }

// SyncRelayAt is the sync relay under mugicrewDir (the git common dir's mugicrew/),
// beside the backup relay.
func SyncRelayAt(mugicrewDir string) Relay {
	return Relay{relayIn(mugicrewDir, "sync-relay", SyncRelayRemote, SyncInboundBranch, SyncRemoteName, Branch)}
}

// EnsureRemote makes the graph's relay remote point at the relay's store.
func (x Relay) EnsureRemote(beadsDir string) error { return x.r.ensureRemote(beadsDir) }

// Seed makes a store that does not exist yet from the destination when the live store is
// shallow, so the server's push into it is not from a shallow store into an empty one.
func (x Relay) Seed(beadsDir, url string, c Creds) error { return x.r.seed(beadsDir, url, c) }

// Inbound brings the destination's main into the store as the inbound branch: the
// clone is built or repaired, it fetches the destination with c (the password in
// that one child's environment only), and pushes what it fetched. The store must
// already hold the graph's main (the server's credential-free push creates it).
func (x Relay) Inbound(url string, c Creds) error {
	if err := x.r.ensureClone(url); err != nil {
		return err
	}
	args := append(userArgs(c), x.r.dest)
	if _, err := Dolt(x.r.clone, passwordEnvOf(c), append([]string{"fetch"}, args...)...); err != nil {
		return err
	}
	if _, err := Dolt(x.r.clone, nil, "branch", "-f", x.r.pushed, "remotes/"+x.r.dest+"/"+x.r.branch); err != nil {
		return err
	}
	_, err := Dolt(x.r.clone, nil, "push", "--force", "origin", x.r.pushed)
	return err
}

// Outbound pulls the graph's main the server pushed to the store into the clone
// and pushes it to the destination; a push rejected as behind is an error.
func (x Relay) Outbound(url string, c Creds) error {
	if err := x.r.ensureClone(url); err != nil { // a clone that cannot pull is rebuilt from the store
		return err
	}
	return x.r.pushDestination(c, false)
}

// StoreExists reports whether the relay's bare store has been created.
func (x Relay) StoreExists() bool {
	_, err := os.Stat(x.r.store)
	return err == nil
}

// Shallow reports whether the relay's store was re-cut with a --depth clone.
func (x Relay) Shallow() bool { return x.r.shallow() }

// Root is the relay's directory under the git common dir's mugicrew/.
func (x Relay) Root() string { return x.r.root }

// FlockNB opens path (creating it and its directory) and takes a non-blocking
// exclusive flock on it; syscall.EWOULDBLOCK means another holder has it.
func FlockNB(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// BackupRelayAt is the backup relay under mugicrewDir (the git common dir's mugicrew/).
func BackupRelayAt(mugicrewDir string) Relay { return Relay{relayAt(mugicrewDir)} }

// Store is the path of the relay's bare store, and StoreURL its file:// URL.
func (x Relay) Store() string    { return x.r.store }
func (x Relay) StoreURL() string { return x.r.storeURL() }

// Clone is the path of the relay's working clone.
func (x Relay) Clone() string { return x.r.clone }

// ResetClone discards the relay's working clone, for a store replaced under it; the next
// EnsureClone rebuilds it from the store.
func (x Relay) ResetClone() error { return os.RemoveAll(x.r.clone) }

// EnsureClone builds or repairs the relay's working clone, its destination remote at url.
func (x Relay) EnsureClone(url string) error { return x.r.ensureClone(url) }

// Mark pushes the clone's main to the store as the pushed branch.
func (x Relay) Mark() error { return x.r.mark() }

// RemoteName is the graph's remote that points at the relay's store.
func (x Relay) RemoteName() string { return x.r.remote }

// BoundaryOf is boundaryOf for tests.
func BoundaryOf(rows [][]string) []string { return boundaryOf(rows) }
