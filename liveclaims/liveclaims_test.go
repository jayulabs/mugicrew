package liveclaims

import (
	"errors"
	"slices"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

// stub points every seam at a scripted world and returns what Read sees.
type world struct {
	beads    []bd.Bead
	actor    string
	sessions map[string]session.Info
	sessErr  error
	locks    map[string]bool
	sessLock map[string]bool
	orphans  map[string]bool
	listErr  error
}

func (w world) install(t *testing.T) {
	t.Helper()
	oi, oa, os, oh, oo, osh := inProgress, actor, sessions, launchHeld, orphans, sessionHeld
	t.Cleanup(func() { inProgress, actor, sessions, launchHeld, orphans, sessionHeld = oi, oa, os, oh, oo, osh })
	inProgress = func() ([]bd.Bead, error) { return w.beads, w.listErr }
	actor = func() (string, bool) { return w.actor, false }
	sessions = func() (map[string]session.Info, error) { return w.sessions, w.sessErr }
	launchHeld = func(id string) bool { return w.locks[id] }
	sessionHeld = func(id string) bool { return w.sessLock[id] }
	orphans = func([]bd.Bead) map[string]bool { return w.orphans }
}

func bead(id string, kind contract.Kind, assignee string) bd.Bead {
	return bd.Bead{ID: id, Kind: kind, Status: "in_progress", Assignee: assignee}
}

func TestRead(t *testing.T) {
	const me = "me@laptop"
	hitl, afk := contract.KindGrilling, contract.KindBuild
	cases := []struct {
		name string
		w    world
		want []string
	}{
		{"alive session", world{beads: []bd.Bead{bead("h1", hitl, me)}, sessions: map[string]session.Info{"h1": {State: session.Alive}}}, []string{"h1"}},
		{"exited pane kept", world{beads: []bd.Bead{bead("h1", hitl, me)}, sessions: map[string]session.Info{"h1": {State: session.Exited}}}, []string{"h1"}},
		{"launch lock held, no session", world{beads: []bd.Bead{bead("h1", hitl, me)}, locks: map[string]bool{"h1": true}}, []string{"h1"}},
		{"session lock held, no session", world{beads: []bd.Bead{bead("h1", hitl, me)}, sessLock: map[string]bool{"h1": true}}, []string{"h1"}},
		{"HITL with neither", world{beads: []bd.Bead{bead("h1", hitl, me)}}, []string{}},
		{"another actor's claim", world{beads: []bd.Bead{bead("h1", hitl, "x@other")}, sessions: map[string]session.Info{"h1": {State: session.Alive}}}, []string{}},
		{"AFK not orphan", world{beads: []bd.Bead{bead("a1", afk, me)}, orphans: map[string]bool{"a1": false}}, []string{"a1"}},
		{"AFK orphan", world{beads: []bd.Bead{bead("a1", afk, me)}, orphans: map[string]bool{"a1": true}}, []string{}},
		{"AFK ignores a session and a lock", world{beads: []bd.Bead{bead("a1", afk, me)}, orphans: map[string]bool{"a1": true},
			sessions: map[string]session.Info{"a1": {State: session.Alive}}, locks: map[string]bool{"a1": true}}, []string{}},
		{"sorted", world{beads: []bd.Bead{bead("h2", hitl, me), bead("a1", afk, me), bead("h1", hitl, me)},
			sessions: map[string]session.Info{"h1": {State: session.Alive}, "h2": {State: session.Alive}}, orphans: map[string]bool{"a1": false}}, []string{"a1", "h1", "h2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.w.actor = me
			c.w.install(t)
			got, err := Read()
			if err != nil || !slices.Equal(got, c.want) {
				t.Fatalf("got %v %v, want %v", got, err, c.want)
			}
		})
	}
}

func TestReadFailsWholeNeverPartial(t *testing.T) {
	boom := errors.New("boom")
	for name, w := range map[string]world{
		"list":     {actor: "me@d", listErr: boom},
		"sessions": {actor: "me@d", beads: []bd.Bead{bead("h1", contract.KindGrilling, "me@d")}, sessErr: boom},
	} {
		t.Run(name, func(t *testing.T) {
			w.install(t)
			if got, err := Read(); err == nil || got != nil {
				t.Fatalf("got %v %v, want an error and no list", got, err)
			}
		})
	}
}

func TestScanReturnsNotLiveClaimsWithStartedAt(t *testing.T) {
	const me = "me@laptop"
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	a, b, other := bead("h1", contract.KindGrilling, me), bead("h2", contract.KindGrilling, me), bead("h3", contract.KindGrilling, "x@other")
	a.Started, b.Started = at, at.Add(time.Hour)
	world{actor: me, beads: []bd.Bead{a, b, other}, sessions: map[string]session.Info{"h1": {State: session.Alive}}}.install(t)
	live, dead, err := Scan()
	if err != nil || !slices.Equal(live, []string{"h1"}) || len(dead) != 1 || !dead["h2"].Equal(at.Add(time.Hour)) {
		t.Fatalf("got %v %v %v", live, dead, err)
	}
}

func TestScanFailsWholeNeverPartial(t *testing.T) {
	world{actor: "me@d", listErr: errors.New("boom")}.install(t)
	if live, dead, err := Scan(); err == nil || live != nil || dead != nil {
		t.Fatalf("got %v %v %v", live, dead, err)
	}
}
