package tui

import (
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/loop"
)

// syncedModel is a sized Model whose last load read a sync remote on or off.
func syncedModel(t *testing.T, remote bool) Model {
	t.Helper()
	m, _ := send(t, sized(t, 200, 30), loadedMsg{syncRemote: remote})
	return m
}

func syncEvent(msg string, at int64, raw map[string]any) eventlog.Event {
	return eventlog.Event{Msg: msg, Time: time.Unix(at, 0), Raw: raw}
}

func syncFailed(at int64, class, kind, beads string, collisions int, errText string) eventlog.Event {
	return syncEvent("sync.failed", at, map[string]any{"class": class, "kind": kind, "beads": beads, "collisions": collisions, "err": errText, "reached_merge": true})
}

// The tab bar shows one sync mark from the latest attempt, in each class's words; a clean
// sync clears it, and a graph with no sync remote shows none of it.
func TestSyncMarkPerClass(t *testing.T) {
	done := syncEvent("sync.done", 5, nil)
	for _, c := range []struct {
		name string
		ev   eventlog.Event
		want string
	}{
		{"edits", syncFailed(10, "conflict", "edit", "a,b", 0, ""), "sync held: 2 beads edited on two Devices · mugicrew sync --conflicts"},
		{"collision", syncFailed(10, "conflict", "collision", "a.1", 1, ""), "sync held: 1 id minted on two Devices"},
		{"both", syncFailed(10, "conflict", "collision", "a.1,b,c", 1, ""), "2 beads edited on two Devices and 1 id minted on two Devices"},
		{"skew", syncFailed(10, "skew", "", "", 0, "schema version mismatch: database is at v67, binary knows up to v66"), "sync held: bd older than the graph's schema (v66 vs v67) · upgrade bd"},
		{"repair", syncFailed(10, "repair", "", "", 0, "x"), "sync repair failed (see Logs)"},
		{"transient", syncFailed(10, "transient", "", "", 0, "x"), "sync failed (see Logs)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := foldBackup(t, syncedModel(t, true), done, c.ev)
			if h := header(m); !strings.Contains(h, c.want) {
				t.Errorf("header %q lacks %q", h, c.want)
			}
			clean := foldBackup(t, syncedModel(t, true), c.ev, syncEvent("sync.done", 20, nil))
			if h := header(clean); strings.Contains(h, "sync held") || strings.Contains(h, "sync failed") || strings.Contains(h, "sync repair") {
				t.Errorf("a later clean sync left %q", h)
			}
			if h := header(foldBackup(t, syncedModel(t, false), done, c.ev)); strings.Contains(h, "sync ") {
				t.Errorf("no sync remote, header %q", h)
			}
		})
	}
	if !inDigest(syncEvent("sync.done", 1, nil)) || !inDigest(syncEvent("sync.failed", 1, nil)) {
		t.Error("sync.* events must be in the digest")
	}
}

// The status line carries no standing sync notice: two Devices may run the loop (Spec
// mc-wuaek.21 FR42), on a graph with a sync remote or without.
func TestNoOneLoopNotice(t *testing.T) {
	m := sized(t, 160, 30)
	m, _ = send(t, m, loadedMsg{syncRemote: true})
	if got := m.statusText(); got != "" {
		t.Errorf("status %q", got)
	}
	m.status = "launched"
	if got := m.statusText(); got != "launched" {
		t.Errorf("status %q", got)
	}
}

// Run-now's inputs carry the hold's line, so the TUI's reason reads the loop's; HITL
// launches (launchWhy) never read it.
func TestRunNowReadsTheSyncHold(t *testing.T) {
	m := foldBackup(t, syncedModel(t, true), syncFailed(1, "conflict", "edit", "a", 0, ""))
	in := m.gateData().branchInputs(loop.Inputs{})
	if in.SyncHold != "sync hold: resolve with mugicrew sync --conflicts" {
		t.Errorf("inputs %+v", in)
	}
	v := loop.Verdict{Cause: loop.CauseSyncHold, Reason: in.SyncHold}
	if h := causeHint(bd.Bead{ID: "b"}, v); h != in.SyncHold {
		t.Errorf("hint %q", h)
	}
	clean := foldBackup(t, syncedModel(t, true), syncFailed(1, "conflict", "edit", "a", 0, ""), syncEvent("sync.done", 2, nil))
	if in := clean.gateData().branchInputs(loop.Inputs{}); in.SyncHold != "" {
		t.Errorf("clean: %+v", in)
	}
	off := foldBackup(t, syncedModel(t, false), syncFailed(1, "conflict", "edit", "a", 0, ""))
	if in := off.gateData().branchInputs(loop.Inputs{}); in.SyncHold != "" {
		t.Errorf("no sync remote: %+v", in)
	}
}

// A pre-merge transient after a conflict leaves the hold's wording on the bar.
func TestSyncMarkKeepsTheHoldAcrossAPreMergeTransient(t *testing.T) {
	offline := syncEvent("sync.failed", 20, map[string]any{"class": "transient", "err": "offline", "reached_merge": false})
	m := foldBackup(t, syncedModel(t, true), syncFailed(10, "conflict", "edit", "a,b", 0, ""), offline)
	if h := header(m); !strings.Contains(h, "sync held: 2 beads edited on two Devices") {
		t.Errorf("header %q", h)
	}
}
