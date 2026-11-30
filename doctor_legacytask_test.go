package main

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

var relabelArgv = []string{"/bin/mugicrew", "errand", "relabel"} // doctorWS stubs doctorExe

func TestDoctorLegacyTasksOKAtZero(t *testing.T) {
	doctorWS(t)
	out, _ := doctorRun(t)
	if !strings.Contains(out, "ok  task beads") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorLegacyTasksWarnsWithCountAndSafeFix(t *testing.T) {
	doctorWS(t)
	bdtest.New(t, bd.Bead{ID: "a", Status: "open", Labels: []string{"kind:task"}}, bd.Bead{ID: "b", Status: "closed", Labels: []string{"kind:task"}}, bd.Bead{ID: "c", Status: "open", Labels: []string{"kind:errand"}})
	out, code := doctorRun(t)
	if code != 0 {
		t.Errorf("a warn exited %d", code)
	}
	for _, w := range []string{"warn  task beads: 2 bead(s) still labelled kind:task", "every walk-through bead carries kind:errand", "Safe — doctor fix runs:", "mugicrew errand relabel"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

func TestDoctorFixRelabelsOnceThenOK(t *testing.T) {
	ran, _ := fixWS(t, "acme.atlassian.net")
	f := bdtest.New(t, bd.Bead{ID: "a", Status: "open", Labels: []string{"kind:task"}})
	doctorExec = func(argv []string) (string, error) {
		*ran = append(*ran, argv)
		f.Mutate("a", func(b *bd.Bead) { b.Labels = []string{"kind:errand"} })
		return "relabelled 1", nil
	}
	out, _ := fixRun(t)
	if !reflect.DeepEqual(*ran, [][]string{relabelArgv}) {
		t.Errorf("ran %v", *ran)
	}
	if !strings.Contains(out, "applied  task beads: /bin/mugicrew errand relabel") || !strings.Contains(out, "ok  task beads") {
		t.Errorf("out %q", out)
	}
	out, _ = fixRun(t) // idempotent: nothing left, nothing run
	if len(*ran) != 1 || !strings.Contains(out, "nothing safe to apply") {
		t.Errorf("second run ran %v, out %q", *ran, out)
	}
}

func TestRunErrandRelabel(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "a", Status: "open", Labels: []string{"kind:task"}}, bd.Bead{ID: "b", Status: "closed", Labels: []string{"kind:task", "kind:errand"}})
	var b bytes.Buffer
	if err := runErrandRelabel(nil, &b); err != nil || !strings.Contains(b.String(), "relabelled 2") {
		t.Errorf("err %v out %q", err, b.String())
	}
	for _, id := range []string{"a", "b"} {
		if got := f.Bead(id).Labels; !reflect.DeepEqual(got, []string{"kind:errand"}) {
			t.Errorf("%s labels %v", id, got)
		}
	}
	if err := runErrandRelabel([]string{"x"}, &b); err == nil {
		t.Error("extra argument accepted")
	}
}

func TestRelabelLegacyTasksOnFake(t *testing.T) {
	f := bdtest.New(t,
		bd.Bead{ID: "only", Status: "open", Labels: []string{"kind:task"}},
		bd.Bead{ID: "both", Status: "in_progress", Assignee: "bdtest", Labels: []string{"kind:task", "kind:errand"}},
		bd.Bead{ID: "other", Status: "open", Labels: []string{"kind:spec"}},
	)
	n, err := bd.RelabelLegacyTasks()
	if err != nil || n != 2 {
		t.Fatalf("relabel = %d, %v", n, err)
	}
	for _, id := range []string{"only", "both"} {
		if got := f.Bead(id).Labels; !reflect.DeepEqual(got, []string{"kind:errand"}) {
			t.Errorf("%s labels %v", id, got)
		}
	}
	if got := f.Bead("both").Assignee; got != "bdtest" {
		t.Errorf("claim lost: %q", got)
	}
	if got := f.Bead("other").Labels; !reflect.DeepEqual(got, []string{"kind:spec"}) {
		t.Errorf("other touched: %v", got)
	}
	if n, err := bd.RelabelLegacyTasks(); err != nil || n != 0 {
		t.Errorf("second run = %d, %v", n, err)
	}
}

// An interrupted run leaves both labels; the next run finishes it.
func TestRelabelLegacyTasksResumesAfterInterruption(t *testing.T) {
	f := bdtest.New(t, bd.Bead{ID: "a", Status: "open", Labels: []string{"kind:task"}})
	f.FailOn("RemoveLabel", "a", errors.New("boom"))
	if _, err := bd.RelabelLegacyTasks(); err == nil {
		t.Fatal("no error")
	}
	if got := f.Bead("a").Labels; len(got) != 2 {
		t.Fatalf("labels %v, want both", got)
	}
	f.Heal("RemoveLabel", "a")
	if n, err := bd.RelabelLegacyTasks(); err != nil || n != 1 {
		t.Fatalf("resume = %d, %v", n, err)
	}
	if got := f.Bead("a").Labels; !reflect.DeepEqual(got, []string{"kind:errand"}) {
		t.Errorf("labels %v", got)
	}
}
