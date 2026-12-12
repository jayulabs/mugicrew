package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/eventlog"
)

// Every verb whose effect includes a bd create syncs first with trigger verb and a
// timeout; a verb that files nothing syncs nothing.
func TestFilingVerbsSyncFirst(t *testing.T) {
	var got []string
	var timeout time.Duration
	orig := autoSync
	t.Cleanup(func() { autoSync = orig })
	autoSync = func(tr string, d time.Duration) { got = append(got, tr); timeout = d }
	files := [][]string{
		{"signal", "new"}, {"signal", "offshoot"}, {"signal", "triage", "x"}, {"errand", "new"},
		{"intake", "jira", "K-1"}, {"latch", "jira", "K-1"}, {"latch", "mr", "r"}, {"surgery", "new"},
		{"pivot", "confirm"}, {"pivot", "escalate"}, {"pivot", "dismiss"}, {"pivot", "amend"}, {"pivot", "raise"},
		{"reconcile", "x"}, {"rebase", "x"}, {"checkup", "x"}, {"remnant", "x", "respin"}, {"remnant", "x", "offshoot"},
		{"approval", "rework", "x"},
	}
	for _, a := range files {
		got = nil
		syncBeforeVerb(a)
		if len(got) != 1 || got[0] != eventlog.SyncVerb || timeout <= 0 {
			t.Errorf("%v: syncs = %v (timeout %v)", a, got, timeout)
		}
	}
	for _, a := range [][]string{
		nil, {"sync"}, {"doctor"}, {"errand", "relabel"}, {"surgery", "end", "x"}, {"checkup", "close", "x"},
		{"remnant", "x", "drop"}, {"probe", "mr"}, {"withdraw", "x"}, {"triage", "member", "x"}, {"backup", "push"},
		{"integrate"}, {"loop"}, {"initiative", "cancel", "x"}, {"chart", "append"},
	} {
		got = nil
		syncBeforeVerb(a)
		if len(got) != 0 {
			t.Errorf("%v synced %v", a, got)
		}
	}
}

// TestFilingVerbsAreDispatched fails when filesBead names a verb main's dispatch does not
// carry (a rename or removal), so the two lists stay in step.
func TestFilingVerbsAreDispatched(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"signal", "errand", "intake", "latch", "surgery", "pivot", "reconcile", "rebase", "checkup", "remnant", "approval"} {
		args := []string{v, "new", "x"}
		if v == "remnant" {
			args = []string{v, "x", "respin"}
		}
		if v == "pivot" {
			args[1] = "confirm"
		}
		if v == "latch" {
			args[1] = "jira"
		}
		if v == "intake" {
			args[1] = "jira"
		}
		if v == "approval" {
			args[1] = "rework"
		}
		if v == "reconcile" || v == "rebase" || v == "checkup" {
			args = []string{v, "x"}
		}
		if !filesBead(args) {
			t.Errorf("filesBead(%v) = false, want true", args)
		}
		if !strings.Contains(string(src), `args[0] == "`+v+`"`) {
			t.Errorf("filesBead names %q but main.go's dispatch has no such verb", v)
		}
	}
}

// The session verb's real launch IO runs the HITL launch sync before the launch's
// refusals, as the TUI's does (Spec mc-wuaek.21 D4), so a launch that takes no claim
// and every resume see another Device's just-pushed claim or stamp.
func TestSessionLaunchIORunsLaunchSync(t *testing.T) {
	var got []string
	var timeout time.Duration
	orig := autoSync
	t.Cleanup(func() { autoSync = orig })
	autoSync = func(tr string, d time.Duration) { got = append(got, tr); timeout = d }
	io := sessionRealIO()
	if io.Sync == nil {
		t.Fatal("session launch IO has no Sync")
	}
	io.Sync()
	if len(got) != 1 || got[0] != eventlog.SyncLaunch || timeout <= 0 {
		t.Fatalf("sync = %v timeout %v, want one launch sync with a timeout", got, timeout)
	}
}
