package history

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
)

// The names a Copy goes by in doctor, errors and the Bounding steps.
const (
	CopyLive        = "live"
	CopyBackupRelay = "backup relay"
	CopySyncRelay   = "sync relay"
)

// Copy is one Device-side copy of the Bead Graph as doctor's "history window" row reads it:
// its oldest commit and its size on disk (ADR 0481).
type Copy struct {
	Name   string // CopyLive, CopyBackupRelay or CopySyncRelay
	Oldest time.Time
	Bytes  int64
}

// namedRelay is a relay with the name doctor and errors call it by.
type namedRelay struct {
	name string
	r    backup.Relay
}

// Copies reads the live store, the backup relay and, when a sync remote is configured, the
// sync relay. A relay with no store yet is left out: nothing was pushed, so nothing is cut.
func Copies(beadsDir, mugicrewDir string) ([]Copy, error) {
	rows, err := backup.Query(beadsDir, "select min(date) from dolt_log('main')")
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		return nil, fmt.Errorf("read the live store's oldest commit: %w", orUnread(err))
	}
	oldest, err := backup.ParseDate(rows[0][0])
	if err != nil {
		return nil, err
	}
	db, err := bd.DoltDatabase(beadsDir)
	if err != nil {
		return nil, err
	}
	out := []Copy{{CopyLive, oldest, dirSize(liveStore(beadsDir, db))}}
	relays := []namedRelay{{CopyBackupRelay, backup.BackupRelayAt(mugicrewDir)}}
	if _, ok, err := backup.RemoteByName(beadsDir, backup.SyncRemoteName); err != nil {
		return nil, err
	} else if ok {
		relays = append(relays, namedRelay{CopySyncRelay, backup.SyncRelayAt(mugicrewDir)})
	}
	for _, x := range relays {
		if !x.r.StoreExists() {
			continue
		}
		o, err := relayOldest(x.r)
		if err != nil {
			return nil, fmt.Errorf("read the %s's oldest commit: %w", x.name, err)
		}
		out = append(out, Copy{x.name, o, dirSize(x.r.Store())})
	}
	return out, nil
}

// dirSize is the bytes under dir; an unreadable entry counts as zero.
func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
