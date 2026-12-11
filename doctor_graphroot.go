package main

import (
	"errors"
	"fmt"
	"io"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
	"jayulabs.org/mugicrew/git"
)

const graphRootRow = "Bead Graph root"

// graphRootPre is the row's precondition.
const graphRootPre = "a committed Graph id row that confirms against this Bead Graph's root"

// Seams, vars so tests stub them.
var (
	doctorGraphRootCheck = bd.CheckGraphRow
	doctorGraphRoot      = bd.GraphRoot
	graphRootSeed        = bd.SeedGraphRoot
)

// checkGraphRoot is the Bead Graph root row, beside the bd sql-server row: the
// stored root file, confirmed by hash under doctor's deadline. It skips, like the
// other bd-dependent rows, when bd or its server is unavailable.
func checkGraphRoot(root string) []result {
	skip := func(why string) []result { return []result{quiet(stSkip, graphRootRow, why)} }
	if root == "" {
		return skip("no git repo")
	}
	if bdServerMismatch {
		return bdMismatchSkip(graphRootRow)
	}
	if _, err := lookPath("bd"); err != nil {
		return skip("bd not on PATH")
	}
	beads, why, ok := resolveBeadsDir(root)
	if !ok {
		return skip(why)
	}
	if server, err := bdserver.ServerMode(beads); err != nil || !server {
		return skip("not a server-mode store")
	}
	if g := doctorHolderProbe(beads).Grade; g != bdserver.Healthy && g != bdserver.Warn {
		return skip("bd sql-server not running")
	}
	stored, st, err := doctorGraphRootCheck(beads)
	if err != nil {
		if isBDTimeout(err) {
			return []result{bdTimeoutRow(graphRootRow)}
		}
		return []result{problem(stFail, graphRootRow, "check failed: "+firstLine(err.Error()), graphRootPre,
			manual("", "see the bd sql-server row; run mugicrew doctor again after fixing it"))}
	}
	switch st {
	case bd.RowConfirmed:
		return []result{quiet(stOK, graphRootRow, shortHash(stored))}
	case bd.RowShallow:
		return []result{quiet(stOK, graphRootRow, shortHash(stored)+" (shallow store, trusted)")}
	case bd.RowMismatch:
		root := "unread"
		if r, err := doctorGraphRoot(beads); err == nil {
			root = shortHash(r)
		}
		return []result{problem(stFail, graphRootRow, "the Graph id row "+shortHash(stored)+" is not this graph's root commit "+root+"; a human decides which is right", graphRootPre, manual("", "no fix: compare the row with the root commit, then correct or re-init"))}
	case bd.RowAbsentBounded:
		return []result{problem(stWarn, graphRootRow, "no Graph id row on a bounded copy; lands and MR checks hold", graphRootPre,
			manual("", "sync from a seeded copy, or re-cut from a full one"))}
	}
	return []result{problem(stWarn, graphRootRow, "no Graph id row; the first land on a large graph scans", graphRootPre, graphRootFix())}
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

// graphRootFix seeds the row by the cold scan in a fresh process (mugicrew bdroot fill),
// so doctor's own deadlines, armed in this process, never cut it.
func graphRootFix() fix {
	exe := "mugicrew"
	if p, err := doctorExe(); err == nil && p != "" {
		exe = p
	}
	f := manual("", "run `mugicrew bdroot fill` to seed the row; on a large graph it can take minutes")
	f.safe = []string{exe, "bdroot", "fill"}
	return f
}

// runGraphRootFill is `mugicrew bdroot fill`, the Safe fix of the Bead Graph
// root row: the cold scan with its dolt-client fallback, committed as the Graph id row. It clears every
// bd and dolt deadline: route 1 keeps bd's own cutoff, route 2 runs to completion
// or the human's interrupt.
func runGraphRootFill(argv []string, w io.Writer) error {
	if len(argv) != 1 || argv[0] != "fill" {
		return errors.New("usage: mugicrew bdroot fill")
	}
	bd.SetDeadline(0)
	bd.DoltDeadline = 0
	root, err := git.RepoRoot()
	if err != nil {
		return fmt.Errorf("bdroot fill: %w", err)
	}
	beads, why, ok := resolveBeadsDir(root)
	if !ok {
		return fmt.Errorf("bdroot fill: %s", why)
	}
	h, err := graphRootSeed(beads)
	if err != nil {
		return fmt.Errorf("bdroot fill: %w", err)
	}
	fmt.Fprintf(w, "seeded Graph id row %s in %s\n", shortHash(h), beads)
	return nil
}
