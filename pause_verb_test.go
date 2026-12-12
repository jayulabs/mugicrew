package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
)

const pm = "paused:" + bd.PausedManual

// pauseWorld seeds a graph and runs a pause verb against it, returning the exit code, both
// streams and the fake the end state is read back through.
func pauseWorld(t *testing.T, verb string, args []string, beads ...bd.Bead) (int, string, string, *bdtest.Fake) {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "") // a test run from inside a crew session is no crewmate's
	f := bdtest.New(t, beads...)
	var out, errb bytes.Buffer
	run := runPause
	if verb == "unpause" {
		run = runUnpause
	}
	code := run(args, &out, &errb)
	return code, out.String(), errb.String(), f
}

func TestPauseVerbWritesWhatPDoes(t *testing.T) {
	for _, c := range []struct {
		name  string
		verb  string
		bead  bd.Bead
		extra []bd.Bead
		out   string
		want  []string // the bead's labels afterwards
	}{
		{"pause leaf", "pause", bd.Bead{ID: "mc-a"}, nil, "paused mc-a\n", []string{pm}},
		{"pause keeps foreign", "pause", bd.Bead{ID: "mc-a", Labels: []string{"paused:foreign-hold"}}, nil,
			"paused mc-a — foreign-hold stays until the loop lifts it\n", []string{"paused:foreign-hold", pm}},
		{"pause container", "pause", bd.Bead{ID: "mc-a", Container: true}, nil, "paused mc-a — its open members are out of dispatch too\n", []string{pm}},
		{"pause initiative", "pause", bd.Bead{ID: "mc-a", Container: true, Kind: contract.KindInitiative}, nil,
			"paused mc-a — its open member chains are out of dispatch too\n", []string{pm}},
		{"unpause keeps foreign", "unpause", bd.Bead{ID: "mc-a", Labels: []string{pm, "paused:foreign-hold"}}, nil, "unpaused mc-a\n", []string{"paused:foreign-hold"}},
		{"unpause container", "unpause", bd.Bead{ID: "mc-a", Container: true, Labels: []string{pm}}, nil, "unpaused mc-a — its members resume\n", nil},
		{"unpause inherited", "unpause", bd.Bead{ID: "mc-a", Parent: "mc-p", Labels: []string{pm}}, []bd.Bead{{ID: "mc-p", Container: true, Labels: []string{pm}}},
			"unpaused mc-a — still paused via mc-p\n", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs, f := pauseWorld(t, c.verb, []string{"mc-a"}, append([]bd.Bead{c.bead}, c.extra...)...)
			got := f.Bead("mc-a").Labels
			slices.Sort(got)
			slices.Sort(c.want)
			if code != 0 || out != c.out || errs != "" || !slices.Equal(got, c.want) {
				t.Errorf("%d %q %q labels %v", code, out, errs, got)
			}
		})
	}
}

func TestPauseVerbIdempotentWritesNothing(t *testing.T) {
	for _, c := range []struct {
		verb string
		bead bd.Bead
		out  string
	}{
		{"pause", bd.Bead{ID: "mc-a", Labels: []string{pm}}, "mc-a is already paused:manual — nothing written\n"},
		{"unpause", bd.Bead{ID: "mc-a", Labels: []string{"paused:foreign-hold"}}, "mc-a is not paused:manual — already unpaused, nothing written\n"},
	} {
		code, out, errs, f := pauseWorld(t, c.verb, []string{"mc-a"}, c.bead)
		for _, call := range f.Calls() {
			if strings.Contains(call, "Label") {
				t.Errorf("%s wrote %q", c.verb, call)
			}
		}
		if code != 0 || out != c.out || errs != "" {
			t.Errorf("%s: %d %q %q", c.verb, code, out, errs)
		}
	}
}

func TestPauseVerbRefusals(t *testing.T) {
	code, out, errs, f := pauseWorld(t, "pause", []string{"mc-a"}, bd.Bead{ID: "mc-a", Status: "closed"})
	if code != 1 || out != "" || errs != "mc-a: closed beads are never dispatched\n" || slices.Contains(f.Bead("mc-a").Labels, pm) {
		t.Errorf("closed: %d %q %q", code, out, errs)
	}
	for _, args := range [][]string{nil, {"a", "b"}, {"--x"}} {
		code, _, errs, _ := pauseWorld(t, "unpause", args, bd.Bead{ID: "a"})
		if code != 1 || errs != unpauseUsage+"\n" {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	if code, _, errs, _ := pauseWorld(t, "pause", []string{"mc-missing"}, bd.Bead{ID: "mc-a"}); code != 1 || errs == "" {
		t.Errorf("missing: %d %q", code, errs)
	}
}

func TestPauseVerbWriteFailureIsExit1(t *testing.T) {
	t.Setenv(eventlog.EffortEnv, "")
	bdtest.New(t, bd.Bead{ID: "mc-a"})
	o := pauseWrite
	t.Cleanup(func() { pauseWrite = o })
	pauseWrite = func(string, string) error { return errors.New("boom") }
	var out, errb bytes.Buffer
	if code := runPause([]string{"mc-a"}, &out, &errb); code != 1 || out.Len() != 0 || !strings.Contains(errb.String(), "boom") {
		t.Errorf("%d %q %q", code, out.String(), errb.String())
	}
}

func TestPauseVerbsRefuseACrewmateBeforeArguments(t *testing.T) {
	for _, verb := range []string{"pause", "unpause"} {
		t.Setenv(eventlog.EffortEnv, "mc-x")
		f := bdtest.New(t, bd.Bead{ID: "mc-a"})
		var out, errb bytes.Buffer
		var code int
		if verb == "pause" {
			code = runPause(nil, &out, &errb)
		} else {
			code = runUnpause(nil, &out, &errb)
		}
		if code != 1 || !strings.Contains(errb.String(), "a crewmate cannot "+verb+" beads") || strings.Contains(errb.String(), "usage") || len(f.Calls()) != 0 {
			t.Errorf("%s: %d %q", verb, code, errb.String())
		}
	}
}
