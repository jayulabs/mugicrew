package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
)

// The cycle and the resolve steps the verb runs; a test replaces them.
var (
	syncCycle   = graphsync.Sync
	syncList    = graphsync.List
	syncResolve = graphsync.Resolve
	syncRename  = graphsync.Rename
)

const syncUsage = "usage: mugicrew sync [--conflicts | --ours <ids> --theirs <ids> | --all-ours | --all-theirs | --rename <id>]"

// parseResolve reads the resolve flags: --conflicts alone lists; --ours and --theirs
// each take the ids that follow (space or comma separated); --all-ours and
// --all-theirs stand alone.
func parseResolve(argv []string) (list bool, p graphsync.Picks, ok bool) {
	var side *[]string
	n := 0
	for _, a := range argv {
		switch a {
		case "--conflicts":
			list, side = true, nil
		case "--all-ours":
			p.AllOurs, side = true, nil
		case "--all-theirs":
			p.AllTheirs, side = true, nil
		case "--ours":
			side = &p.Ours
		case "--theirs":
			side = &p.Theirs
		default:
			if side == nil || strings.HasPrefix(a, "-") {
				return false, p, false
			}
			for _, id := range strings.Split(a, ",") {
				if id != "" {
					*side = append(*side, id)
				}
			}
			continue
		}
		n++
	}
	switch {
	case list:
		return true, p, n == 1
	case p.AllOurs && p.AllTheirs, (p.AllOurs || p.AllTheirs) && (p.Ours != nil || p.Theirs != nil):
		return false, p, false
	}
	return false, p, n > 0
}

// runSync is `mugicrew sync` (ADR 0445): one commit, fetch, merge and push cycle of
// the Bead Graph with its sync remote, printing what it pulled and pushed or why it
// failed. A held lock and a synced run exit 0; no sync remote, a transient failure
// and a repair failure exit 1; a conflict hold exits 2 and a skew hold 3.
func runSync(argv []string, w, errw io.Writer) int {
	if len(argv) != 0 && argv[0] == "--rename" {
		if len(argv) != 2 || strings.HasPrefix(argv[1], "-") {
			fmt.Fprintln(errw, syncUsage)
			return 1
		}
		return runSyncRename(argv[1], w, errw)
	}
	if len(argv) != 0 {
		list, picks, ok := parseResolve(argv)
		if !ok {
			fmt.Fprintln(errw, syncUsage)
			return 1
		}
		if list {
			return runSyncList(w, errw)
		}
		return runSyncResolve(picks, w, errw)
	}
	out, res, err := syncCycle(os.Getenv("BEADS_DIR"), eventlog.SyncCLI)
	switch {
	case out == graphsync.Held:
		fmt.Fprintln(w, "sync: another sync is running; skipped")
	case errors.Is(err, graphsync.ErrNoRemote), errors.Is(err, graphsync.ErrRefused):
		fmt.Fprintln(errw, err)
		return 1
	case err != nil:
		var se *graphsync.Error
		class := eventlog.SyncTransient
		if errors.As(err, &se) {
			class = se.Class
		}
		fmt.Fprintf(errw, "sync failed (%s): %v\n", class, err)
		return failExit(class)
	default:
		fmt.Fprintf(w, "sync: pulled %d, pushed %d\n", res.Pulled, res.Pushed)
	}
	return 0
}

// failExit is the exit code of a sync that failed with class: a conflict hold 2, a skew
// hold 3, anything else 1 (run it again).
func failExit(class string) int {
	switch class {
	case eventlog.SyncConflict:
		return 2
	case eventlog.SyncSkew:
		return 3
	}
	return 1
}

// runSyncList is `mugicrew sync --conflicts` (ADR 0454 §4): what each side would drop,
// from a rolled-back merge.
func runSyncList(w, errw io.Writer) int {
	l, err := syncList(os.Getenv("BEADS_DIR"))
	if err != nil {
		fmt.Fprintf(errw, "sync: %v\n", strings.TrimPrefix(err.Error(), "sync: "))
		return 1
	}
	fmt.Fprint(w, l.String())
	return 0
}

// runSyncResolve is `mugicrew sync --ours/--theirs` (ADR 0454): a refusal exits 2 (the
// hold stands), a transient failure 1, a skew 3, a post-commit failure 1 (class repair:
// the hold is over).
func runSyncResolve(p graphsync.Picks, w, errw io.Writer) int {
	out, res, err := syncResolve(os.Getenv("BEADS_DIR"), eventlog.SyncCLI, p)
	var refused *graphsync.ResolveRefused
	var se *graphsync.Error
	switch {
	case out == graphsync.Held:
		fmt.Fprintln(w, "sync: another sync is running; try again")
		return 1
	case errors.As(err, &refused):
		fmt.Fprintln(errw, refused.Msg)
		return 2
	case errors.Is(err, graphsync.ErrNoRemote), errors.Is(err, graphsync.ErrRefused):
		fmt.Fprintln(errw, err)
		return 1
	case errors.As(err, &se):
		fmt.Fprintf(errw, "sync failed (%s): %v\n", se.Class, err)
		if se.Class == eventlog.SyncConflict {
			return 1 // a conflict after the commit cannot recur; the refusal above carries the hold's 2
		}
		return failExit(se.Class)
	case err != nil:
		fmt.Fprintf(errw, "sync failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(w, "sync: resolved; pulled %d, pushed %d\n", res.Pulled, res.Pushed)
	return 0
}

// runSyncRename is `mugicrew sync --rename <id>` (ADR 0453): a refusal or an interrupted
// rename exits 1 (run it again), a sync that still holds on beads edited on both Devices
// 2 (the rename is kept), a skew 3.
func runSyncRename(id string, w, errw io.Writer) int {
	out, res, ren, err := syncRename(os.Getenv("BEADS_DIR"), eventlog.SyncCLI, id)
	var refused *graphsync.ResolveRefused
	var se *graphsync.Error
	if ren != nil && len(ren.Beads) > 0 {
		fmt.Fprintf(w, "sync: renamed %s to %s (%d beads, deepest first)\n", ren.Old, ren.New, len(ren.Beads))
	}
	switch {
	case out == graphsync.Held:
		fmt.Fprintln(w, "sync: another sync is running; try again")
		return 1
	case errors.As(err, &refused):
		fmt.Fprintln(errw, refused.Msg)
		return 1
	case errors.Is(err, graphsync.ErrNoRemote), errors.Is(err, graphsync.ErrRefused):
		fmt.Fprintln(errw, err)
		return 1
	case errors.As(err, &se):
		fmt.Fprintf(errw, "sync failed (%s): %v\n", se.Class, err)
		if se.Class == eventlog.SyncConflict && ren != nil && ren.New != "" {
			fmt.Fprintf(errw, "sync: the rename is kept; the hold stands on beads edited on both Devices alone (%s): resolve with mugicrew sync --conflicts\n", strings.Join(ren.Held, ", "))
		}
		return failExit(se.Class)
	case err != nil:
		fmt.Fprintf(errw, "sync: rename stopped: %v; run mugicrew sync --rename %s again\n", err, id)
		return 1
	}
	fmt.Fprintf(w, "sync: pulled %d, pushed %d\n", res.Pulled, res.Pushed)
	return 0
}
