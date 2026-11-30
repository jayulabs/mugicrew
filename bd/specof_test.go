package bd

import (
	"testing"

	"jayulabs.org/mugicrew/contract"
)

// specOf walks Checkpoint →caused-by→ Spec, or through a Rollback: Checkpoint
// →caused-by→ Rollback →related→ old Checkpoint, repeated (ADR 0048 §2). The graph
// is a fake: causedBy keyed "<id>/<kind>", related keyed by Rollback id.
func TestSpecOfWalksThroughRollbacks(t *testing.T) {
	for _, c := range []struct {
		name     string
		from     string
		causedBy map[string]string
		related  map[string]string
		want     string
		wantOK   bool
	}{
		{"spec-caused", "cp1", map[string]string{"cp1/spec": "sp"}, nil, "sp", true},
		{"one rollback", "cp2",
			map[string]string{"cp1/spec": "sp", "cp2/rollback": "rb1"},
			map[string]string{"rb1": "cp1"}, "sp", true},
		{"chained rollbacks", "cp3",
			map[string]string{"cp1/spec": "sp", "cp2/rollback": "rb1", "cp3/rollback": "rb2"},
			map[string]string{"rb1": "cp1", "rb2": "cp2"}, "sp", true},
		{"respin via remnant", "cp2",
			map[string]string{"cp1/spec": "sp", "cp2/remnant": "rm1"},
			map[string]string{"rm1": "cp1"}, "sp", true},
		{"remnant mixed with rollback", "cp3",
			map[string]string{"cp1/spec": "sp", "cp2/remnant": "rm1", "cp3/rollback": "rb1"},
			map[string]string{"rm1": "cp1", "rb1": "cp2"}, "sp", true},
		{"remnant cycle", "cp3",
			map[string]string{"cp3/remnant": "rm1", "cp4/remnant": "rm2"},
			map[string]string{"rm1": "cp4", "rm2": "cp3"}, "", false},
		{"neither edge", "cp1", nil, nil, "", false},
		{"rollback with no target", "cp3",
			map[string]string{"cp3/rollback": "rb2"}, nil, "", false},
		{"rollback cycle", "cp3",
			map[string]string{"cp3/rollback": "rb1", "cp4/rollback": "rb2"},
			map[string]string{"rb1": "cp4", "rb2": "cp3"}, "", false},
	} {
		causedBy := func(id string, k contract.Kind) (string, bool, error) {
			p, ok := c.causedBy[id+"/"+string(k)]
			return p, ok, nil
		}
		target := func(id string) (string, bool, error) {
			cp, ok := c.related[id]
			return cp, ok, nil
		}
		got, ok, err := specOf(c.from, causedBy, target)
		if err != nil || got != c.want || ok != c.wantOK {
			t.Errorf("%s: specOf(%s) = %q, %v, %v; want %q, %v, nil", c.name, c.from, got, ok, err, c.want, c.wantOK)
		}
	}
}

// causedByAcrossRespin reads a wanted predecessor off the chain, hopping a respin Chart
// → its Remnant → the landed Chart (ADR 0434) when the Chart itself has none.
func TestCausedByAcrossRespin(t *testing.T) {
	for _, c := range []struct {
		name     string
		from     string
		want     contract.Kind
		causedBy map[string]string
		landed   map[string]string
		got      string
		wantOK   bool
	}{
		{"own edge wins", "c2", contract.KindSignal, map[string]string{"c2/signal": "s2", "c2/remnant": "rm", "c1/signal": "s1"}, map[string]string{"rm": "c1"}, "s2", true},
		{"respin chart reaches the signal", "c2", contract.KindSignal, map[string]string{"c2/remnant": "rm", "c1/signal": "s1"}, map[string]string{"rm": "c1"}, "s1", true},
		{"respin of a respin", "c3", contract.KindSignal, map[string]string{"c3/remnant": "rm2", "c2/remnant": "rm1", "c1/signal": "s1"}, map[string]string{"rm2": "c2", "rm1": "c1"}, "s1", true},
		{"no remnant", "c2", contract.KindSignal, nil, nil, "", false},
		{"remnant of no chart", "c2", contract.KindSignal, map[string]string{"c2/remnant": "rm"}, nil, "", false},
		{"cycle", "c2", contract.KindSignal, map[string]string{"c2/remnant": "r2", "c1/remnant": "r1"}, map[string]string{"r2": "c1", "r1": "c2"}, "", false},
	} {
		causedBy := func(id string, k contract.Kind) (string, bool, error) {
			p, ok := c.causedBy[id+"/"+string(k)]
			return p, ok, nil
		}
		chartOf := func(rem string) (string, bool, error) {
			p, ok := c.landed[rem]
			return p, ok, nil
		}
		got, ok, err := causedByAcrossRespin(c.from, c.want, causedBy, chartOf)
		if err != nil || got != c.got || ok != c.wantOK {
			t.Errorf("%s: got %q,%v,%v; want %q,%v", c.name, got, ok, err, c.got, c.wantOK)
		}
	}
}
