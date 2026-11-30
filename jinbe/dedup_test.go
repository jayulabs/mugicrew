package jinbe

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/forge"
)

// bodyStore is a one-bead graph holding a claimed Landing's body: the marker's Show reads it,
// its SetDescription under the Landing's claim writes it.
type bodyStore struct {
	body    string // the body the graph is seeded with
	showErr error
	putErr  error
	g       *bdtest.Fake
	id      string
}

func (s *bodyStore) stub(t *testing.T, id string) {
	t.Helper()
	s.id = id
	s.g = bdtest.New(t, bdtest.Claimed(bd.Bead{ID: id, Kind: contract.KindLanding, Description: s.body}))
	if s.showErr != nil {
		s.g.FailOn("Show", id, s.showErr)
	}
	if s.putErr != nil {
		s.g.FailOn("SetField", id, s.putErr)
	}
}

// cur is the body the graph holds now.
func (s *bodyStore) cur() string { return s.g.Bead(s.id).Description }

// writes is how many body writes reached the graph, failed ones included.
func (s *bodyStore) writes() int {
	return len(slices.DeleteFunc(s.g.Calls(), func(c string) bool { return c != "SetField "+s.id }))
}

func countEvents(evs []eventlogtest.Event, name string) int {
	return strings.Count(strings.Join(eventlogtest.Names(evs), " ")+" ", name+" ")
}

func TestHoldRateLimitedMarker(t *testing.T) {
	rl := fmt.Errorf("read: %w", forge.ErrRateLimited)
	other := errors.New("boom")
	for _, c := range []struct {
		name       string
		body       string
		err        error
		wantErr    error
		wantEvents int
		wantWrites int
		wantLine   bool
	}{
		{"a: no line, 429", "MR: !7\n", rl, nil, 1, 1, true},
		{"b: line, 429", "MR: !7\nRate limited: logged\n", rl, nil, 0, 0, true},
		{"c: line, success", "MR: !7\nRate limited: logged\n", nil, nil, 0, 1, false},
		{"d: line, other error", "MR: !7\nRate limited: logged\n", other, other, 0, 1, false},
		{"e: no line, success", "MR: !7\n", nil, nil, 0, 0, false},
		{"no line, other error", "MR: !7\n", other, other, 0, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &bodyStore{body: c.body}
			s.stub(t, "ws-land")
			evs := eventlogtest.Capture(t)
			l := bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Description: c.body}
			if err := holdRateLimited(l, bd.UnderClaim("ws-land"), "land.rate_limited", c.err, nil); err != c.wantErr {
				t.Errorf("err = %v, want %v", err, c.wantErr)
			}
			if n := countEvents(*evs, "land.rate_limited"); n != c.wantEvents {
				t.Errorf("%d land.rate_limited events, want %d", n, c.wantEvents)
			}
			if s.writes() != c.wantWrites {
				t.Errorf("%d writes, want %d", s.writes(), c.wantWrites)
			}
			if got := strings.Count(s.cur(), "Rate limited: logged") == 1; got != c.wantLine {
				t.Errorf("body = %q, want line present=%v exactly once", s.cur(), c.wantLine)
			}
			if !strings.Contains(s.cur(), "MR: !7") {
				t.Errorf("body = %q, lost the other line", s.cur())
			}
		})
	}
}

// A failed marker read or write only warns; the hold still returns nil.
func TestHoldRateLimitedMarkerWriteFailureWarns(t *testing.T) {
	for name, set := range map[string]func(*bodyStore){
		"write":   func(s *bodyStore) { s.putErr = errors.New("bd down") },
		"re-read": func(s *bodyStore) { s.showErr = errors.New("bd down") },
	} {
		t.Run(name, func(t *testing.T) {
			s := &bodyStore{body: "MR: !7\n"}
			set(s)
			s.stub(t, "ws-land")
			evs := eventlogtest.Capture(t)
			l := bd.Bead{ID: "ws-land", Kind: contract.KindLanding, Description: "MR: !7\n"}
			if err := holdRateLimited(l, bd.UnderClaim("ws-land"), "land.rate_limited", forge.ErrRateLimited, nil); err != nil {
				t.Errorf("err = %v, want nil", err)
			}
			if countEvents(*evs, "land.dedup_write_failed") != 1 || countEvents(*evs, "land.rate_limited") != 1 {
				t.Errorf("events = %v, want the 429 and one dedup_write_failed", eventlogtest.Names(*evs))
			}
		})
	}
}

// The marker builds on the bead as it is now, not on the tick-start copy: an earlier arm's
// MR status: line survives (FR 9).
func TestHoldRateLimitedMarkerKeepsAnEarlierArmsLine(t *testing.T) {
	s := &bodyStore{body: "MR: !7\nMR status: mergeable\n"}
	s.stub(t, "ws-land")
	eventlogtest.Capture(t)
	stale := bd.Bead{ID: "ws-land", Description: "MR: !7\n"}
	if err := holdRateLimited(stale, bd.UnderClaim("ws-land"), "land.rate_limited", forge.ErrRateLimited, nil); err != nil {
		t.Fatal(err)
	}
	if want := "MR: !7\nMR status: mergeable\nRate limited: logged\n"; s.cur() != want {
		t.Errorf("body = %q, want %q", s.cur(), want)
	}
}

// Two ticks share nothing but the body the first wrote: the 429 is logged once.
func TestHoldRateLimitedLogsOnceAcrossTicks(t *testing.T) {
	s := &bodyStore{body: "MR: !7\n"}
	s.stub(t, "ws-land")
	evs := eventlogtest.Capture(t)
	for range 3 {
		l := bd.Bead{ID: "ws-land", Description: s.cur()}
		if err := holdRateLimited(l, bd.UnderClaim("ws-land"), "land.rate_limited", forge.ErrRateLimited, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := countEvents(*evs, "land.rate_limited"); n != 1 || s.writes() != 1 {
		t.Errorf("%d events %d writes over three ticks, want 1 and 1", n, s.writes())
	}
}

// A closed revert MR with a successor but no fix-forward pin is stranded: logged once,
// the Rollback gaining Stranded: logged and keeping it.
func TestRevertStrandedLogsOnceAcrossTicks(t *testing.T) {
	r := pendingRevert(forge.MR{State: "closed"})
	plain := "plain successor"
	r.preSucc = &plain
	stubRollbackSeams(t, r)
	evs := eventlogtest.Capture(t)
	tick(t, r)
	if n := countEvents(*evs, "revert.stranded"); n != 1 || strings.Count(r.rbBody(), "Stranded: logged") != 1 {
		t.Fatalf("%d stranded events, body %q, want one and the line", n, r.rbBody())
	}
	tick(t, r)
	tick(t, r)
	if n := countEvents(*evs, "revert.stranded"); n != 1 || strings.Count(r.rbBody(), "Stranded: logged") != 1 {
		t.Errorf("%d stranded events, body %q after later ticks, want still one", n, r.rbBody())
	}
	if !slices.Contains(strings.Split(r.rbBody(), "\n"), "MR: !9") {
		t.Errorf("body = %q, lost the MR line", r.rbBody())
	}
}
