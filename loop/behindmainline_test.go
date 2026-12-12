package loop

import (
	"slices"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

// BehindMainlineBy is the exported leg: the verdict's behind-mainline cases, called directly.
func TestBehindMainlineByDirect(t *testing.T) {
	cp := mk("cp", contract.KindCheckpoint, "open")
	cp.Container = true
	other := mk("ocp", contract.KindCheckpoint, "closed")
	lb := child(other, "lb", contract.KindBuild, "closed")
	own := child(cp, "own", contract.KindBuild, "closed")
	b := child(cp, "bm", contract.KindBuild, "open")
	base := fakeView{
		beads:    map[string]bd.Bead{"cp": cp, "ocp": other},
		tips:     map[string]string{"cp": "tip1"},
		landed:   map[string]Trailer{"ocp": {Sha: "land1", Landed: true}},
		blockers: map[string][]Blocker{"bm": {blk(lb)}},
	}
	with := func(f func(*fakeView)) fakeView { v := base; f(&v); return v }
	for _, c := range []struct {
		name string
		view fakeView
		want []string
	}{
		{"landed off the tip holds", base, []string{"lb"}},
		{"on the tip", with(func(v *fakeView) { v.contains = map[string]bool{"land1@tip1": true} }), []string{}},
		{"unknown tip", with(func(v *fakeView) { v.tips = nil }), []string{}},
		{"own checkpoint's blocker", with(func(v *fakeView) {
			v.blockers = map[string][]Blocker{"bm": {blk(own)}}
			v.landed = map[string]Trailer{"cp": {Sha: "land1", Landed: true}}
		}), []string{}},
	} {
		got, err := BehindMainlineBy(b, c.view)
		if err != nil || !slices.Equal(ids(got), c.want) {
			t.Errorf("%s: got %v, %v; want %v", c.name, ids(got), err, c.want)
		}
	}
}
