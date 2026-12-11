package eventlog

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

func syncEv(msg string, at int64, raw map[string]any) Event {
	if raw == nil {
		raw = map[string]any{}
	}
	return Event{Msg: msg, Time: time.Unix(at, 0), Raw: raw}
}

func failedEv(at int64, class, kind, beads, errText string, collisions int) Event {
	return syncEv("sync.failed", at, map[string]any{"class": class, "kind": kind, "beads": beads, "err": errText, "collisions": collisions, "reached_merge": true})
}

// preMergeEv is a sync.failed of an attempt that failed before the merge returned.
func preMergeEv(at int64, errText string) Event {
	return syncEv("sync.failed", at, map[string]any{"class": SyncTransient, "err": errText, "reached_merge": false})
}

// The latest sync.* event is the whole state: only failed conflict and skew hold, and a
// later sync.done lifts the hold from any trigger.
func TestSyncHoldIsAPureFunctionOfTheLatestEvent(t *testing.T) {
	done, conflict := syncEv("sync.done", 10, nil), failedEv(20, SyncConflict, "edit", "a,b", "x", 0)
	for _, c := range []struct {
		name string
		evs  []Event
		held bool
	}{
		{"no events", nil, false},
		{"conflict", []Event{done, conflict}, true},
		{"skew", []Event{done, failedEv(20, SyncSkew, "", "", "schema version mismatch", 0)}, true},
		{"repair holds nothing", []Event{done, failedEv(20, SyncRepair, "", "", "x", 0)}, false},
		{"transient holds nothing", []Event{done, failedEv(20, SyncTransient, "", "", "x", 0)}, false},
		{"a clean sync lifts it", []Event{conflict, syncEv("sync.done", 30, nil)}, false},
		{"a transient failure after a conflict lifts it", []Event{conflict, failedEv(30, SyncTransient, "", "", "offline", 0)}, false},
		{"a pre-merge transient leaves a conflict held", []Event{conflict, preMergeEv(30, "offline")}, true},
		{"a sync.failed lacking reached_merge leaves the hold", []Event{conflict, syncEv("sync.failed", 30, map[string]any{"class": SyncTransient, "err": "offline"})}, true},
		{"a clean sync lifts a hold a pre-merge transient left", []Event{conflict, preMergeEv(30, "offline"), syncEv("sync.done", 40, nil)}, false},
		{"a post-merge transient after a pre-merge one lifts it", []Event{conflict, preMergeEv(30, "offline"), failedEv(40, SyncTransient, "", "", "push", 0)}, false},
		{"a pre-merge transient holds nothing by itself", []Event{done, preMergeEv(30, "offline")}, false},
		{"other events are ignored", []Event{conflict, syncEv("session.ended", 40, nil)}, true},
	} {
		if got := SyncStatusOf(c.evs).Held(); got != c.held {
			t.Errorf("%s: held = %v, want %v", c.name, got, c.held)
		}
	}
	if st := SyncStatusOf([]Event{done, conflict}); !st.LastDone.Equal(time.Unix(10, 0)) || len(st.Beads) != 2 {
		t.Errorf("status = %+v", st)
	}
}

func TestSyncMarkWordsEachClass(t *testing.T) {
	for _, c := range []struct {
		ev   Event
		want string
	}{
		{failedEv(1, SyncConflict, "edit", "a,b", "", 0), "sync held: 2 beads edited on two Devices · mugicrew sync --conflicts"},
		{failedEv(1, SyncConflict, "edit", "a", "", 0), "sync held: 1 bead edited on two Devices · mugicrew sync --conflicts"},
		{failedEv(1, SyncConflict, "collision", "a.1", "", 1), "sync held: 1 id minted on two Devices · mugicrew sync --conflicts"},
		{failedEv(1, SyncConflict, "collision", "a.1,b,c", "", 1), "sync held: 2 beads edited on two Devices and 1 id minted on two Devices · mugicrew sync --conflicts"},
		{failedEv(1, SyncConflict, "table", "config", "", 0), "sync held: rows of config edited on two Devices · mugicrew sync --conflicts"},
		{failedEv(1, SyncSkew, "", "", "schema version mismatch: database is at v67, binary knows up to v66 (1 migration ahead)", 0), "sync held: bd older than the graph's schema (v66 vs v67) · upgrade bd"},
		{failedEv(1, SyncSkew, "", "", "schema version mismatch: database is at v66, binary knows up to v67", 0), "sync held: bd newer than the graph's schema (v67 vs v66) · migrate on one Device (install.md)"},
		{failedEv(1, SyncSkew, "", "", "refusing to auto-apply a migration to a remote-backed database", 0), "sync held: bd older than the graph's schema · upgrade bd"},
		{failedEv(1, SyncRepair, "", "", "x", 0), "sync repair failed (see Logs)"},
		{failedEv(1, SyncTransient, "", "", "x", 0), "sync failed (see Logs)"},
		{syncEv("sync.done", 1, nil), ""},
	} {
		if got := SyncStatusOf([]Event{c.ev}).Mark(); got != c.want {
			t.Errorf("mark = %q, want %q", got, c.want)
		}
	}
	if got := SyncStatusOf(nil).Mark(); got != "" {
		t.Errorf("no sync: mark %q", got)
	}
}

func TestSyncHoldReason(t *testing.T) {
	if got := SyncStatusOf([]Event{failedEv(1, SyncConflict, "edit", "a", "", 0)}).HoldReason(); got != "sync hold: resolve with mugicrew sync --conflicts" {
		t.Errorf("conflict reason %q", got)
	}
	got := SyncStatusOf([]Event{failedEv(1, SyncSkew, "", "", "schema version mismatch: database is at v67, binary knows up to v66", 0)}).HoldReason()
	if !strings.HasPrefix(got, "sync hold: bd older than the graph's schema") || !strings.HasSuffix(got, "upgrade bd") {
		t.Errorf("skew reason %q", got)
	}
	if got := SyncStatusOf([]Event{failedEv(1, SyncTransient, "", "", "", 0)}).HoldReason(); got != "" {
		t.Errorf("transient reason %q", got)
	}
}

// A real log round-trips: what RecordSyncConflict writes is what ReadSyncStatus reads back.
func TestReadSyncStatusRoundTrip(t *testing.T) {
	path := t.TempDir() + "/events.jsonl"
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(New(path, nil).Logger("test"))
	RecordSyncDone(SyncCLI, 1, 1, time.Second)
	RecordSyncConflict(SyncTimer, "collision", []string{"a.1", "b"}, 1, 2, 3, errors.New("boom"))
	st, err := ReadSyncStatus(path)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Held() || st.Kind != "collision" || st.Collisions != 1 || !slices.Equal(st.Beads, []string{"a.1", "b"}) || st.Err != "boom" || st.LastDone.IsZero() {
		t.Errorf("status = %+v", st)
	}
	if st, err := ReadSyncStatus(path + ".none"); err != nil || st.Held() {
		t.Errorf("missing log: %+v, %v", st, err)
	}
}

// Under a hold a pre-merge transient is the latest attempt, but the hold's wording is the
// attempt that reached the merge.
func TestSyncStatusKeepsTheLatestAttemptAndTheHoldApart(t *testing.T) {
	st := SyncStatusOf([]Event{syncEv("sync.done", 10, nil), failedEv(20, SyncConflict, "edit", "a,b", "x", 0), preMergeEv(30, "offline")})
	if !st.Held() || st.Class != SyncTransient || st.Err != "offline" || !st.At.Equal(time.Unix(30, 0)) {
		t.Errorf("latest attempt = %+v", st)
	}
	if got, want := st.Mark(), "sync held: 2 beads edited on two Devices · mugicrew sync --conflicts"; got != want {
		t.Errorf("mark = %q, want %q", got, want)
	}
	if got := st.HoldReason(); got != SyncHoldConflictLine {
		t.Errorf("hold reason = %q", got)
	}
	if h := st.Hold(); h.Class != SyncConflict || !h.At.Equal(time.Unix(20, 0)) || !h.LastDone.Equal(time.Unix(10, 0)) {
		t.Errorf("hold = %+v", h)
	}
	if got := SyncStatusOf([]Event{preMergeEv(5, "offline")}).Mark(); got != "sync failed (see Logs)" {
		t.Errorf("unheld mark = %q", got)
	}
}
