package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jayulabs.org/mugicrew/backup"
)

// Depth is the dolt clone --depth that covers the window starting at start, read from the
// Bead Graph's own server: the commits on main from start on, plus the boundary commit
// below them (Spec D3). oldest is main's oldest commit date there. It reads the live store,
// not a relay's clone: a plain clone of a bounded store cannot walk dolt_log past its
// boundary, while the live store (full, or itself a --depth clone) can.
func Depth(beadsDir string, start time.Time) (depth int, oldest time.Time, err error) {
	if depth, err = countWindow(beadsDir, "main", start); err != nil {
		return 0, time.Time{}, err
	}
	rows, err := backup.Query(beadsDir, "select min(date) from dolt_log('main')")
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		return 0, time.Time{}, fmt.Errorf("read the oldest commit: %w", orUnread(err))
	}
	if oldest, err = backup.ParseDate(rows[0][0]); err != nil {
		return 0, time.Time{}, err
	}
	return depth, oldest, nil
}

// depthFrom is Depth counted from the head of the store at clone instead of main's: the relay's
// main can sit behind the graph's, and a re-cut deeper than the store holds fails. The graph
// holds every commit in the window, so it can count from any head the store holds.
func depthFrom(beadsDir, clone string, start time.Time) (int, error) {
	head, err := headIn(clone)
	if err != nil {
		return 0, err
	}
	return countWindow(beadsDir, head, start)
}

// countWindow is the dolt clone --depth that covers the window from start, counted on the
// graph's server from rev (a branch or commit): the commits from start on, plus the boundary.
func countWindow(beadsDir, rev string, start time.Time) (int, error) {
	rows, err := backup.Query(beadsDir, "select count(*) from dolt_log("+backup.Quote(rev)+") where date >= '"+start.UTC().Format(backup.SQLTime)+"'")
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		return 0, fmt.Errorf("count the commits in the window from %s: %w", short(rev), orUnread(err))
	}
	n, err := strconv.Atoi(rows[0][0])
	if err != nil {
		return 0, fmt.Errorf("count the commits in the window from %s: %w", short(rev), err)
	}
	return n + 1, nil
}

func orUnread(err error) error {
	if err == nil {
		return fmt.Errorf("unreadable output")
	}
	return err
}

// RecutStore re-cuts the bare store at store from itself: a dolt clone --depth of
// sourceURL into a scratch dir beside it, dolt gc'd (Dolt refuses a store holding a chunk
// journal as a file:// remote), whose .dolt/noms then becomes the store (Spec D3). A re-cut
// can only be as deep as its source: asking for more fails cleanly (Commit not found ...
// shallow clone) and leaves the store as it was, as does any later failure.
func RecutStore(sourceURL, store string, depth int) error {
	scratch := store + ".recut"
	if err := os.RemoveAll(scratch); err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	if _, err := backup.Dolt(filepath.Dir(scratch), nil, "clone", "--depth", strconv.Itoa(depth), sourceURL, filepath.Base(scratch)); err != nil {
		return fmt.Errorf("clone --depth %d: %w", depth, err)
	}
	return backup.AdoptClone(scratch, store)
}

// relayOldest is the date of a relay's oldest commit: the recorded boundary when its store is
// shallow and the record exists, else the oldest commit its working clone walks.
func relayOldest(r backup.Relay) (time.Time, error) {
	if r.Shallow() {
		if b, err := os.ReadFile(filepath.Join(r.Root(), backup.OldestFile)); err == nil {
			if t, err := backup.ParseDate(strings.TrimSpace(string(b))); err == nil {
				return t, nil
			}
		}
	}
	return backup.CloneOldest(r.Clone())
}
