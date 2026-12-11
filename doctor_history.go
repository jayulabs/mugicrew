package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/history"
)

const (
	historyWindowRow   = "history window"
	historyBoundingRow = "history bounding"
	// historyOverdue is how long past 2× the window a copy may stay due before the row warns.
	historyOverdue = 7 * 24 * time.Hour
)

// The history module's reads, vars so tests stub them like doctorBackupRemote.
var (
	doctorHistoryCopies = history.Copies
	doctorHistoryRecord = history.ReadRecord
	doctorHistoryDir    = func() (string, error) {
		c, err := git.CommonDir()
		return filepath.Join(c, "mugicrew"), err
	}
)

// historySkipRows are both history rows skipped, for a graph Bounding cannot run on.
func historySkipRows(why string) []result {
	return []result{quiet(stSkip, historyWindowRow, why), quiet(stSkip, historyBoundingRow, why)}
}

// historyInput is what backupRows learned for the history rows: the graph's path when it is
// a server store with a backup remote, else why they skip. Set only by checkBdStoreAndBackup
// (through backupRowsSeen), so the history rows ride the same bd read.
type historyInput struct{ beadsDir, why string }

var historySeen historyInput

// checkHistory is the two history rows, after backupRows has run.
func checkHistory(root string) []result {
	if root == "" {
		return historySkipRows("needs the backup remote")
	}
	if bdServerMismatch {
		return historySkipRows(bdMismatchDetail)
	}
	if historySeen.beadsDir == "" {
		return historySkipRows(historySeen.why)
	}
	return historyRows(root, historySeen.beadsDir)
}

// historyRows are the "history window" and "history bounding" rows (ADR 0481), beside the
// backup rows, for a server store with a backup remote. Neither ever runs Bounding: every
// fix is manual, and only a failed rollback reads FAIL.
func historyRows(root, beadsDir string) []result {
	dir, err := doctorHistoryDir()
	if err != nil {
		return historySkipRows("the git common dir is unreadable: " + firstLine(err.Error()))
	}
	now := doctorNow()
	return []result{historyWindowRowOf(root, beadsDir, dir, now), historyBoundingRowOf(beadsDir, dir)}
}

func historyWindowRowOf(root, beadsDir, mugicrewDir string, now time.Time) result {
	copies, err := doctorHistoryCopies(beadsDir, mugicrewDir)
	if isBDTimeout(err) {
		return bdTimeoutRow(historyWindowRow)
	}
	if err != nil {
		return quiet(stSkip, historyWindowRow, "copies unreadable: "+firstLine(err.Error()))
	}
	setting := history.WindowSetting(root)
	window := setting.Window()
	parts := []string{fmt.Sprintf("%d d window", setting.Days)}
	var overdue []string
	for _, c := range copies {
		age := now.Sub(c.Oldest)
		p := fmt.Sprintf("%s %d d %.1f GB", c.Name, int(age.Hours()/24), float64(c.Bytes)/1e9)
		if age > 2*window {
			p += " (due)"
		}
		if age > 2*window+historyOverdue {
			overdue = append(overdue, c.Name)
		}
		parts = append(parts, p)
	}
	detail := strings.Join(parts, " · ")
	if len(overdue) == 0 {
		return quiet(stOK, historyWindowRow, detail)
	}
	return problem(stWarn, historyWindowRow, detail+"; overdue: "+strings.Join(overdue, ", "),
		"every Device-side copy's oldest commit is under 2× the window + 7 d old",
		manual("", "run `mugicrew history bound` when no session is live (doctor fix never runs it); see Logs if the loop's Bounding keeps failing"))
}

func historyBoundingRowOf(beadsDir, mugicrewDir string) result {
	rec, ok := doctorHistoryRecord(mugicrewDir)
	at := rec.At.Local().Format("2006-01-02 15:04")
	switch {
	case !ok:
		return quiet(stOK, historyBoundingRow, "no Bounding recorded yet")
	case rec.OK:
		return quiet(stOK, historyBoundingRow, "last Bounded "+at)
	}
	detail := fmt.Sprintf("failed %s at %s: %s", at, rec.Step, rec.Err)
	const pre = "the last Bounding succeeded"
	if rec.SetAside != "" {
		return problem(stFail, historyBoundingRow, detail+"; its rollback failed and the old live store is set aside at "+rec.SetAside, pre,
			manual("", "the live store may be missing: stop the bd server (`bd dolt stop`)",
				"move "+rec.SetAside+" back to the live store under "+filepath.Join(beadsDir, "dolt")+" (the directory named by dolt_database in "+filepath.Join(beadsDir, "metadata.json")+")",
				"start the server (`bd dolt start`) and run `bd migrate schema`, then `mugicrew history bound`"))
	}
	return problem(stWarn, historyBoundingRow, detail, pre,
		manual("", "run `mugicrew history bound`; the next success clears this (doctor fix never runs it)"))
}
