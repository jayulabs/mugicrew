package main

import (
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
	"jayulabs.org/mugicrew/peerliveness"
)

const (
	syncRow       = "sync"
	devicesRow    = "Devices"
	bdSchemaRow   = "bd against the schema cursor"
	syncStaleOver = time.Hour
)

// checkSyncRows is the sync rows of Spec mc-wuaek.10 D12 that read this Device's sync
// state: the Sync row off the latest sync.* event, the Devices row and the bd
// against the schema cursor. All three are present only on a graph with a sync remote.
func checkSyncRows(root string) []result {
	if root != "" && bdServerMismatch {
		return bdMismatchSkip(syncRow)
	}
	if root == "" {
		return nil
	}
	remote, probeErr := syncRemoteProbe()
	if probeErr != nil {
		return syncProbeErrRows(syncRow, probeErr, unreadableWarn)
	}
	if !remote {
		return nil
	}
	return []result{
		syncRowOf(eventlog.CurrentSyncStatus(), doctorNow()),
		devicesRowOfGraph(),
		bdSchemaRowOf(root),
	}
}

// Seams the Devices row reads through; a test replaces them.
var (
	readLiveness   = func() (map[string]peerliveness.Record, error) { return peerliveness.Read() }
	readInProgress = func() ([]bd.Bead, error) { return bd.InProgress() }
)

// devicesRowOfGraph reads every Device's Liveness record and the in_progress beads, and
// words the row; a read that fails skips it, saying so.
func devicesRowOfGraph() result {
	recs, err := readLiveness()
	if err != nil {
		return quiet(stSkip, devicesRow, "the liveness records are unreadable: "+firstLine(err.Error()))
	}
	beads, err := readInProgress()
	if err != nil {
		return quiet(stSkip, devicesRow, "in_progress beads are unreadable: "+firstLine(err.Error()))
	}
	return devicesRowOf(recs, beads, bd.DeviceName(), doctorNow())
}

// devicesRowOf words the Devices row (Spec mc-wuaek.21 D10): the other Devices' record
// ages, warning when a record is not fresh (the reader's 15 min) while its Device holds
// in_progress claims here. A stale record with no claims stays OK: a sleeping laptop is normal.
func devicesRowOf(recs map[string]peerliveness.Record, beads []bd.Bead, self string, now time.Time) result {
	claims := map[string][]string{}
	for _, b := range beads {
		if b.Status != "in_progress" {
			continue
		}
		if _, dev, ok := strings.Cut(b.Assignee, "@"); ok && dev != "" && dev != self {
			claims[dev] = append(claims[dev], b.ID)
		}
	}
	devs := map[string]bool{}
	for d := range recs {
		if d != self {
			devs[d] = true
		}
	}
	for d := range claims {
		devs[d] = true
	}
	names := make([]string, 0, len(devs))
	for d := range devs {
		names = append(names, d)
	}
	sort.Strings(names)
	var warns, oks []string
	for _, d := range names {
		rec, has := recs[d]
		ids := claims[d]
		sort.Strings(ids)
		plural := "s"
		if len(ids) == 1 {
			plural = ""
		}
		held := fmt.Sprintf("%d claim%s (%s)", len(ids), plural, strings.Join(ids, ", "))
		switch {
		case !has && len(ids) > 0:
			warns = append(warns, d+" has no liveness record and holds "+held+"; they read liveness unknown here until it syncs. If "+d+" is gone for good, release them by hand: bd unclaim <id> --force.")
		case has && now.Sub(rec.WrittenAt) > peerliveness.FreshFor && len(ids) > 0:
			warns = append(warns, d+"'s liveness record is "+peerliveness.Age(now.Sub(rec.WrittenAt))+" old and it holds "+held+"; they read liveness unknown here until it syncs. If "+d+" is gone for good, release them by hand: bd unclaim <id> --force.")
		case has:
			oks = append(oks, d+": record "+peerliveness.Age(max(now.Sub(rec.WrittenAt), 0))+" old")
		}
	}
	if len(warns) > 0 {
		return problem(stWarn, devicesRow, strings.Join(warns, " "),
			"no other Device holds claims behind a stale liveness record",
			manual("", "wait for that Device to sync, or release its claims by hand with `bd unclaim <id> --force` if it is gone for good"))
	}
	n := len(oks)
	word := "Devices"
	if n == 1 {
		word = "Device"
	}
	detail := fmt.Sprintf("%d other %s", n, word)
	if n > 0 {
		detail += "; " + strings.Join(oks, "; ")
	}
	return quiet(stOK, devicesRow, detail)
}

// syncRowOf words the latest sync attempt (ADR 0446 §8, ADR 0451 §6, ADR 0468 §2, §7).
func syncRowOf(s eventlog.SyncStatus, now time.Time) result {
	const list = "List: mugicrew sync --conflicts."
	if s.Held() {
		s = s.Hold() // a pre-merge failure since leaves the hold as the merge left it
	}
	since := "sync hold since " + s.At.Local().Format("15:04") + ": "
	hold := func(detail, pre string, f fix) result { return problem(stWarn, syncRow, detail, pre, f) }
	noHold := "the latest sync did not conflict or skew"
	ids := strings.Join(s.Beads, ", ")
	switch {
	case s.Failed && s.Class == eventlog.SyncSkew:
		return hold(since+eventlog.SkewWording(s.Err)+". Dispatch is held. Upgrade bd, or migrate on one Device only (install.md's one-migrator order); the next sync lifts the hold.",
			noHold, manual("", "upgrade bd on this Device, or run `bd migrate schema --force` on the one Device that runs the loop, then run `mugicrew sync`"))
	case s.Failed && s.Class == eventlog.SyncConflict && s.Kind == graphsync.KindSchema:
		return hold(since+"this Device's schema and another's differ and cannot merge. Dispatch is held. "+list+" Recover by re-cloning this Device (install.md, after recovering unpushed beads by hand).",
			noHold, manual("", "re-clone this Device's graph from the sync remote by install.md's clone steps; --ours/--theirs cannot resolve a schema fork"))
	case s.Failed && s.Class == eventlog.SyncConflict && s.Kind == graphsync.KindCollision && s.Collisions >= len(s.Beads):
		id := "<id>"
		if len(s.Beads) > 0 {
			id = s.Beads[0]
		}
		what := id + " names a different bead on this Device and another"
		if len(s.Beads) > 1 {
			what = fmt.Sprintf("%d ids (%s) name different beads on this Device and another", len(s.Beads), ids)
		}
		return hold(since+what+". Dispatch is held. "+list+" Rename this Device's: mugicrew sync --rename "+id+".",
			noHold, manual("", "run `mugicrew sync --rename "+id+"`"))
	case s.Failed && s.Class == eventlog.SyncConflict && s.Kind == graphsync.KindTable:
		return hold(since+"rows of "+ids+" edited on this Device and another. Dispatch is held. "+list+" --ours/--theirs cannot pick them: resolve them by hand with install.md's resolve SQL for that table.",
			noHold, manual("", "run `mugicrew sync --conflicts`, then resolve the table's rows by install.md's resolve SQL"))
	case s.Failed && s.Class == eventlog.SyncConflict:
		what := fmt.Sprintf("%d beads edited on this Device and another (%s)", len(s.Beads), ids)
		if len(s.Beads) == 1 {
			what = fmt.Sprintf("1 bead edited on this Device and another (%s)", ids)
		}
		if s.Collisions > 0 {
			what += fmt.Sprintf(", %d of them an id minted on both (rename with mugicrew sync --rename <id>)", s.Collisions)
		}
		return hold(since+what+". Dispatch is held. "+list+" Resolve: mugicrew sync --ours <ids> --theirs <ids>.",
			noHold, manual("", "run `mugicrew sync --conflicts`, then `mugicrew sync --ours <ids> --theirs <ids>`"))
	case s.Failed && s.Class == eventlog.SyncRepair:
		return problem(stWarn, syncRow, "merged but not repaired: "+firstLine(s.Err)+". Retried on every sync.",
			"the latest sync merged and repaired", manual("", "run `mugicrew sync`, and see Logs if it repeats"))
	case s.At.IsZero() || s.LastDone.IsZero():
		return problem(stWarn, syncRow, "no clean sync is recorded on this Device",
			"a clean sync ran within the last hour", manual("", "run `mugicrew sync`"))
	case now.Sub(s.LastDone) > syncStaleOver:
		detail := "last clean sync " + ago(now.Sub(s.LastDone))
		if s.Failed {
			detail += " (latest: " + firstLine(s.Err) + ")"
		}
		return problem(stWarn, syncRow, detail, "a clean sync ran within the last hour", manual("", "run `mugicrew sync`; see Logs for why the timer's syncs fail"))
	}
	return quiet(stOK, syncRow, "last clean sync "+s.LastDone.Local().Format("15:04"))
}

func ago(d time.Duration) string {
	if d >= 2*time.Hour {
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d min ago", int(d.Minutes()))
}

// bdSchemaProbes are the read-only bd command and the existing actor probe (bd create
// --dry-run) that bdSchemaRowOf runs; a bd skewed against the database's schema refuses
// both with one of the two refusal texts (ADR 0468 §1). The dry-run create writes nothing.
var bdSchemaProbes = [][]string{
	{"list", "-n", "1", "--json"},
	{"create", "--dry-run", "--json", "--title", "actor probe", "--type", "chore"},
}

// bdSchemaRowOf runs the probes and words a match of either skew text, older or newer side
// with the fix (ADR 0468 §7). Any other failure is not a skew: the row skips, saying so.
func bdSchemaRowOf(root string) result {
	var other string
	for _, args := range bdSchemaProbes {
		out, err := doctorBD(root, args...)
		if err == nil {
			continue
		}
		if isBDTimeout(err) {
			return bdTimeoutRow(bdSchemaRow)
		}
		text := out + " " + err.Error()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			text += " " + string(ee.Stderr)
		}
		if eventlog.IsSkewText(text) {
			return problem(stWarn, bdSchemaRow, "bd "+args[0]+" refused: "+eventlog.SkewWording(text),
				"this Device's bd matches the graph's schema cursor",
				manual("", "upgrade bd on this Device; only the Device that runs the loop migrates (`bd migrate schema --force`), then `mugicrew sync`"))
		}
		if other == "" {
			other = "bd " + args[0] + " failed, not as a schema skew: " + firstLine(err.Error())
		}
	}
	if other != "" {
		return quiet(stSkip, bdSchemaRow, other)
	}
	return quiet(stOK, bdSchemaRow, "bd reads and dry-run writes this graph")
}
