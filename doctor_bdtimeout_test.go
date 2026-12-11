package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
)

// stubBD puts a bd on PATH running body and shortens the doctor deadline.
func stubBD(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bd"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	old := doctorBDDeadline
	doctorBDDeadline = 300 * time.Millisecond
	t.Cleanup(func() {
		doctorBDDeadline = old
		bd.SetDeadline(0)
		bd.DoltDeadline = 0
	})
	armDeadlines()
}

func wantTimeoutRow(t *testing.T, rows []result, name string) {
	t.Helper()
	for _, r := range rows {
		if r.name != name {
			continue
		}
		if r.status != stFail || !strings.Contains(r.detail, "bd did not answer in "+doctorBDDeadline.String()) ||
			len(r.fix.steps) != 1 || !strings.Contains(r.fix.steps[0], "see the bd sql-server row; run mugicrew doctor again after fixing it") {
			t.Errorf("row %s: %+v", name, r)
		}
		return
	}
	t.Errorf("no row %q in %+v", name, rows)
}

func TestDoctorBDTimeoutFailsEachBDRow(t *testing.T) {
	stubBD(t, "exec sleep 30")
	root := t.TempDir()
	start := time.Now()
	wantTimeoutRow(t, checkBeadGraph(root), "bead graph")
	store := checkBdStoreAndBackup(root)
	wantTimeoutRow(t, store, "bd store")
	wantTimeoutRow(t, store, backupRow)
	wantTimeoutRow(t, []result{bdSchemaRowOf(root)}, bdSchemaRow)
	wantTimeoutRow(t, pushWaiting(root), "push landings")
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestDoctorBDErrorBeforeDeadlineKeepsItsOwnRow(t *testing.T) {
	stubBD(t, "echo boom >&2; exit 1")
	rows := checkBeadGraph(t.TempDir())
	if len(rows) != 1 || rows[0].detail != "not initialized or not resolvable" {
		t.Errorf("rows %+v", rows)
	}
}

// A timeout out of the bd package (its reads bypass doctorBD) is the same FAIL row.
func TestDoctorBDPackageTimeoutFails(t *testing.T) {
	defer func(d time.Duration) { doctorBDDeadline = d }(doctorBDDeadline)
	old, oldSync := doctorUnstamped, bd.SyncRemote
	t.Cleanup(func() { doctorUnstamped, bd.SyncRemote = old, oldSync })
	bd.SyncRemote = func() bool { return true }
	doctorUnstamped = func() ([]bd.Bead, error) { return nil, fmt.Errorf("bd list: %w", bd.ErrTimeout) }
	wantTimeoutRow(t, checkDeviceStamps(t.TempDir()), "Device stamp backfill")
}

func TestDoctorBDTimeoutRowReportsFAIL(t *testing.T) {
	var sb strings.Builder
	rows := []result{bdTimeoutRow("bead graph")}
	sb.WriteString(styleFor(&sb).report(rows))
	if !strings.Contains(sb.String(), "bd did not answer in 15s") {
		t.Errorf("out %q", sb.String())
	}
}

// The bd actor read and the sync-remote read go under the same deadline and FAIL on it.
func TestDoctorBDTimeoutFailsActorAndSyncRows(t *testing.T) {
	stubBD(t, "exec sleep 30")
	// The root test floor fences bd, so the degraded actor read is stubbed with the
	// timeout the real read records (bd's own test covers that record).
	oldA, oldAE := doctorActor, doctorActorErr
	t.Cleanup(func() { doctorActor, doctorActorErr = oldA, oldAE })
	doctorActor = func() (string, bool) { return "alice", true }
	doctorActorErr = func() error { return fmt.Errorf("bd create: %w", bd.ErrTimeout) }
	wantTimeoutRow(t, checkBdActor(t.TempDir()), "bd actor")
	doctorActorErr = func() error { return fmt.Errorf("boom") }
	if rows := checkBdActor(t.TempDir()); len(rows) != 1 || rows[0].status != stSkip {
		t.Errorf("non-timeout degraded read: %+v", rows)
	}

	oldSync, oldErr := bd.SyncRemote, doctorSyncRemoteErr
	t.Cleanup(func() { bd.SyncRemote, doctorSyncRemoteErr = oldSync, oldErr })
	bd.SyncRemote = func() bool { return false }
	doctorSyncRemoteErr = func() error { return fmt.Errorf("dolt: %w", backup.ErrTimeout) }
	root := t.TempDir()
	wantTimeoutRow(t, checkDeviceStamps(root), "Device stamp backfill")
	wantTimeoutRow(t, checkSyncRows(root), syncRow)

	doctorSyncRemoteErr = func() error { return nil } // no remote, no error: still no rows
	if rows := checkSyncRows(root); rows != nil {
		t.Errorf("rows %+v", rows)
	}
}

// A probe error that is not a timeout warns on the sync row and skips the Device stamp
// backfill row with the same detail; a clean "no remote" shows neither.
func TestDoctorSyncRemoteProbeErrorRows(t *testing.T) {
	oldSync, oldErr, oldMis := bd.SyncRemote, doctorSyncRemoteErr, bdServerMismatch
	t.Cleanup(func() { bd.SyncRemote, doctorSyncRemoteErr, bdServerMismatch = oldSync, oldErr, oldMis })
	bdServerMismatch = false
	bd.SyncRemote = func() bool { return false }
	doctorSyncRemoteErr = func() error { return fmt.Errorf("no graph\nsecond line") }
	root := t.TempDir()
	const want = "cannot read the graph's remotes: no graph"

	rows := checkSyncRows(root)
	if len(rows) != 1 || rows[0].name != syncRow || rows[0].status != stWarn || rows[0].detail != want {
		t.Errorf("sync rows %+v", rows)
	}
	rows = checkDeviceStamps(root)
	if len(rows) != 1 || rows[0].name != "Device stamp backfill" || rows[0].status != stSkip || rows[0].detail != want {
		t.Errorf("stamp rows %+v", rows)
	}

	bdServerMismatch = true
	if rows := checkSyncRows(root); len(rows) != 1 || rows[0].status != stSkip || rows[0].detail == want {
		t.Errorf("mismatch must skip first: %+v", rows)
	}
	if rows := checkDeviceStamps(root); len(rows) != 1 || rows[0].status != stSkip || rows[0].detail == want {
		t.Errorf("mismatch must skip first for stamps: %+v", rows)
	}

	bdServerMismatch = false
	doctorSyncRemoteErr = func() error { return nil }
	if rows := checkSyncRows(root); len(rows) != 0 {
		t.Errorf("clean no-remote shows sync rows: %+v", rows)
	}
	if rows := checkDeviceStamps(root); len(rows) != 0 {
		t.Errorf("clean no-remote shows stamp rows: %+v", rows)
	}
}
