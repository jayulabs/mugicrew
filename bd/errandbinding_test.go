package bd

import (
	"slices"
	"strings"
	"testing"
)

// BoundCheckpoint reads the binding off labels only: none, or the one checkpoint: label.
func TestBoundCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels []string
		id     string
		ok     bool
	}{
		{"none", []string{"kind:errand", "drafted-by:me"}, "", false},
		{"one", []string{"kind:errand", "checkpoint:mc-abc"}, "mc-abc", true},
		{"empty id is no binding", []string{"checkpoint:"}, "", false},
	} {
		id, ok := BoundCheckpoint(Bead{Labels: tc.labels})
		if id != tc.id || ok != tc.ok {
			t.Errorf("%s: BoundCheckpoint = (%q, %v), want (%q, %v)", tc.name, id, ok, tc.id, tc.ok)
		}
	}
}

// Rebind adds the new checkpoint: label first, then removes any old one (crash safe); a re-run is a no-op.
func TestRebind(t *testing.T) {
	var calls [][]string
	labels := []string{"kind:errand", "checkpoint:old"}
	orun := run
	t.Cleanup(func() { run = orun })
	run = func(args ...string) (string, error) {
		calls = append(calls, args)
		switch args[0] {
		case "show":
			return `[{"id":"e","status":"open","labels":["` + strings.Join(labels, `","`) + `"],"issue_type":"task"}]`, nil
		case "label": // label remove <id> <label>
			labels = slices.DeleteFunc(labels, func(l string) bool { return l == args[3] })
			return "", nil
		case "update":
			labels = append(labels, args[3])
			return "", nil
		}
		return "", nil
	}
	if err := Rebind("e", "new"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(labels, []string{"kind:errand", "checkpoint:new"}) {
		t.Errorf("labels = %v, want the old binding replaced", labels)
	}
	n := len(calls)
	if err := Rebind("e", "new"); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls[n:] {
		if c[0] != "show" {
			t.Errorf("re-run wrote %v, want a no-op", c)
		}
	}
}

// NewErrand with On files the checkpoint: label in the same create, no parent edge to it.
func TestNewErrandOn(t *testing.T) {
	creates := errandWorld(t, nil)
	if _, _, err := NewErrand(ErrandFiling{Title: "Do it", Body: "Lead.", DraftedBy: "me", On: "cp", After: []string{"errand"}, Outside: true}); err != nil {
		t.Fatal(err)
	}
	args := (*creates)[0]
	if got := argAfter(args, "--labels"); got != "kind:errand,drafted-by:me,checkpoint:cp" {
		t.Errorf("--labels = %q", got)
	}
	if argAfter(args, "--parent") != "" || strings.Contains(argAfter(args, "--deps")+",", "blocked-by:cp,") {
		t.Errorf("argv %v: binding added a parent or an edge", args)
	}
}

// A target that is not an open Checkpoint is refused, naming it, and nothing is filed.
func TestNewErrandOnRefused(t *testing.T) {
	for _, on := range []string{"ch", "cpc", "ghost", "errand"} {
		creates := errandWorld(t, nil)
		_, _, err := NewErrand(ErrandFiling{Title: "Do it", Body: "Lead.", DraftedBy: "me", On: on})
		if err == nil || len(*creates) != 0 {
			t.Errorf("On %q: err = %v, %d creates; want a refusal and nothing filed", on, err, len(*creates))
		}
	}
}
