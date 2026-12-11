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

// CommitsPerDay is the restore drill's and the second-Device clone's first --depth guess
// per day of window: a source that cannot be walked over SQL cannot be asked for its depth
// (Spec D7, FR 32).
const CommitsPerDay = 1000

// CloneBounded clones source into dest (which must not exist) holding at least the window
// before now: a dolt clone --depth of the window's days times perDay, walked, and re-cloned at
// double the depth until its oldest commit is no newer than the window's start, or the clone
// holds the whole history (Spec D7; ADR 0482 §6). It returns the depth that covered. A
// generous first depth is trimmed to the window by the next due Bounding. It ships with no
// caller outside tests on purpose: the restore drill and the second-Device clone are hand-run
// steps in docs/install.md, and this is the tested, executable model of the doubling they
// document, kept beside Depth so the two cannot drift apart.
func CloneBounded(source, dest string, window time.Duration, perDay int) (int, error) {
	start := now().Add(-window)
	days := int((window + 24*time.Hour - 1) / (24 * time.Hour))
	depth := days * perDay
	if depth < 1 {
		depth = 1
	}
	for {
		if err := os.RemoveAll(dest); err != nil {
			return 0, err
		}
		if _, err := backup.Dolt(filepath.Dir(dest), nil, "clone", "--depth", strconv.Itoa(depth), source, filepath.Base(dest)); err != nil {
			return 0, fmt.Errorf("clone --depth %d: %w", depth, err)
		}
		held, oldest, err := walkClone(dest)
		if err != nil {
			return 0, err
		}
		if held < depth || !oldest.After(start) {
			return depth, nil // the whole history, or the boundary commit is outside the window
		}
		depth *= 2
	}
}

// walkClone is how many commits main holds in the clone at dir, and the oldest one's date.
func walkClone(dir string) (int, time.Time, error) {
	out, err := backup.Dolt(dir, nil, "sql", "-r", "csv", "-q", "select count(*), min(date) from dolt_log('main')")
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("walk the clone: %w", err)
	}
	rows, err := backup.ParseRows(strings.TrimSpace(out))
	if err != nil || len(rows) == 0 || len(rows[0]) < 2 {
		return 0, time.Time{}, fmt.Errorf("walk the clone: unreadable output %q", out)
	}
	n, err := strconv.Atoi(rows[0][0])
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("walk the clone: %w", err)
	}
	oldest, err := backup.ParseDate(rows[0][1])
	return n, oldest, err
}
