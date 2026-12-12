package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/history"
)

const historyUsage = "usage: mugicrew history bound | undo <checkpoint-id> --evidence <text> [--title <text>]"

// undoCap is how many mainline commits `history undo` reads to find a land: far past the
// History tab's window, so an old land still resolves.
const undoCap = 1000

// The undo verb's reads and write, seams for its tests.
var (
	undoMainline = func() ([]git.MainlineCommit, error) {
		return git.MainlineLogAcross(undoCap, cfglayer.Repos("."))
	}
	undoBeads = bd.ListAll
	undoShow  = bd.Show
	undoFile  = bd.NewRollbackUnder
)

// historyBound is Bounding, a seam for the verb's tests.
var historyBound = history.Bound

// runHistory is `mugicrew history bound` (ADR 0482): Bounding the Device-side copies of the
// Bead Graph back within the History window. A refusal and a failure exit 1; the failure is
// also recorded for doctor and emitted as history.failed. A held lock prints 'skipped' and exits 0,
// as backup push does.
func runHistory(argv []string, w, errw io.Writer) int {
	if len(argv) > 0 && argv[0] == "undo" {
		if refuseCrewmate("history undo", "file Rollbacks", "filed", errw) { // before the arguments are read
			return 1
		}
		return runHistoryUndo(argv[1:], w, errw)
	}
	if len(argv) != 1 || argv[0] != "bound" {
		fmt.Fprintln(errw, historyUsage)
		return 1
	}
	root, err := git.RepoRoot()
	if err != nil {
		fmt.Fprintln(errw, "history:", err)
		return 1
	}
	common, err := git.CommonDir()
	if err != nil {
		fmt.Fprintln(errw, "history:", err)
		return 1
	}
	out, err := historyBound(os.Getenv("BEADS_DIR"), root, filepath.Join(common, "mugicrew"), eventlog.BackupCLI)
	var refusal *history.Refusal
	switch {
	case errors.As(err, &refusal):
		fmt.Fprintln(errw, err)
		return 1
	case out == history.Held:
		fmt.Fprintln(w, "history: another Bounding, backup push or sync is running; skipped")
	case err != nil:
		fmt.Fprintln(errw, err)
		return 1
	default:
		fmt.Fprintln(w, "history: Bounded: every Device-side copy is within the History window")
	}
	return 0
}

// runHistoryUndo is `mugicrew history undo <checkpoint-id> --evidence E [--title T]`: the
// History tab's u form (ADR 0047). The Checkpoint's land is found on mainline by its trailer and
// judged by the tab's own refusal table; a pass files a Rollback of it and moves nothing on
// mainline. --evidence is the whole guard. No launch lock.
func runHistoryUndo(argv []string, w, errw io.Writer) int {
	fs := flag.NewFlagSet("history undo", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	evidence := fs.String("evidence", "", "")
	title := fs.String("title", "", "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil || strings.TrimSpace(id) == "" {
		fmt.Fprintln(errw, historyUsage)
		return 1
	}
	if strings.TrimSpace(*evidence) == "" {
		fmt.Fprintln(errw, "history undo: --evidence is required: it is the whole guard")
		return 1
	}
	cs, err := undoMainline()
	if err != nil {
		fmt.Fprintln(errw, "history undo:", err)
		return 1
	}
	beads, err := undoBeads()
	if err != nil {
		fmt.Fprintln(errw, "history undo:", err)
		return 1
	}
	land, found := history.FindLand(cs, id)
	if why := history.RollbackRefusal(history.Classify(land, history.Badges(cs, beads)), found); why != "" {
		fmt.Fprintf(errw, "history undo: %s: %s\n", id, why)
		return 1
	}
	// Read the Checkpoint fresh so the Rollback copies its own context: and repo: stamp.
	target, err := undoShow(id)
	if err != nil {
		fmt.Fprintln(errw, "history undo:", err)
		return 1
	}
	t := strings.TrimSpace(*title)
	if t == "" {
		t = "Roll back " + cmp.Or(target.Title, id)
	}
	rb, err := undoFile(t, *evidence, target, bd.AcceptedRace("0438", "2: rollback create"))
	if err != nil {
		fmt.Fprintln(errw, "history undo:", err)
		return 1
	}
	fmt.Fprintf(w, "filed Rollback %s of %s\n", rb, id)
	return 0
}
