package main

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bdserver"
)

func TestDoctorBdSQLServerSafeArgv(t *testing.T) {
	spawned := bdserver.Verdict{Grade: bdserver.Warn, Holder: 7, BdSpawned: true, Ports: []int{4000}, Dial: 4000, FilePID: "9", FilePort: "4000"}
	failing := spawned
	failing.Grade = bdserver.Fail
	handRun := spawned
	handRun.BdSpawned = false
	multi := spawned
	multi.Ports = []int{4000, 4001}
	want := []string{"/bin/mugicrew", "bdserver", "repoint", "--pid", "7", "--port", "4000"}
	cases := []struct {
		name string
		os   string
		v    bdserver.Verdict
		safe []string
	}{
		{"warn", "linux", spawned, want},
		{"FAIL", "linux", failing, want},
		{"not bd-spawned", "linux", handRun, nil},
		{"several ports", "linux", multi, nil},
		{"darwin", "darwin", spawned, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantSafe := c.safe
			if !bdserver.RewriteSupported {
				wantSafe = nil // Verdict.Safe() is false where the rewrite is Manual
			}
			root := doctorWS(t)
			serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
			doctorHolderProbe = func(string) bdserver.Verdict { return c.v }
			doctorOS = c.os
			r := bdServerRow(t)
			if !reflect.DeepEqual(r.fix.safe, wantSafe) {
				t.Errorf("safe = %v, want %v", r.fix.safe, wantSafe)
			}
			if len(r.fix.steps) == 0 || !strings.Contains(strings.Join(r.fix.steps, "\n"), "bd dolt start") {
				t.Errorf("manual steps missing: %v", r.fix.steps)
			}
		})
	}
}

func TestRunBdServerRepoint(t *testing.T) {
	root := doctorWS(t)
	beads := filepath.Join(root, ".beads")
	serverMeta(t, beads, serverJSON)
	doctorHolderProbe = func(string) bdserver.Verdict {
		return bdserver.Verdict{Holder: 7, BdSpawned: true, Ports: []int{4000}}
	}
	var b bytes.Buffer
	if bdserver.RewriteSupported {
		if err := runBdServerRepoint([]string{"repoint", "--pid", "7", "--port", "4000"}, &b); err != nil || !strings.Contains(b.String(), "pid 7 on port 4000") {
			t.Fatalf("err = %v, out = %q", err, b.String())
		}
	} else if err := runBdServerRepoint([]string{"repoint", "--pid", "7", "--port", "4000"}, &b); err == nil {
		t.Error("a valid repoint succeeded where the rewrite is Manual")
	}
	if err := runBdServerRepoint([]string{"repoint", "--pid", "8", "--port", "4000"}, &b); err == nil {
		t.Error("a stale pid was accepted")
	}
	for _, bad := range [][]string{nil, {"x"}, {"repoint"}, {"repoint", "--pid", "7"}} {
		if err := runBdServerRepoint(bad, &b); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
