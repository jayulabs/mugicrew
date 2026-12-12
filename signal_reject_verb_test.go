package main

import (
	"bytes"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
)

func rejectWorld(t *testing.T, args []string, beads ...bd.Bead) (int, string, string, *bdtest.Fake) {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "")
	f := bdtest.New(t, beads...)
	var out, errb bytes.Buffer
	code := runSignalReject(args, &out, &errb)
	return code, out.String(), errb.String(), f
}

func TestSignalRejectClosesWithComposedReason(t *testing.T) {
	sig := bd.Bead{ID: "mc-s", Kind: contract.KindSignal, Status: "open"}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"mc-s"}, "rejected"},
		{[]string{"mc-s", "--reason", "rejected: dup"}, "rejected: dup"},
		{[]string{"--reason", "dup", "mc-s"}, "rejected: dup"},
		{[]string{"mc-s", "--reason", "dup"}, "rejected: dup"},
	} {
		code, out, errb, f := rejectWorld(t, c.args, sig)
		b := f.Bead("mc-s")
		if code != 0 || out != "rejected mc-s\n" || errb != "" || b.Status != "closed" || b.CloseReason != c.want {
			t.Errorf("%v: code %d out %q err %q bead %s %q, want close %q", c.args, code, out, errb, b.Status, b.CloseReason, c.want)
		}
	}
}

func TestSignalRejectRefusals(t *testing.T) {
	for name, b := range map[string]bd.Bead{
		"claimed":     {ID: "mc-s", Kind: contract.KindSignal, Status: "open", Assignee: "someone"},
		"in progress": {ID: "mc-s", Kind: contract.KindSignal, Status: "in_progress"},
		"non-signal":  {ID: "mc-s", Kind: contract.KindBuild, Status: "open"},
		"closed":      {ID: "mc-s", Kind: contract.KindSignal, Status: "closed"},
	} {
		code, out, errb, f := rejectWorld(t, []string{"mc-s"}, b)
		if code != 1 || out != "" || errb != "mc-s not rejected: not an open, unclaimed Signal\n" || len(f.ClosedByRun()) != 0 {
			t.Errorf("%s: code %d out %q err %q closed %d", name, code, out, errb, len(f.ClosedByRun()))
		}
	}
}

func TestSignalRejectUsageAndCrewmate(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"-x"}, {"a", "b"}} {
		code, _, errb, _ := rejectWorld(t, args)
		if code != 1 || !strings.Contains(errb, "usage: mugicrew signal reject") {
			t.Errorf("%v: code %d err %q", args, code, errb)
		}
	}
	t.Setenv(eventlog.EffortEnv, "mc-x")
	var out, errb bytes.Buffer
	f := bdtest.New(t, bd.Bead{ID: "mc-s", Kind: contract.KindSignal, Status: "open"})
	if code := runSignalReject([]string{"mc-s"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "a crewmate cannot reject Signals") || strings.Contains(errb.String(), "usage") || len(f.ClosedByRun()) != 0 {
		t.Errorf("crewmate: code %d err %q", code, errb.String())
	}
}
