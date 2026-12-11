package tui

import (
	"errors"
	"fmt"
	"jayulabs.org/mugicrew/peerliveness"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/chopper"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/graphsync"
)

const wantElse = "%s is claimed by zz-not-me — not yours to launch; bd unclaim %s --force once zz-not-me is gone"

// x on another actor's claim refuses in one line and releases nothing (Spec FR30, D6);
// the preview gives the same line.
func TestXOnClaimHeldElsewhereRefuses(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	for _, c := range []struct {
		id   string
		kind contract.Kind
		cont bool
	}{{"se", contract.KindSignal, false}, {"ie", contract.KindInitiative, true}} {
		m, calls := actModel(t)
		bs := append(actionBeads(), bd.Bead{ID: c.id, Kind: c.kind, Container: c.cont, Status: "in_progress", Assignee: "zz-not-me", Title: "Elsewhere", Created: epoch})
		m, _ = send(t, m, loadedMsg{beads: bs, live: map[string]bool{"live": true}, sessions: actionSessions()})
		want := fmt.Sprintf(wantElse, c.id, c.id)
		if d := ansi.Strip(selectBead(t, m, c.id).tabAt(m.tab).(graphTab).detailText()); !strings.Contains(d, want) {
			t.Errorf("%s: preview lacks %q:\n%s", c.id, want, d)
		}
		m, cmd := at(t, m, c.id, runeKey("x"))
		m = settle(t, m, cmd)
		if s := statusOf(m); s != want {
			t.Errorf("%s: status = %q, want %q", c.id, s, want)
		}
		if has(*calls, "dropSession") || has(*calls, "recoverBead") || has(*calls, "assessRecover") || graph(t).Bead(c.id).Assignee != "zz-not-me" || len(m.modals) != 0 {
			t.Errorf("%s: acted on another actor's claim: %v", c.id, *calls)
		}
	}
}

func TestClaimLineByHolder(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	g := graphData{}
	other := &bd.Bead{ID: "s", Kind: contract.KindSignal, Status: "in_progress", Assignee: "zz-not-me"}
	if w := g.launchWhy(other); !strings.Contains(w, "claimed by zz-not-me") || !strings.Contains(w, "bd unclaim s --force") {
		t.Errorf("launchWhy = %q", w)
	}
	if l := g.xLabel(other); l != "" {
		t.Errorf("xLabel = %q, want none", l)
	}
	mine := &bd.Bead{ID: "s", Kind: contract.KindSignal, Status: "in_progress"}
	if l := g.xLabel(mine); l != "recover" {
		t.Errorf("xLabel = %q, want recover", l)
	}
}

func TestXLabelStrandedInitiative(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	g := graphData{}
	mk := func(status, who string) *bd.Bead {
		return &bd.Bead{ID: "i", Kind: contract.KindInitiative, Container: true, Status: status, Assignee: who}
	}
	for _, c := range []struct {
		b    *bd.Bead
		want string
	}{
		{mk("in_progress", ""), "recover"},
		{mk("in_progress", "zz-not-me"), ""},
		{mk("open", ""), ""},
	} {
		if l := g.xLabel(c.b); l != c.want {
			t.Errorf("xLabel(%s %q) = %q, want %q", c.b.Status, c.b.Assignee, l, c.want)
		}
	}
}

// A claim another Device holds shows its Liveness reading on the row, in the detail, in the
// preview and in the enter/x refusal; x still releases nothing (ADR 0485 §2, ADR 0240 §4).
func TestClaimHeldOnAnotherDeviceShowsItsReading(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	started := now.Add(-time.Hour)
	for _, c := range []struct {
		name  string
		peers map[string]peerliveness.Record
		want  string
	}{
		{"live", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute), Claims: []string{"se"}}}, "live on desk, record 3m old"},
		{"no session", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}, "no session on desk, record 3m old"},
		{"unknown", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-time.Hour)}}, "liveness unknown, record 1h old"},
		{"absent", nil, "liveness unknown, no record"},
	} {
		m, calls := actModel(t)
		bs := append(actionBeads(), bd.Bead{ID: "se", Kind: contract.KindSignal, Status: "in_progress", Assignee: "alice@desk", Started: started, Title: "Elsewhere", Created: epoch})
		m, _ = send(t, m, loadedMsg{beads: bs, live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: true, device: "here", peers: c.peers})
		want := "se is claimed by alice@desk (" + c.want + ") — not yours to launch; bd unclaim se --force once alice@desk is gone"
		if c.name == "no session" {
			want = "se is claimed by alice@desk (" + c.want + ") — x releases it from desk, or mugicrew recover se"
		}
		g := selectBead(t, m, "se").tabAt(m.tab).(graphTab)
		if d := ansi.Strip(g.detailText()); !strings.Contains(d, want) || !strings.Contains(d, "claimed by") {
			t.Errorf("%s: preview lacks %q:\n%s", c.name, want, d)
		}
		b := graph(t).Bead("se")
		if row := ansi.Strip(g.rowSuffix(&b)); !strings.Contains(row, "("+c.want+")") {
			t.Errorf("%s: row suffix %q lacks the reading", c.name, row)
		}
		if w := g.launchWhy(&b); w != want {
			t.Errorf("%s: launchWhy = %q, want %q", c.name, w, want)
		}
		if c.name == "no session" { // x opens the release dialog here: TestXReleaseConfirmsThenReleases
			continue
		}
		m, cmd := at(t, m, "se", runeKey("x"))
		m = settle(t, m, cmd)
		if s := statusOf(m); s != want {
			t.Errorf("%s: x status = %q, want %q", c.name, s, want)
		}
		if has(*calls, "recoverBead") || has(*calls, "dropSession") || graph(t).Bead("se").Assignee != "alice@desk" {
			t.Errorf("%s: acted on another Device's claim: %v", c.name, *calls)
		}
	}
}

// A Latch another Device holds shows, on no session, how long until the loop releases it (FR 36).
func TestLatchHeldElsewhereShowsTimeToRelease(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	g := graphData{syncRemote: true}
	b := &bd.Bead{ID: "la", Kind: contract.KindLatch, Status: "in_progress", Assignee: "al@desk", Started: now.Add(-time.Hour)}
	for _, c := range []struct {
		name string
		dead map[string]time.Time
		want string
	}{
		{"5m dead", map[string]time.Time{"la": now.Add(-6 * time.Minute)}, "no session on desk, record 1m old — the loop releases it in 10m"},
		{"due", map[string]time.Time{"la": now.Add(-30 * time.Minute)}, "the loop releases it on its next tick"},
		{"no dead since", nil, "the loop releases it once it has had no session for 15m"},
	} {
		g.peers = map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-time.Minute), DeadSince: c.dead}}
		if r := g.peerReading(b); !strings.Contains(r, c.want) {
			t.Errorf("%s: reading %q lacks %q", c.name, r, c.want)
		}
	}
	g.peers = map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-time.Minute), Claims: []string{"la"}}}
	if r := g.peerReading(b); strings.Contains(r, "releases") {
		t.Errorf("a live Latch has no release: %q", r)
	}
}

// x on another Device's no-session Signal or Initiative claim is a release arm: the footer
// reads "release from <device>", and only that reading on only those kinds has it (Spec D5).
func TestXLabelReleaseArm(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	started := now.Add(-time.Hour)
	peers := func(claims ...string) map[string]peerliveness.Record {
		return map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute), Claims: claims}}
	}
	mk := func(k contract.Kind, who string) *bd.Bead {
		return &bd.Bead{ID: "r", Kind: k, Container: k == contract.KindInitiative, Status: "in_progress", Assignee: who, Started: started}
	}
	for _, c := range []struct {
		name   string
		g      graphData
		b      *bd.Bead
		want   string
		hint   string
		doorsL string
	}{
		{"signal", graphData{syncRemote: true, peers: peers()}, mk(contract.KindSignal, "al@desk"), "release", "release from desk", "x releases it from desk, or mugicrew recover r"},
		{"initiative", graphData{syncRemote: true, peers: peers()}, mk(contract.KindInitiative, "al@desk"), "release", "release from desk", "x releases it from desk, or mugicrew recover r"},
		{"live", graphData{syncRemote: true, peers: peers("r")}, mk(contract.KindSignal, "al@desk"), "", "", "bd unclaim r --force"},
		{"unknown", graphData{syncRemote: true}, mk(contract.KindSignal, "al@desk"), "", "", "bd unclaim r --force"},
		{"no sync remote", graphData{peers: peers()}, mk(contract.KindSignal, "al@desk"), "", "", "bd unclaim r --force"},
		{"latch", graphData{syncRemote: true, peers: peers()}, mk(contract.KindLatch, "al@desk"), "", "", "bd unclaim r --force"},
		{"mine", graphData{syncRemote: true, peers: peers()}, mk(contract.KindSignal, "me@here"), "recover", "", ""},
	} {
		if l := c.g.xLabel(c.b); l != c.want && !(c.name == "latch" && l != "release") { // a Latch is no release arm; its dead/orphan arm is not this test's
			t.Errorf("%s: xLabel = %q, want %q", c.name, l, c.want)
		}
		if c.hint != "" {
			if h := c.g.xHint(c.b); h != c.hint && !strings.HasPrefix(h, "release") {
				t.Errorf("%s: xHint = %q", c.name, h)
			}
		}
		if c.doorsL == "" {
			continue
		}
		line := c.g.claimLine(c.b)
		if !strings.Contains(line, c.doorsL) {
			t.Errorf("%s: claimLine = %q lacks %q", c.name, line, c.doorsL)
		}
		if strings.Contains(c.doorsL, "x releases") != !strings.Contains(line, "bd unclaim") {
			t.Errorf("%s: claimLine = %q mixes the doors", c.name, line)
		}
	}
	g := graphData{syncRemote: true, peers: peers()}
	want := "r is claimed by al@desk (no session on desk, record 3m old) — x releases it from desk, or mugicrew recover r"
	if l := g.claimLine(mk(contract.KindSignal, "al@desk")); l != want {
		t.Errorf("claimLine = %q, want %q", l, want)
	}
	if w := g.launchWhy(mk(contract.KindSignal, "al@desk")); w != want {
		t.Errorf("launchWhy = %q, want %q", w, want)
	}
}

// x on a release arm opens a confirm from the press-time assessment; n writes nothing, y
// releases and reloads, and a lost release refuses in one line (Spec D5).
func TestXReleaseConfirmsThenReleases(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	for _, c := range []struct {
		name, ans  string
		relErr     error
		wantRel    bool
		wantStatus string
	}{
		{"n", "n", nil, false, ""},
		{"y", "y", nil, true, "released se: released from desk"},
		{"lost", "y", &chopper.Refused{Reason: "se: not released: lost"}, true, "se: not released: lost"},
	} {
		m, calls := actModel(t)
		oa, or := assessRelease, releaseAssessed
		t.Cleanup(func() { assessRelease, releaseAssessed = oa, or })
		b := bd.Bead{ID: "se", Kind: contract.KindSignal, Status: "in_progress", Assignee: "al@desk", Started: now.Add(-time.Hour), Title: "Elsewhere", Created: epoch}
		assessRelease = func(id string) (*chopper.ReleaseAssessment, error) {
			*calls = append(*calls, "assessRelease "+id)
			return &chopper.ReleaseAssessment{Bead: b, Holder: b.Assignee, Device: "desk", Offer: true,
				Reading: peerliveness.Result{State: peerliveness.NoSession, Device: "desk", HasRecord: true, Age: 3 * time.Minute},
				Charts:  []string{"chart/dr on desk"}, Lose: []string{"kid"}}, nil
		}
		releaseAssessed = func(a *chopper.ReleaseAssessment) (chopper.Report, error) {
			*calls = append(*calls, "releaseAssessed "+a.Bead.ID)
			return chopper.Report{Lines: []string{"released from desk"}}, c.relErr
		}
		m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), b), live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: true, device: "here",
			peers: map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}})
		m, cmd := at(t, m, "se", runeKey("x"))
		m = settle(t, m, cmd)
		if len(m.modals) != 1 || m.modals[0].title != "Release claim?" {
			t.Fatalf("%s: modals = %+v", c.name, m.modals)
		}
		body := strings.Join(m.modals[0].body, "\n")
		for _, w := range []string{"no session on desk, record 3m old", "chart/dr on desk", "kid will lose its Initiative"} {
			if !strings.Contains(body, w) {
				t.Errorf("%s: dialog lacks %q:\n%s", c.name, w, body)
			}
		}
		if has(*calls, "releaseAssessed") {
			t.Fatalf("%s: released before the answer: %v", c.name, *calls)
		}
		m, cmd = send(t, m, runeKey(c.ans))
		m = settle(t, m, cmd)
		if got := has(*calls, "releaseAssessed se"); got != c.wantRel {
			t.Errorf("%s: released = %v, want %v: %v", c.name, got, c.wantRel, *calls)
		}
		if c.wantStatus != "" && statusOf(m) != c.wantStatus {
			t.Errorf("%s: status = %q, want %q", c.name, statusOf(m), c.wantStatus)
		}
	}
}

// Enter on another Device's Errand, Discussion or Checkup asks y/N when it reads no session
// (the row says so), takes it over on y and resumes; Live and Unknown refuse in one line (Spec D6).
func TestEnterTakesOverIdleClaimAfterYN(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	for _, kind := range []contract.Kind{contract.KindErrand, contract.KindDiscussion, contract.KindCheckup} {
		for _, c := range []struct {
			name, ans, reading string
			peers              map[string]peerliveness.Record
			wantAsk, wantTake  bool
		}{
			{"y", "y", "", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}, true, true},
			{"n", "n", "", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}, true, false},
			{"live", "", "live on desk, record 3m old", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute), Claims: []string{"er"}}}, false, false},
			{"unknown", "", "liveness unknown, record 1h old", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-time.Hour)}}, false, false},
		} {
			name := string(kind) + "/" + c.name
			m, calls := actModel(t)
			m.crew = map[string]contract.Crewmate{"brook": fakeCrew{}, "robin": fakeCrew{}, "chopper": fakeCrew{}}
			oh, op := handoverClaim, readPeers
			t.Cleanup(func() { handoverClaim, readPeers = oh, op })
			readPeers = func() (map[string]peerliveness.Record, error) { return c.peers, nil }
			handoverClaim = func(_ string, b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
				*calls = append(*calls, "handover "+b.ID+" "+holder)
				return graphsync.HandoverWon, nil
			}
			b := bd.Bead{ID: "er", Kind: kind, Status: "in_progress", Assignee: "alice@desk", Started: now.Add(-time.Hour), Title: "Elsewhere", Created: epoch}
			m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), b), live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: true, device: "here", peers: c.peers})
			g := selectBead(t, m, "er").tabAt(m.tab).(graphTab)
			bp := graph(t).Bead("er")
			row := ansi.Strip(g.rowSuffix(&bp))
			if c.wantAsk != strings.Contains(row, "idle on desk — enter to take over") {
				t.Errorf("%s: row %q", name, row)
			}
			m, cmd := at(t, m, "er", enterKey())
			m = settle(t, m, cmd)
			if !c.wantAsk {
				want := "er is claimed by alice@desk (" + c.reading + ") — not taken over"
				if s := statusOf(m); s != want || len(m.modals) != 0 || has(*calls, "handover") || has(*calls, "startSession") {
					t.Errorf("%s: status %q, want %q; modals %d; calls %v", name, s, want, len(m.modals), *calls)
				}
				continue
			}
			if len(m.modals) != 1 || strings.Join(m.modals[0].prompt(80), "") != "take over er from desk?" {
				t.Fatalf("%s: %d modals", name, len(m.modals))
			}
			if has(*calls, "handover") {
				t.Fatalf("%s: handed over before the answer: %v", name, *calls)
			}
			m, cmd = send(t, m, runeKey(c.ans))
			m = settle(t, m, cmd)
			if got := has(*calls, "handover er alice@desk"); got != c.wantTake {
				t.Errorf("%s: handover = %v, want %v: %v", name, got, c.wantTake, *calls)
			}
			if got := has(*calls, "startSession er"); got != c.wantTake {
				t.Errorf("%s: resumed = %v, want %v: %v (%s)", name, got, c.wantTake, *calls, statusOf(m))
			}
		}
	}
}

// A resume whose Graph snapshot shows the Errand, Discussion or Checkup as this actor's, while the
// fresh read under the launch lock shows another Device's claim, never resumes or hands over: no y/N
// was asked, so it refuses in one line with the reading (Spec D6, FR 30).
func TestEnterOnStaleOwnClaimRefusesWhenFreshReadIsForeign(t *testing.T) {
	now := time.Now()
	for _, kind := range []contract.Kind{contract.KindErrand, contract.KindDiscussion, contract.KindCheckup} {
		for _, c := range []struct {
			name, want string
			peers      map[string]peerliveness.Record
		}{
			{"live", "er is claimed by alice@desk (live on desk, record 3m old) — not taken over", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute), Claims: []string{"er"}}}},
			{"unknown", "er is claimed by alice@desk (liveness unknown, record 1h old) — not taken over", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-time.Hour)}}},
			{"nosession", "er is claimed by alice@desk (no session on desk, record 3m old) — press enter again to take over", map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}},
		} {
			name := string(kind) + "/" + c.name
			m, calls := actModel(t)
			m.crew = map[string]contract.Crewmate{"brook": fakeCrew{}, "robin": fakeCrew{}, "chopper": fakeCrew{}}
			oh, op := handoverClaim, readPeers
			t.Cleanup(func() { handoverClaim, readPeers = oh, op })
			readPeers = func() (map[string]peerliveness.Record, error) { return c.peers, nil }
			handoverClaim = func(_ string, b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
				*calls = append(*calls, "handover "+b.ID+" "+holder)
				return graphsync.HandoverWon, nil
			}
			b := bd.Bead{ID: "er", Kind: kind, Status: "in_progress", Assignee: bdtest.Actor, Started: now.Add(-time.Hour), Title: "Mine", Created: epoch}
			m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), b), live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: true, device: "here", peers: c.peers})
			graph(t).Mutate("er", func(b *bd.Bead) { b.Assignee = "alice@desk" })
			m, cmd := at(t, m, "er", enterKey())
			m = settle(t, m, cmd)
			if s := statusOf(m); s != c.want || len(m.modals) != 0 || has(*calls, "handover") || has(*calls, "startSession") {
				t.Errorf("%s: status %q, want %q; modals %d; calls %v", name, s, c.want, len(m.modals), *calls)
			}
		}
	}
}

// A paused foreign idle claim asks one dialog that carries both the take-over question and
// the paused line, not the take-over y/N alone (ADR 0142 §7).
func TestTakeOverDialogCarriesThePausedLine(t *testing.T) {
	t.Cleanup(bd.PinActor("me@here"))
	now := time.Now()
	peers := map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}
	m, _ := actModel(t)
	m.crew = map[string]contract.Crewmate{"brook": fakeCrew{}, "robin": fakeCrew{}, "chopper": fakeCrew{}}
	op := readPeers
	t.Cleanup(func() { readPeers = op })
	readPeers = func() (map[string]peerliveness.Record, error) { return peers, nil }
	b := bd.Bead{ID: "er", Kind: contract.KindErrand, Status: "in_progress", Assignee: "alice@desk", Started: now.Add(-time.Hour),
		Title: "Elsewhere", Created: epoch, Labels: []string{"paused:manual"}}
	m, _ = send(t, m, loadedMsg{beads: append(actionBeads(), b), live: map[string]bool{"live": true}, sessions: actionSessions(), syncRemote: true, device: "here", peers: peers})
	m, cmd := at(t, m, "er", enterKey())
	m = settle(t, m, cmd)
	if len(m.modals) != 1 {
		t.Fatalf("%d modals", len(m.modals))
	}
	body := strings.Join(m.modals[0].prompt(80), "\n")
	if !strings.Contains(body, "take over er from desk?") || !strings.Contains(body, "paused") {
		t.Errorf("body %q lacks the take-over or paused line", body)
	}
}

// An in-progress AFK bead claimed by another actor offers no recover, dead or orphan; x says so
// in a recover-worded holder line and opens no dialog.
func TestXOnAFKClaimHeldElsewhere(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	for _, orphan := range []bool{false, true} {
		g := graphData{orphans: map[string]bool{"b": orphan}}
		other := &bd.Bead{ID: "b", Kind: contract.KindBuild, Status: "in_progress", Assignee: "zz-not-me"}
		if l := g.xLabel(other); l != "" {
			t.Errorf("orphan=%v: xLabel = %q, want none", orphan, l)
		}
		mine := &bd.Bead{ID: "b", Kind: contract.KindBuild, Status: "in_progress", Assignee: "me"}
		if l := g.xLabel(mine); l != "recover" {
			t.Errorf("orphan=%v: own xLabel = %q, want recover", orphan, l)
		}
	}
	m, calls := actModel(t)
	bs := append(actionBeads(), bd.Bead{ID: "ab", Kind: contract.KindBuild, Status: "in_progress", Assignee: "zz-not-me", Title: "Elsewhere", Created: epoch})
	m, _ = send(t, m, loadedMsg{beads: bs, live: map[string]bool{"live": true}, sessions: actionSessions()})
	m, cmd := at(t, m, "ab", runeKey("x"))
	m = settle(t, m, cmd)
	want := "ab is claimed by zz-not-me — not yours to recover; bd unclaim ab --force once zz-not-me is gone"
	if s := statusOf(m); s != want {
		t.Errorf("status = %q, want %q", s, want)
	}
	if has(*calls, "recoverBead") || has(*calls, "assessRecover") || len(m.modals) != 0 {
		t.Errorf("acted on another actor's claim: %v", *calls)
	}
}

// A Draft whose AFK creator another actor holds names the holder, not a recover door.
func TestDraftHintAFKCreatorClaimedElsewhere(t *testing.T) {
	t.Cleanup(bd.PinActor("me"))
	g := graphData{beads: []bd.Bead{{ID: "cr", Title: "cr", Kind: contract.KindBuild, Status: "in_progress", Assignee: "zz-not-me"}}}
	d := &bd.Bead{ID: "d", Status: "deferred", Labels: []string{contract.DraftedBy("cr")}}
	if w := g.draftWhy(d); !strings.Contains(w, "claimed by zz-not-me") || strings.Contains(w, "recover") {
		t.Errorf("draftWhy = %q", w)
	}
}

// handoverRefusal reloads the Graph only when the handover Lost the race; every other
// refusal leaves the snapshot alone, and the Held line carries the lock wait through the TUI door.
func TestHandoverRefusalFlagsReloadOnLostOnly(t *testing.T) {
	now := time.Now()
	peers := map[string]peerliveness.Record{"desk": {Device: "desk", WrittenAt: now.Add(-3 * time.Minute)}}
	b := bd.Bead{ID: "er", Status: "in_progress", Assignee: "alice@desk", Started: now.Add(-time.Hour), Created: epoch}
	oh, op := handoverClaim, readPeers
	t.Cleanup(func() { handoverClaim, readPeers = oh, op })
	readPeers = func() (map[string]peerliveness.Record, error) { return peers, nil }
	for _, c := range []struct {
		out        graphsync.HandoverOutcome
		reload     bool
		wantInLine string
	}{
		{graphsync.HandoverLost, true, "lost the race"},
		{graphsync.HandoverHeld, false, "held sync.lock for 60 s"},
		{graphsync.HandoverNoRemote, false, "no sync remote"},
		{graphsync.HandoverFailed, false, "could not referee"},
	} {
		handoverClaim = func(string, bd.Bead, string) (graphsync.HandoverOutcome, error) {
			return c.out, errors.New("boom")
		}
		msg := handoverRefusal(b)
		if msg == nil || !msg.refused || msg.reload != c.reload || !strings.Contains(msg.err.Error(), c.wantInLine) {
			t.Errorf("outcome %v: got %+v, want refused, reload %v, line containing %q", c.out, msg, c.reload, c.wantInLine)
		}
	}
}
