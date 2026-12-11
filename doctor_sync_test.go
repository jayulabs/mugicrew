package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/peerliveness"
)

func syncStatus(class, kind string, beads []string, collisions int, errText string, at, lastDone time.Time) eventlog.SyncStatus {
	return eventlog.SyncStatus{At: at, LastDone: lastDone, Failed: class != "", Class: class, Kind: kind, Beads: beads, Collisions: collisions, Err: errText}
}

// The Sync row words each case of the latest sync attempt (ADR 0446 §8, ADR 0451 §6,
// ADR 0468 §2, §7), and the stale and OK forms read the last clean sync.
func TestSyncRowWordings(t *testing.T) {
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.Local)
	clean := now.Add(-5 * time.Minute)
	for _, c := range []struct {
		name string
		st   eventlog.SyncStatus
		want []string
		warn bool
	}{
		{"table", syncStatus("conflict", "table", []string{"config"}, 0, "", now, clean),
			[]string{"rows of config edited on this Device and another", "Dispatch is held", "install.md's resolve SQL"}, true},
		{"edit", syncStatus("conflict", "edit", []string{"mc-a", "mc-b"}, 0, "", now, clean),
			[]string{"sync hold since", "2 beads edited on this Device and another (mc-a, mc-b)", "Dispatch is held", "mugicrew sync --conflicts", "mugicrew sync --ours <ids> --theirs <ids>"}, true},
		{"collision", syncStatus("conflict", "collision", []string{"mc-x.5"}, 1, "", now, clean),
			[]string{"mc-x.5 names a different bead on this Device and another", "mugicrew sync --rename mc-x.5"}, true},
		{"skew older", syncStatus("skew", "", nil, 0, "schema version mismatch: database is at v67, binary knows up to v66", now, clean),
			[]string{"bd older than the graph's schema (v66 vs v67)", "upgrade bd", "Dispatch is held"}, true},
		{"skew newer", syncStatus("skew", "", nil, 0, "schema version mismatch: database is at v66, binary knows up to v67", now, clean),
			[]string{"bd newer than the graph's schema", "migrate on one Device"}, true},
		{"schema", syncStatus("conflict", "schema", nil, 0, "", now, clean),
			[]string{"schema", "differ", "re-cloning this Device"}, true},
		{"repair", syncStatus("repair", "", nil, 0, "recompute failed\nmore", now, clean),
			[]string{"merged but not repaired: recompute failed", "Retried on every sync"}, true},
		{"stale", syncStatus("transient", "", nil, 0, "offline", now, now.Add(-3*time.Hour)),
			[]string{"last clean sync 3 h ago (latest: offline)"}, true},
		{"stale without a failure", syncStatus("", "", nil, 0, "", now.Add(-2*time.Hour), now.Add(-2*time.Hour)),
			[]string{"last clean sync 2 h ago"}, true},
		{"ok", syncStatus("", "", nil, 0, "", clean, clean),
			[]string{"last clean sync " + clean.Local().Format("15:04")}, false},
		{"never", eventlog.SyncStatus{}, []string{"no clean sync is recorded"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := syncRowOf(c.st, now)
			if (r.status == stWarn) != c.warn || (!c.warn && r.status != stOK) {
				t.Errorf("status %s", r.status)
			}
			for _, w := range c.want {
				if !strings.Contains(r.detail, w) {
					t.Errorf("detail %q lacks %q", r.detail, w)
				}
			}
		})
	}
}

func stubSyncStatus(t *testing.T, st eventlog.SyncStatus) {
	t.Helper()
	old := eventlog.CurrentSyncStatus
	t.Cleanup(func() { eventlog.CurrentSyncStatus = old })
	eventlog.CurrentSyncStatus = func() eventlog.SyncStatus { return st }
}

// On a graph with a sync remote doctor carries the Sync, Devices and bd rows; on one
// without, none of them.
func TestDoctorSyncRowsOnlyWithASyncRemote(t *testing.T) {
	doctorWS(t)
	stubSyncStatus(t, syncStatus("conflict", "edit", []string{"mc-a"}, 0, "", time.Now(), time.Now()))
	out, _ := doctorRun(t)
	for _, w := range []string{"sync hold since", "Devices", "bd against the schema cursor"} {
		if strings.Contains(out, w) {
			t.Errorf("no sync remote, yet %q in %q", w, out)
		}
	}
	defer bd.PinSyncRemote(true)()
	oldL, oldP := readLiveness, readInProgress
	t.Cleanup(func() { readLiveness, readInProgress = oldL, oldP })
	readLiveness = func() (map[string]peerliveness.Record, error) { return nil, nil }
	readInProgress = func() ([]bd.Bead, error) { return nil, nil }
	out, _ = doctorRun(t)
	if strings.Contains(out, "one loop at a time") {
		t.Errorf("one-loop row still present in %q", out)
	}
	for _, w := range []string{"warn  sync", "1 bead edited on this Device and another (mc-a)", "ok  Devices", "ok  bd against the schema cursor"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

// The bd row runs a read-only bd command and the dry-run create probe, and words a match
// of either skew text; any other failure is no skew.
func TestBdSchemaCursorRow(t *testing.T) {
	doctorWS(t)
	defer bd.PinSyncRemote(true)()
	old := doctorBD
	t.Cleanup(func() { doctorBD = old })
	var ran [][]string
	fail := func(on string, out string, err error) {
		doctorBD = func(_ string, args ...string) (string, error) {
			ran = append(ran, args)
			if args[0] == on {
				return out, err
			}
			return "{}", nil
		}
	}
	mismatch := "schema version mismatch: database is at v67, binary knows up to v66 (1 migration ahead)"
	ee := &exec.ExitError{Stderr: []byte(mismatch)}
	for _, c := range []struct {
		on, out string
		err     error
		want    string
	}{
		{"list", "", ee, "bd older than the graph's schema (v66 vs v67)"},
		{"create", mismatch, errors.New("exit 1"), "bd create refused"},
		{"create", "", &exec.ExitError{Stderr: []byte("refusing to auto-apply migration to a remote-backed database")}, "bd older than the graph's schema"},
		{"list", "", errors.New("exit 1"), "bd list failed, not as a schema skew"},
	} {
		ran = nil
		fail(c.on, c.out, c.err)
		r := bdSchemaRowOf(".")
		if !strings.Contains(r.detail, c.want) {
			t.Errorf("%s: detail %q lacks %q", c.on, r.detail, c.want)
		}
	}
	if len(ran) == 0 {
		t.Fatal("no probe ran")
	}
	fail("none", "", nil)
	ran = nil
	if r := bdSchemaRowOf("."); r.status != stOK || len(ran) != 2 || ran[0][0] != "list" || ran[1][0] != "create" || !contains(ran[1], "--dry-run") {
		t.Errorf("row %+v, ran %v", r, ran)
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// Under a hold a later pre-merge transient is the latest attempt, but the Sync row still
// words the hold.
func TestSyncRowKeepsTheHoldWordingAcrossAPreMergeTransient(t *testing.T) {
	at := time.Now()
	st := eventlog.SyncStatusOf([]eventlog.Event{
		{Msg: "sync.failed", Time: at, Raw: map[string]any{"class": eventlog.SyncConflict, "kind": "edit", "beads": "mc-a", "reached_merge": true}},
		{Msg: "sync.failed", Time: at.Add(time.Minute), Raw: map[string]any{"class": eventlog.SyncTransient, "err": "offline", "reached_merge": false}},
	})
	if r := syncRowOf(st, at.Add(2*time.Minute)); !strings.Contains(r.detail, "Dispatch is held") {
		t.Errorf("detail = %q", r.detail)
	}
}

// The Devices row reads the other Devices' records and their in_progress claims: OK with a
// fresh record, OK with a stale record that holds no claims, WARN with a stale one that does.
func TestDevicesRow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	rec := func(dev string, age time.Duration) peerliveness.Record {
		return peerliveness.Record{Device: dev, WrittenAt: now.Add(-age)}
	}
	held := func(ids ...string) []bd.Bead {
		var out []bd.Bead
		for _, id := range ids {
			out = append(out, bd.Bead{ID: id, Status: "in_progress", Assignee: "alice@desk"})
		}
		return out
	}
	for _, c := range []struct {
		name  string
		recs  map[string]peerliveness.Record
		beads []bd.Bead
		want  []string
		warn  bool
	}{
		{"none", nil, nil, []string{"0 other Devices"}, false},
		{"fresh", map[string]peerliveness.Record{"desk": rec("desk", 3*time.Minute)}, held("mc-a"),
			[]string{"1 other Device", "desk: record 3m old"}, false},
		{"stale no claims", map[string]peerliveness.Record{"desk": rec("desk", 3*time.Hour)}, nil,
			[]string{"desk: record 3h old"}, false},
		{"stale with claims", map[string]peerliveness.Record{"desk": rec("desk", 3*time.Hour)}, held("mc-a", "mc-b"),
			[]string{"desk's liveness record is 3h old and it holds 2 claims (mc-a, mc-b)", "liveness unknown here until it syncs", "bd unclaim <id> --force"}, true},
		{"claims, no record", nil, held("mc-a"),
			[]string{"desk has no liveness record and holds 1 claim (mc-a)"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := devicesRowOf(c.recs, c.beads, "laptop", now)
			if (r.status == stWarn) != c.warn || (!c.warn && r.status != stOK) {
				t.Errorf("status %s", r.status)
			}
			for _, w := range c.want {
				if !strings.Contains(r.detail, w) {
					t.Errorf("detail %q lacks %q", r.detail, w)
				}
			}
		})
	}
}
