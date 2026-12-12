// Package backup is the single seam for every touch of a Bead Graph's backup
// remote (a Dolt remote named backup on the bd-managed sql-server's database).
// SQL goes to that server over the dolt CLI as a SQL client, never bd sql, whose
// client caps a call at about 10 s (a large push outlasts it). It never starts
// the server: a down server is an error. The server only pushes main to the
// backup relay's bare store; the destination is dialed by a dolt CLI child in the
// relay's clone, which alone gets the password (relay.go, ADR 0455).
package backup

import (
	"encoding/csv"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// RemoteName and Branch name the remote and the branch the backup pushes.
const (
	RemoteName = "backup"
	Branch     = "main"
)

// SQL executes one SQL statement against the graph's sql-server and returns the
// result as CSV (header row first); a var so tests stub it. The query itself lives in bd.
var SQL = bd.DoltSQL

// Remote is the backup remote's url, ok false when the graph has none.
func Remote(beadsDir string) (url string, ok bool, err error) {
	return RemoteByName(beadsDir, RemoteName)
}

// RemoteByName is the url of the graph's Dolt remote called name, ok false when
// the graph has none by that name.
func RemoteByName(beadsDir, name string) (url string, ok bool, err error) {
	rows, err := Query(beadsDir, "select url from dolt_remotes where name = "+Quote(name))
	if err != nil || len(rows) == 0 || len(rows[0]) == 0 {
		return "", false, err
	}
	return rows[0][0], true, nil
}

// RemoteURLs is the url of every Dolt remote the graph has, whatever its name.
func RemoteURLs(beadsDir string) ([]string, error) {
	rows, err := Query(beadsDir, "select url from dolt_remotes")
	if err != nil {
		return nil, err
	}
	var urls []string
	for _, r := range rows {
		if len(r) > 0 && r[0] != "" {
			urls = append(urls, r[0])
		}
	}
	return urls, nil
}

// Unpushed is the count of commits on main the relay's pushed mark lacks, and
// the date of the oldest (zero when count is 0). With no mark (no backup_relay
// remote, or the tracking ref does not exist) every commit main reaches is
// unpushed. It only reads: the verb alone fetches the mark.
func Unpushed(beadsDir string) (count int, oldest time.Time, err error) {
	mark := "remotes/" + RelayRemote + "/" + PushedBranch
	rows, err := Query(beadsDir, "select count(*) from dolt_remote_branches where name = "+Quote(mark))
	if err != nil {
		return 0, time.Time{}, err
	}
	rng := Branch
	if len(rows) > 0 && len(rows[0]) > 0 && rows[0][0] != "0" {
		rng = mark + ".." + Branch
	}
	rows, err = Query(beadsDir, "select count(*), min(date) from dolt_log('"+rng+"')")
	if err != nil {
		return 0, time.Time{}, err
	}
	if len(rows) == 0 || len(rows[0]) < 2 {
		return 0, time.Time{}, fmt.Errorf("backup: unreadable unpushed count")
	}
	if count, err = strconv.Atoi(rows[0][0]); err != nil {
		return 0, time.Time{}, fmt.Errorf("backup: unpushed count %q: %w", rows[0][0], err)
	}
	if count > 0 {
		if oldest, err = parseDate(rows[0][1]); err != nil {
			return 0, time.Time{}, err
		}
	}
	return count, oldest, nil
}

// pushCall is the server's credential-free push of main to the relay's bare store.
// force is only for the first push after the relay was seeded from the sync database, which
// moves the relay's main back from another Device's unpulled commits onto live main.
func pushCall(force bool) string {
	if force {
		return "CALL DOLT_PUSH('--force', " + Quote(RelayRemote) + ", " + Quote(Branch) + ")"
	}
	return "CALL DOLT_PUSH(" + Quote(RelayRemote) + ", " + Quote(Branch) + ")"
}

// Quote is s as a SQL string literal: Dolt reads a backslash as an escape, so it is doubled with the quote.
func Quote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", "''").Replace(s) + "'"
}

// Query runs q and returns its data rows, the header dropped.
func Query(beadsDir, q string) ([][]string, error) {
	out, err := SQL(beadsDir, q)
	if err != nil {
		return nil, err
	}
	return ParseRows(out)
}

// ParseRows is a SQL client's CSV output as its data rows, the header dropped.
func ParseRows(out string) ([][]string, error) {
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("backup: unreadable sql output: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[1:], nil
}

func parseDate(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", time.RFC3339Nano, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("backup: unreadable commit date %q", s)
}

// ErrTimeout is bd.ErrDoltTimeout: what a read returns when the sql-server did
// not answer within bd.DoltDeadline.
var ErrTimeout = bd.ErrDoltTimeout

// StaleAfter is how old the oldest unpushed commit may be before the backup is stale.
const StaleAfter = 24 * time.Hour

// Stale reports whether the backup has gone stale: some commit is unpushed
// (oldest non-zero) and the oldest is over StaleAfter old at now.
func Stale(oldest, now time.Time) bool {
	return !oldest.IsZero() && now.Sub(oldest) > StaleAfter
}

// SameFilesystem reports whether url is a file:// destination on the same device
// as beadsDir, using the nearest existing parent of a path not yet created. Any
// other URL kind, or an unreadable path, is false.
func SameFilesystem(url, beadsDir string) bool {
	path, ok := strings.CutPrefix(url, "file://")
	if !ok {
		return false
	}
	want, err := deviceOf(beadsDir)
	if err != nil {
		return false
	}
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if got, err := deviceOf(p); err == nil {
			return got == want
		}
		if p == filepath.Dir(p) {
			return false
		}
	}
}

func deviceOf(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}
