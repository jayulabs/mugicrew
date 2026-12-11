package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

func TestDoctorBdActorWarnsWithoutDevice(t *testing.T) {
	doctorWS(t)
	doctorActor = func() (string, bool) { return "alice", false }
	out, code := doctorRun(t)
	if code != 0 {
		t.Errorf("a warn exited %d", code)
	}
	for _, w := range []string{"warn  bd actor", "~/.config/bd/config.yaml", "actor: alice@<device>"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
	if strings.Contains(out, "Safe — doctor fix runs") {
		t.Errorf("bare actor offered a safe fix: %q", out)
	}
}

func TestDoctorBdActorOKWithDevice(t *testing.T) {
	doctorWS(t)
	out, _ := doctorRun(t)
	if !strings.Contains(out, "ok  bd actor") || !strings.Contains(out, "alice@laptop") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorBdActorSkipsWhenUnreadable(t *testing.T) {
	doctorWS(t)
	doctorActor = func() (string, bool) { return "alice", true }
	out, code := doctorRun(t)
	if code != 0 || !strings.Contains(out, "skip  bd actor") {
		t.Errorf("code %d out %q", code, out)
	}
}

// seedBareClaims seeds a fake with one in-progress bead per id, each claimed by the bare name.
func seedBareClaims(t *testing.T, ids ...string) *bdtest.Fake {
	t.Helper()
	var bs []bd.Bead
	for _, id := range ids {
		bs = append(bs, bd.Bead{ID: id, Status: "in_progress", Assignee: "alice"})
	}
	return bdtest.New(t, bs...)
}

func TestDoctorBareClaimsOKWhenNone(t *testing.T) {
	doctorWS(t)
	out, _ := doctorRun(t)
	if !strings.Contains(out, "ok  bare-name claims") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorBareClaimsWarnsWithSafeReassign(t *testing.T) {
	doctorWS(t)
	f := seedBareClaims(t, "x1", "x2")
	f.Seed(bd.Bead{ID: "y1", Status: "in_progress", Assignee: "alice@laptop"}, bd.Bead{ID: "z1", Status: "open", Assignee: "alice"})
	out, code := doctorRun(t)
	if code != 0 {
		t.Errorf("a warn exited %d", code)
	}
	for _, w := range []string{"warn  bare-name claims: 2 in-progress", "Safe — doctor fix runs:", "bd update x1 x2 --if-assignee alice --assignee alice@laptop"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

func TestDoctorBareClaimsSkipsWithoutDevice(t *testing.T) {
	doctorWS(t)
	doctorActor = func() (string, bool) { return "alice", false }
	seedBareClaims(t, "x1")
	out, _ := doctorRun(t)
	if !strings.Contains(out, "skip  bare-name claims") || strings.Contains(out, "warn  bare-name claims") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorBareClaimsSkipsWhenUnreadable(t *testing.T) {
	doctorWS(t)
	f := seedBareClaims(t)
	f.FailOn("List", "*", errors.New("no graph\nmore"))
	out, _ := doctorRun(t)
	if !strings.Contains(out, "skip  bare-name claims: cannot list beads: no graph") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorFixReassignsBareClaimsThenOK(t *testing.T) {
	ran, _ := fixWS(t, "acme.atlassian.net")
	f := seedBareClaims(t, "x1")
	doctorExec = func(argv []string) (string, error) {
		*ran = append(*ran, argv)
		f.Mutate("x1", func(b *bd.Bead) { b.Assignee = "alice@laptop" })
		return "ok", nil
	}
	out, _ := fixRun(t)
	want := [][]string{{"bd", "update", "x1", "--if-assignee", "alice", "--assignee", "alice@laptop"}}
	if !reflect.DeepEqual(*ran, want) {
		t.Errorf("ran %v", *ran)
	}
	if !strings.Contains(out, "ok  bare-name claims") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorBdActorEmptyUserPartSuggestsPlaceholder(t *testing.T) {
	doctorWS(t)
	doctorActor = func() (string, bool) { return "@laptop", false }
	out, _ := doctorRun(t)
	if !strings.Contains(out, "actor: <user>@<device>") || strings.Contains(out, "@laptop@") {
		t.Errorf("empty user part gave a malformed line:\n%s", out)
	}
}

func TestDoctorWorklogWarnsOnWithoutDevice(t *testing.T) {
	doctorWS(t)
	old := doctorWorklogOn
	t.Cleanup(func() { doctorWorklogOn = old })
	doctorWorklogOn = func(string) bool { return true }
	doctorActor = func() (string, bool) { return "alice", false }
	out, code := doctorRun(t)
	if code != 0 {
		t.Errorf("a warn exited %d", code)
	}
	for _, w := range []string{"warn  Work log", "actor: alice@<device>"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

func TestDoctorWorklogOKWithDevice(t *testing.T) {
	doctorWS(t)
	old := doctorWorklogOn
	t.Cleanup(func() { doctorWorklogOn = old })
	doctorWorklogOn = func(string) bool { return true }
	out, _ := doctorRun(t)
	if !strings.Contains(out, "ok  Work log") || !strings.Contains(out, "laptop") {
		t.Errorf("out %q", out)
	}
}

func TestDoctorWorklogSkipsWhenOff(t *testing.T) {
	doctorWS(t)
	old := doctorWorklogOn
	t.Cleanup(func() { doctorWorklogOn = old })
	doctorWorklogOn = func(string) bool { return false }
	doctorActor = func() (string, bool) { return "alice", false }
	out, _ := doctorRun(t)
	if !strings.Contains(out, "skip  Work log") || strings.Contains(out, "warn  Work log") {
		t.Errorf("out %q", out)
	}
}
