package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/location"
)

const backupUsage = "usage: mugicrew backup push [--force [--seed-from <url>]]"

// runBackup is `mugicrew backup push` (ADR 0370): one push of the Bead Graph's
// unpushed commits to its backup remote. A held lock, a nothing-to-push run and
// a success exit 0 (--force seeds only a backup remote with no main or only the empty starting commit; --seed-from <url>, only with --force, names the full-history copy a bounded graph with no sync remote seeds its relay from); no backup remote, a refused push (a copy) and a failed push exit 1.
func runBackup(argv []string, w, errw io.Writer) int {
	force, seedFrom, ok := parseBackupFlags(argv, errw)
	if !ok {
		return 1
	}
	var (
		out                 backup.Outcome
		overwritten, source string
		err                 error
	)
	if force { // seeds a backup remote with no main or only the empty starting commit; the loop calls Sync
		out, overwritten, source, err = backup.SyncForce(os.Getenv("BEADS_DIR"), eventlog.BackupCLI, seedFrom)
	} else {
		out, err = backup.Sync(os.Getenv("BEADS_DIR"), eventlog.BackupCLI)
	}
	switch {
	case out == backup.Held:
		fmt.Fprintln(w, "backup: another push is running; skipped")
	case out == backup.Refused:
		fmt.Fprintln(errw, "backup:", err.Error()+"; "+location.OwnHint)
		return 1
	case err != nil && errors.Is(err, backup.ErrNoRemote):
		fmt.Fprintln(errw, err)
		return 1
	case err != nil:
		fmt.Fprintln(errw, "backup:", err)
		return 1
	}
	line := "backup: seeded"
	if overwritten != "" {
		line += " over the destination's empty starting commit " + overwritten
	}
	if source != "" {
		line += " from " + source
	}
	if overwritten != "" || source != "" {
		fmt.Fprintln(w, line)
	}
	return 0
}

// parseBackupFlags reads `push [--force] [--seed-from <url>]` (either order). Anything else,
// a repeated flag, an empty URL or --seed-from without --force prints the usage to errw and
// returns ok false, before anything runs.
func parseBackupFlags(argv []string, errw io.Writer) (force bool, seedFrom string, ok bool) {
	bad := func(extra string) (bool, string, bool) {
		fmt.Fprintln(errw, backupUsage+extra)
		return false, "", false
	}
	if len(argv) == 0 || argv[0] != "push" {
		return bad("")
	}
	seen := false
	for i := 1; i < len(argv); i++ {
		switch {
		case argv[i] == "--force" && !force:
			force = true
		case argv[i] == "--seed-from" && !seen && i+1 < len(argv) && argv[i+1] != "":
			seen = true
			i++
			seedFrom = argv[i]
		default:
			return bad("")
		}
	}
	if seen && !force {
		return bad("; --seed-from needs --force")
	}
	return force, seedFrom, true
}
