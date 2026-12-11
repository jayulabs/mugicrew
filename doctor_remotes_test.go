package main

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/location"
)

func remotesOwnerStubs(t *testing.T, hasBackup, hasSync bool, v location.Verdict) {
	t.Helper()
	oldBD, oldRemote, oldSync, oldCheck := doctorBD, doctorBackupRemote, doctorSyncRemoteURL, doctorLocationCheck
	t.Cleanup(func() {
		doctorBD, doctorBackupRemote, doctorSyncRemoteURL, doctorLocationCheck = oldBD, oldRemote, oldSync, oldCheck
	})
	doctorBD = func(string, ...string) (string, error) { return `{"path":"/ws/.beads"}`, nil }
	doctorBackupRemote = func(string) (string, bool, error) { return "file:///b", hasBackup, nil }
	doctorSyncRemoteURL = func(string) (string, bool, error) { return "file:///s", hasSync, nil }
	doctorLocationCheck = func(string) (location.Verdict, error) { return v, nil }
}

func TestRemotesOwnerRow(t *testing.T) {
	cur := location.Verdict{CurrentPath: "/ws/db", CurrentDevice: "laptop"}
	with := func(k location.Kind, p, d string) location.Verdict {
		v := cur
		v.Kind, v.RecordedPath, v.RecordedDevice = k, p, d
		return v
	}
	for _, c := range []struct {
		name         string
		backup, sync bool
		v            location.Verdict
		st           status
		want         []string
	}{
		{"no remotes", false, false, with(location.Unowned, "", ""), stSkip, []string{"no backup or sync remote"}},
		{"owned", true, false, with(location.Owned, "/ws/db", "laptop"), stOK, []string{"owned: /ws/db"}},
		{"unowned", true, true, with(location.Unowned, "", ""), stWarn, []string{"no location record"}},
		{"moved", false, true, with(location.Moved, "/old/db", "laptop"), stWarn, []string{"moved from /old/db", "recorded: /old/db", "current /ws/db"}},
		{"foreign", true, false, with(location.Foreign, "/ws/db", "desktop"), stWarn, []string{"owned by Device desktop", "Device laptop"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			remotesOwnerStubs(t, c.backup, c.sync, c.v)
			rows := checkRemotesOwner(t.TempDir())
			if len(rows) != 1 || rows[0].name != remotesOwnerRow || rows[0].status != c.st {
				t.Fatalf("rows %+v", rows)
			}
			for _, w := range c.want {
				if !strings.Contains(rows[0].detail, w) {
					t.Errorf("detail %q lacks %q", rows[0].detail, w)
				}
			}
			if c.st == stWarn {
				if rows[0].fix.safe != nil || len(rows[0].fix.steps) != 1 ||
					!strings.Contains(rows[0].fix.steps[0], "run `mugicrew remotes own` in this Workspace if this graph should push to its remotes; leave a scratch copy as it is") {
					t.Errorf("fix %+v", rows[0].fix)
				}
			}
		})
	}
}

func TestRemotesOwnerRowSkips(t *testing.T) {
	remotesOwnerStubs(t, true, true, location.Verdict{})
	if r := checkRemotesOwner(""); r[0].status != stSkip {
		t.Errorf("no repo: %+v", r)
	}
	doctorBD = func(string, ...string) (string, error) { return "", errors.New("boom") }
	if r := checkRemotesOwner(t.TempDir()); r[0].status != stSkip || !strings.Contains(r[0].detail, "not resolvable") {
		t.Errorf("unresolvable: %+v", r)
	}
	remotesOwnerStubs(t, true, true, location.Verdict{})
	doctorLocationCheck = func(string) (location.Verdict, error) { return location.Verdict{}, errors.New("no db") }
	if r := checkRemotesOwner(t.TempDir()); r[0].status != stWarn || !strings.Contains(r[0].detail, "location unreadable") {
		t.Errorf("location error: %+v", r)
	}
}

func TestRemotesOwnerRowBDTimeout(t *testing.T) {
	remotesOwnerStubs(t, true, true, location.Verdict{})
	doctorBD = func(string, ...string) (string, error) { return "", errBDTimeout }
	wantTimeoutRow(t, checkRemotesOwner(t.TempDir()), remotesOwnerRow)
	remotesOwnerStubs(t, true, true, location.Verdict{})
	doctorSyncRemoteURL = func(string) (string, bool, error) { return "", false, bd.ErrTimeout }
	wantTimeoutRow(t, checkRemotesOwner(t.TempDir()), remotesOwnerRow)
}

// doctor --fix never owns a graph: the row's fix is manual, so no safe fix runs.
func TestRemotesOwnerRowHasNoSafeFix(t *testing.T) {
	remotesOwnerStubs(t, true, true, location.Verdict{Kind: location.Unowned})
	if r := checkRemotesOwner(t.TempDir()); safeCount(r) != 0 {
		t.Errorf("safe fixes: %+v", r)
	}
}
