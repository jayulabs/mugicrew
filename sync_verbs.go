package main

import (
	"os"
	"time"

	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
)

// verbSyncTimeout bounds the sync before a filing verb: it never blocks the verb for
// longer, and a failure or a timeout proceeds (Spec mc-wuaek.10 D7, FR 21–22).
const verbSyncTimeout = 15 * time.Second

// launchSyncTimeout bounds the sync before a HITL launch, as the TUI's does: it never
// blocks the launch for longer, and a failure or a timeout proceeds.
const launchSyncTimeout = 10 * time.Second

// autoSync is graphsync.Auto on this graph; a var so tests replace it. A graph with no
// sync remote makes it a silent no-op.
var autoSync = func(trigger string, timeout time.Duration) {
	graphsync.Auto(os.Getenv("BEADS_DIR"), trigger, timeout)
}

// tuiSync is the TUI's sync runner (its timer and its HITL launches).
func tuiSync(trigger string, timeout time.Duration) { autoSync(trigger, timeout) }

// filesBead reports whether the verb argv names has a bd create in its effect, so a
// hand-filed bead takes the next free child id on the freshest graph. Enumerated from
// the code: every verb whose path reaches bd's Spawn*, Create* or Publish of new beads.
// Read-only verbs, closes, relabels and withdrawals file nothing and are absent.
func filesBead(args []string) bool {
	if len(args) == 0 {
		return false
	}
	sub := ""
	if len(args) > 1 {
		sub = args[1]
	}
	switch args[0] {
	case "signal": // new, offshoot; triage files the Chart, Spec or Initiative its session ends in
		return sub == "new" || sub == "offshoot" || sub == "triage"
	case "errand":
		return sub == "new"
	case "intake":
		return sub == "jira"
	case "latch":
		return sub == "jira" || sub == "mr"
	case "surgery":
		return sub == "new"
	case "pivot":
		return sub == "confirm" || sub == "escalate" || sub == "dismiss" || sub == "amend" || sub == "raise"
	case "reconcile", "rebase", "checkup":
		return !(args[0] == "checkup" && sub == "close")
	case "remnant": // remnant <id> drop|offshoot|respin: only a drop files nothing
		return len(args) < 3 || args[2] != "drop"
	case "approval":
		return sub == "rework"
	}
	return false
}

// syncBeforeVerb is the sync a filing verb runs first (trigger verb).
func syncBeforeVerb(args []string) {
	if filesBead(args) {
		autoSync(eventlog.SyncVerb, verbSyncTimeout)
	}
}
