package tui

import (
	"slices"
	"testing"
	"time"

	"jayulabs.org/mugicrew/session"
)

func rowIDs(rows []sessRow) []string {
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.b.ID)
	}
	return ids
}

// hitlSessionRows is the one row function: each state word, the omissions, the AFK exclusion.
func TestHitlSessionRowsStatesAndOmissions(t *testing.T) {
	bs, sess := sessionsFixture()
	rows := hitlSessionRows(bs, sess, nil)
	got := map[string]sessRow{}
	for _, r := range rows {
		got[r.b.ID] = r
	}
	want := map[string]struct {
		state   string
		waiting bool
	}{
		"turn": {"your turn", true}, "ask": {"needs approval", true}, "work": {"working", false},
		"exit": {"exited", false}, "disc": {"working", false}, "done": {doneLook.word, false},
	}
	for id, w := range want {
		if r, ok := got[id]; !ok || r.state != w.state || r.waiting != w.waiting {
			t.Errorf("%s = %+v (listed %v), want %+v", id, r, ok, w)
		}
	}
	for _, id := range []string{"clos", "cx", "afk", "none", "gone"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s is listed, want omitted", id)
		}
	}
	if len(rows) != len(want) {
		t.Errorf("rows %v", rowIDs(rows))
	}
}

func TestHitlSessionRowsOrder(t *testing.T) {
	bs, sess := sessionsFixture()
	// no wait-since: waiting rows by start, oldest first (ask 5h, turn 3h), then newest first
	if got, want := rowIDs(hitlSessionRows(bs, sess, nil)), []string{"ask", "turn", "work", "disc", "exit", "done"}; !slices.Equal(got, want) {
		t.Errorf("without wait-since: %v, want %v", got, want)
	}
	// with wait-since the longest wait leads, whatever the start
	now := time.Now()
	ws := map[string]time.Time{"turn": now.Add(-time.Hour), "ask": now.Add(-time.Minute)}
	if got, want := rowIDs(hitlSessionRows(bs, sess, ws)), []string{"turn", "ask", "work", "disc", "exit", "done"}; !slices.Equal(got, want) {
		t.Errorf("with wait-since: %v, want %v", got, want)
	}
}

// A row carries the session's own tmux name, which swaps the dots of a hierarchical bead id.
func TestHitlSessionRowsCarrySessionName(t *testing.T) {
	bs, _ := sessionsFixture()
	sess := map[string]session.Info{"work": {Session: "mc_work_1", State: session.Alive}}
	rows := hitlSessionRows(bs, sess, nil)
	if len(rows) != 1 || rows[0].session != "mc_work_1" {
		t.Fatalf("rows %+v", rows)
	}
}
