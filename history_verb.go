package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/history"
)

const historyUsage = "usage: mugicrew history bound"

// historyBound is Bounding, a seam for the verb's tests.
var historyBound = history.Bound

// runHistory is `mugicrew history bound` (ADR 0482): Bounding the Device-side copies of the
// Bead Graph back within the History window. A refusal and a failure exit 1; the failure is
// also recorded for doctor and emitted as history.failed. A held lock prints 'skipped' and exits 0,
// as backup push does.
func runHistory(argv []string, w, errw io.Writer) int {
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
