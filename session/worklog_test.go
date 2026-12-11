package session

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/eventlog/eventlogtest"
	"jayulabs.org/mugicrew/internal/isolate"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/worklog"
)

// stubWorklog turns the setting on (or off) and records the rows hitl-run inserts.
func stubWorklog(t *testing.T, on bool, insertErr error) *[]worklog.Row {
	t.Helper()
	oe, oi, oc, on_, ot, og, ol := worklogEnabled, worklogInsert, worklogContext, worklogNow, worklogTimes, worklogIdleGap, worklogLastSetting
	oea, ott := worklogEnabledAt, worklogTitle
	ou, om, onx := worklogUsed, worklogMarkUsed, worklogNext
	oor, osn := worklogOrphans, worklogSessions
	t.Cleanup(func() {
		worklogNext = onx
		worklogOrphans, worklogSessions = oor, osn
		worklogEnabled, worklogInsert, worklogContext, worklogNow, worklogTimes, worklogIdleGap, worklogLastSetting = oe, oi, oc, on_, ot, og, ol
		worklogUsed, worklogMarkUsed = ou, om
		worklogEnabledAt, worklogTitle = oea, ott
	})
	worklogNext = func(string, time.Time) (time.Time, bool, error) { return time.Time{}, false, nil }
	// HitlRun's recovery sweep never leaves the seams: no orphans, no sessions (a test that
	// exercises the sweep sets its own).
	worklogOrphans = func(string) ([]worklog.Row, error) { return nil, nil }
	worklogSessions = func() (map[string]Info, error) { return nil, nil }
	worklogUsed = func() bool { return true } // a Device that has written before; the marker is never the repo's
	worklogMarkUsed = func() {}
	worklogTimes = func(string) (h, a []time.Time, ok bool) { return nil, nil, false }
	worklogIdleGap = func() time.Duration { return 15 * time.Minute }
	worklogLastSetting = func(string) (bool, error) { return on, nil } // the setting is already recorded
	seenMu.Lock()
	worklogSeen = nil
	seenMu.Unlock()
	var rows []worklog.Row
	worklogEnabled = func() bool { return on }
	worklogEnabledAt = func(string) bool { return on }
	worklogTitle = func(bead string) string { return "Title of " + bead }
	worklogInsert = func(r worklog.Row) error { rows = append(rows, r); return insertErr }
	worklogContext = func(bead string) (string, string, string) { return "ws-root", "laptop", "Title of " + bead }
	tick := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	worklogNow = func() time.Time { tick = tick.Add(time.Minute); return tick }
	return &rows
}

func kinds(rows []worklog.Row) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Kind)
	}
	return out
}

// With [worklog] on, each hitl-run leaves an opened and a closed row under one fresh key,
// on every exit path it survives; the exit status is the agent's.
func TestHitlRunWritesWorklogRows(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	empty := filepath.Join(t.TempDir(), "gone")
	for _, tc := range []struct {
		name   string
		agent  error
		args   []string
		rc     int
		agentR bool
	}{
		{"clean exit", nil, nil, 0, true},
		{"failed exit", exec.Command("sh", "-c", "exit 3").Run(), nil, 3, true},
		{"early failure", nil, []string{"--argv-file=" + empty}, 1, false},
		{"bad env file", nil, []string{"--env-file=" + empty, argvArg(t, "claude")}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := stubWorklog(t, true, nil)
			runAgent = func([]string, <-chan struct{}) error { return tc.agent }
			args := append([]string{"--bead=grl.1", "--crewmate=nami", "--session=claude-1", "--worktree=/tmp/mugicrew-wt-x/wt"}, tc.args...)
			if tc.args == nil {
				args = append(args, argvArg(t, "claude"))
			}
			if rc := HitlRun(args, meter(t)); rc != tc.rc {
				t.Fatalf("rc = %d, want %d", rc, tc.rc)
			}
			if got := kinds(*rows); !slices.Equal(got, []string{"opened", "closed"}) {
				t.Fatalf("rows = %v, want opened, closed", got)
			}
			o, c := (*rows)[0], (*rows)[1]
			if o.SessionID == "" || o.SessionID != c.SessionID {
				t.Errorf("keys %q, %q: want one fresh key", o.SessionID, c.SessionID)
			}
			if o.Bead != "grl.1" || o.Title != "Title of grl.1" || o.Crewmate != "nami" || o.ClaudeSession != "claude-1" ||
				o.Device != "laptop" || o.Workspace != "ws-root" || o.Mode != "hitl" {
				t.Errorf("opened = %+v", o)
			}
			if !c.At.After(o.At) || o.Spans != "" {
				t.Errorf("at: opened %v closed %v, spans %q", o.At, c.At, o.Spans)
			}
		})
	}
}

// A resume is its own entry; two runs never share a key.
func TestHitlRunWorklogKeysAreFresh(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return nil }
	rows := stubWorklog(t, true, nil)
	for _, extra := range []string{"--bead=grl.1", "--resume"} {
		HitlRun([]string{"--bead=grl.1", extra, "--session=s", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}, meter(t))
	}
	if len(*rows) != 4 || (*rows)[0].SessionID == (*rows)[2].SessionID {
		t.Errorf("rows = %+v: want four rows under two keys", *rows)
	}
}

// Setting off: no rows.
func TestHitlRunWritesNoWorklogRowsWhenOff(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return nil }
	rows := stubWorklog(t, false, nil)
	HitlRun([]string{"--bead=grl.1", "--session=s", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}, meter(t))
	if len(*rows) != 0 {
		t.Errorf("rows = %+v, want none", *rows)
	}
}

// A drop (hangup) still ends in a closed row.
func TestHitlRunWorklogClosesOnDrop(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return exec.Command("sh", "-c", "kill -HUP $$").Run() }
	rows := stubWorklog(t, true, nil)
	if rc := HitlRun([]string{"--bead=grl.1", "--session=s", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}, meter(t)); rc != 129 {
		t.Fatalf("rc = %d", rc)
	}
	if got := kinds(*rows); !slices.Equal(got, []string{"opened", "closed"}) {
		t.Errorf("rows = %v", got)
	}
}

// A write failure records worklog.failed and never changes the exit status.
func TestHitlRunWorklogFailureKeepsExitStatus(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return nil }
	stubWorklog(t, true, errors.New("dolt is down"))
	capt := eventlogtest.Capture(t)
	if rc := HitlRun([]string{"--bead=grl.1", "--session=s", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}, meter(t)); rc != 0 {
		t.Errorf("rc = %d, want 0", rc)
	}
	failed := 0
	for _, n := range eventlogtest.Names(*capt) {
		if n == "worklog.failed" {
			failed++
		}
	}
	if failed != 2 {
		t.Errorf("worklog.failed ×%d, want 2 (opened, closed)", failed)
	}
}

// An AFK session writes opened and closed rows with mode afk, keyed by the pre-assigned
// session id, with no spans.
func TestBeginAfkWorklogWritesRows(t *testing.T) {
	rows := stubWorklog(t, true, nil)
	closeRow := BeginAfkWorklog([]any{"bead", "b.1", "parent", "p", "crewmate", "zoro"}, "sess-9")
	closeRow()
	if got := kinds(*rows); !slices.Equal(got, []string{"opened", "closed"}) {
		t.Fatalf("rows = %v", got)
	}
	for _, r := range *rows {
		if r.SessionID != "sess-9" || r.ClaudeSession != "sess-9" || r.Mode != "afk" || r.Bead != "b.1" ||
			r.Crewmate != "zoro" || r.Device != "laptop" || r.Workspace != "ws-root" || r.Spans != "" || r.AfkSpans != "" || r.HumanAt != "" {
			t.Errorf("row = %+v", r)
		}
	}
}

func TestBeginAfkWorklogOffWritesNothing(t *testing.T) {
	rows := stubWorklog(t, false, nil)
	BeginAfkWorklog([]any{"bead", "b.1"}, "s")()
	if len(*rows) != 0 {
		t.Errorf("rows = %+v", *rows)
	}
}

func TestBeginAfkWorklogFailureIsNotFatal(t *testing.T) {
	stubWorklog(t, true, errors.New("dolt is down"))
	BeginAfkWorklog([]any{"bead", "b.1"}, "s")() // must not panic or return an error
}

// The closed row carries the transcript's Active spans, its raw human times and the gap
// they were cut with; the launch prompt (not in the human list) opens no span. Without a
// transcript the entry keeps its open and close and no spans.
func TestHitlRunClosedRowCarriesActiveSpans(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return nil }
	args := func() []string {
		return []string{"--bead=grl.1", "--crewmate=nami", "--session=claude-1", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}
	}
	t.Run("with a transcript", func(t *testing.T) {
		rows := stubWorklog(t, true, nil) // opened 10:01, closed 10:02
		m := func(s, sec int) time.Time {
			return time.Date(2026, 12, 9, 10, 1, sec, 0, time.UTC).Add(time.Duration(s) * time.Second)
		}
		worklogTimes = func(id string) ([]time.Time, []time.Time, bool) {
			if id != "claude-1" {
				t.Errorf("transcript of %q, want the claude session", id)
			}
			// the launch prompt at 10:01:00 is activity, not human
			return []time.Time{m(0, 10), m(0, 20)}, []time.Time{m(0, 0), m(0, 12), m(0, 30), m(0, 50)}, true
		}
		HitlRun(args(), meter(t))
		c := (*rows)[1]
		want := `[["2026-12-09T10:01:10Z","2026-12-09T10:01:50Z"]]`
		if c.Spans != want || c.HumanAt != `["2026-12-09T10:01:10Z","2026-12-09T10:01:20Z"]` || c.IdleGapS == nil || *c.IdleGapS != 900 {
			t.Errorf("closed = spans %s, human_at %s, idle_gap_s %v; want spans %s", c.Spans, c.HumanAt, c.IdleGapS, want)
		}
		if (*rows)[0].Spans != "" || (*rows)[0].HumanAt != "" {
			t.Errorf("opened carries spans: %+v", (*rows)[0])
		}
	})
	t.Run("without a transcript", func(t *testing.T) {
		rows := stubWorklog(t, true, nil)
		HitlRun(args(), meter(t))
		c := (*rows)[1]
		if len(*rows) != 2 || c.Spans != "" || c.HumanAt != "" || c.IdleGapS != nil || !c.At.After((*rows)[0].At) {
			t.Errorf("rows = %+v", *rows)
		}
	})
}

// A changed effective value writes exactly one setting row; an unchanged one writes none.
func TestRecordWorklogSetting(t *testing.T) {
	for _, tc := range []struct {
		name      string
		now, last bool
		want      int
	}{
		{"turned on", true, false, 1},
		{"turned off", false, true, 1},
		{"still on", true, true, 0},
		{"still off", false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := stubWorklog(t, tc.now, nil)
			worklogLastSetting = func(string) (bool, error) { return tc.last, nil }
			RecordWorklogSetting()
			if len(*rows) != tc.want {
				t.Fatalf("rows %v, want %d", kinds(*rows), tc.want)
			}
			if tc.want == 1 {
				r := (*rows)[0]
				if r.Kind != worklog.KindSetting || r.Device != "laptop" || r.SessionID == "" || r.Enabled == nil || *r.Enabled != tc.now || r.At.IsZero() {
					t.Errorf("row %+v", r)
				}
			}
		})
	}
}

// A hand edit seen at a hitl-run start is recorded before the entry's opened row.
func TestHitlRunStartRecordsChangedSetting(t *testing.T) {
	rows := stubWorklog(t, true, nil)
	worklogLastSetting = func(string) (bool, error) { return false, nil }
	beginWorklog("grl.1", "c1", "nami")
	if got := kinds(*rows); !slices.Equal(got, []string{worklog.KindSetting, worklog.KindOpened}) {
		t.Errorf("kinds %v", got)
	}
}

// A failed setting write warns and returns; it is never the caller's failure.
func TestRecordWorklogSettingFailureIsQuiet(t *testing.T) {
	stubWorklog(t, true, errors.New("boom"))
	worklogLastSetting = func(string) (bool, error) { return false, nil }
	RecordWorklogSetting()
}

// The sweep closes this Device's dead-session orphans from their transcripts, spares live
// ones, and a second sweep writes nothing more.
func TestRecoverWorklog(t *testing.T) {
	rows := stubWorklog(t, false, nil) // logging off: the sweep still runs
	oo, os_ := worklogOrphans, worklogSessions
	defer func() { worklogOrphans, worklogSessions = oo, os_ }()
	open := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	last := open.Add(40 * time.Minute)
	orphans := []worklog.Row{
		{SessionID: "dead", Kind: worklog.KindOpened, At: open, Device: "laptop", Bead: "b1", ClaudeSession: "c1", Mode: worklog.ModeHitl},
		{SessionID: "gone", Kind: worklog.KindOpened, At: open, Device: "laptop", Bead: "b2", ClaudeSession: "c2", Mode: worklog.ModeHitl},
		{SessionID: "live", Kind: worklog.KindOpened, At: open, Device: "laptop", Bead: "b3", ClaudeSession: "c3", Mode: worklog.ModeHitl},
	}
	worklogOrphans = func(dev string) ([]worklog.Row, error) {
		if dev != "laptop" {
			return nil, nil
		}
		var out []worklog.Row
		for _, o := range orphans {
			closed := false
			for _, r := range *rows {
				closed = closed || r.SessionID == o.SessionID
			}
			if !closed {
				out = append(out, o)
			}
		}
		return out, nil
	}
	worklogSessions = func() (map[string]Info, error) { return map[string]Info{"b3": {State: Alive}}, nil }
	worklogTimes = func(id string) (h, a []time.Time, ok bool) {
		if id != "c1" {
			return nil, nil, false
		}
		return []time.Time{open.Add(time.Minute)}, []time.Time{open.Add(time.Minute), last, open.Add(10 * time.Minute)}, true
	}
	RecoverWorklog()
	RecoverWorklog()
	if len(*rows) != 2 {
		t.Fatalf("rows = %+v, want two recovered-close", *rows)
	}
	d, g := (*rows)[0], (*rows)[1]
	if d.SessionID != "dead" || d.Kind != worklog.KindRecoveredClose || !d.At.Equal(last) || d.Spans == "" || d.HumanAt == "" || d.IdleGapS == nil {
		t.Errorf("dead = %+v", d)
	}
	if g.SessionID != "gone" || !g.At.Equal(open) || g.Spans != "" {
		t.Errorf("no transcript = %+v", g)
	}
}

// The /bg follower's afk-tail row: under the entry key, span [exited, end], end clamped to
// exited; none with the setting off or no key.
func TestRecordAfkTail(t *testing.T) {
	ex := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	c := AfkTailCtx{Root: "/repo", Workspace: "ws-root", Device: "laptop"}
	rows := stubWorklog(t, true, nil)
	RecordAfkTail(c, "key", "mc-1", "nami", "c1", ex, ex.Add(2*time.Hour))
	RecordAfkTail(c, "key2", "mc-1", "nami", "c1", ex, ex.Add(-time.Hour))
	if len(*rows) != 2 {
		t.Fatalf("rows = %+v", *rows)
	}
	r := (*rows)[0]
	if r.SessionID != "key" || r.Kind != worklog.KindAfkTail || r.Mode != worklog.ModeHitl || r.Device != "laptop" ||
		!r.At.Equal(ex.Add(2*time.Hour)) || r.AfkSpans != worklog.SpansJSON([]worklog.Span{{Start: ex, End: ex.Add(2 * time.Hour)}}) {
		t.Errorf("row = %+v", r)
	}
	if c := (*rows)[1]; !c.At.Equal(ex) || c.AfkSpans != worklog.SpansJSON([]worklog.Span{{Start: ex, End: ex}}) {
		t.Errorf("clamped = %+v", c)
	}
	off := stubWorklog(t, false, nil)
	RecordAfkTail(c, "key", "mc-1", "nami", "c1", ex, ex.Add(time.Hour))
	if len(*off) != 0 {
		t.Errorf("off wrote %+v", *off)
	}
}

// An AFK orphan has no pane: it is left alone while its session is in flight and
// recovered once it is not.
func TestRecoverWorklogAfkLiveness(t *testing.T) {
	rows := stubWorklog(t, false, nil)
	oo, os_, oa := worklogOrphans, worklogSessions, worklogAfkLive
	defer func() { worklogOrphans, worklogSessions, worklogAfkLive = oo, os_, oa }()
	open := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	worklogOrphans = func(string) ([]worklog.Row, error) {
		return []worklog.Row{
			{SessionID: "flying", Kind: worklog.KindOpened, At: open, Device: "laptop", Bead: "b1", Mode: worklog.ModeAfk},
			{SessionID: "dead", Kind: worklog.KindOpened, At: open, Device: "laptop", Bead: "b2", Mode: worklog.ModeAfk},
		}, nil
	}
	worklogSessions = func() (map[string]Info, error) { return map[string]Info{}, nil }
	worklogAfkLive = func(id, _ string) bool { return id == "flying" }
	RecoverWorklog()
	if len(*rows) != 1 || (*rows)[0].SessionID != "dead" || (*rows)[0].Kind != worklog.KindRecoveredClose {
		t.Fatalf("rows = %+v, want only dead recovered", *rows)
	}
}

// A session this process opened is live until its close func runs.
func TestAfkLiveTracksInFlightSession(t *testing.T) {
	stubWorklog(t, true, nil)
	closeRow := BeginAfkWorklog([]any{"bead", "b.1"}, "sess-live")
	if !afkLive("sess-live", "b.1") {
		t.Fatal("in-flight session not live")
	}
	closeRow()
	afkMu.Lock()
	defer afkMu.Unlock()
	if afkRunning["sess-live"] {
		t.Fatal("closed session still registered")
	}
}

// A run-now host holds the effort's hold from another process, whatever the loop lock says:
// its AFK orphan is left alone until the hold is gone, then recovered.
func TestAfkLiveFollowsEffortHold(t *testing.T) {
	t.Setenv("BEADS_DIR", t.TempDir())
	if afkLive("s1", "mc-x.1") {
		t.Fatal("no hold, not running here: want dead")
	}
	h, err := liveness.Acquire("mc-x.1")
	if err != nil {
		t.Fatal(err)
	}
	if !afkLive("s1", "mc-x.1") {
		t.Error("held effort judged dead")
	}
	if afkLive("s1", "mc-x.2") {
		t.Error("another bead's hold spares this one")
	}
	h.Release()
	if afkLive("s1", "mc-x.1") {
		t.Error("released effort still live")
	}
}

// Off, on a Device that never wrote a row: no graph read, no row, no warning.
func TestWorklogOffAndNeverUsedReadsNoGraph(t *testing.T) {
	rows := stubWorklog(t, false, nil)
	worklogUsed = func() bool { return false }
	oo := worklogOrphans
	t.Cleanup(func() { worklogOrphans = oo })
	boom := errors.New("dolt unreachable")
	worklogLastSetting = func(string) (bool, error) { t.Error("setting read"); return false, boom }
	worklogOrphans = func(string) ([]worklog.Row, error) { t.Error("orphans read"); return nil, boom }
	worklogContext = func(string) (string, string, string) { t.Error("context read"); return "", "", "" }
	if err := SyncWorklogSetting(); err != nil {
		t.Error(err)
	}
	RecoverWorklog()
	if len(*rows) != 0 {
		t.Errorf("rows %v", kinds(*rows))
	}
}

// The first write leaves the marker, so a later off still sweeps and records.
func TestWorklogFirstWriteMarksDeviceUsed(t *testing.T) {
	stubWorklog(t, true, nil)
	marked := false
	worklogMarkUsed = func() { marked = true }
	worklogLastSetting = func(string) (bool, error) { return false, nil }
	if err := SyncWorklogSetting(); err != nil || !marked {
		t.Errorf("err %v, marked %v", err, marked)
	}
}

// SyncWorklogSetting returns a failed write for the TUI's status line and prints nothing.
func TestSyncWorklogSettingReturnsFailure(t *testing.T) {
	stubWorklog(t, true, errors.New("boom"))
	worklogLastSetting = func(string) (bool, error) { return false, nil }
	if err := SyncWorklogSetting(); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

// A resumed session's earlier human stamps stay out of this entry's human_at.
func TestHitlRunHumanAtIsClampedToTheEntry(t *testing.T) {
	origRun, origRemove := runAgent, removeWorktree
	defer func() { runAgent, removeWorktree = origRun, origRemove }()
	stubDrafts(t, nil, "grl.1")
	removeWorktree = func(string) error { return nil }
	runAgent = func([]string, <-chan struct{}) error { return nil }
	rows := stubWorklog(t, true, nil) // opened 10:01, closed 10:02
	m := func(h, min, sec int) time.Time { return time.Date(2026, 12, 9, h, min, sec, 0, time.UTC) }
	worklogTimes = func(string) ([]time.Time, []time.Time, bool) {
		return []time.Time{m(8, 0, 0), m(10, 1, 10), m(11, 0, 0)}, []time.Time{m(8, 0, 0), m(10, 1, 12)}, true
	}
	HitlRun([]string{"--bead=grl.1", "--crewmate=nami", "--session=claude-1", "--worktree=/tmp/mugicrew-wt-x/wt", argvArg(t, "claude")}, meter(t))
	if got := (*rows)[1].HumanAt; got != `["2026-12-09T10:01:10Z"]` {
		t.Errorf("human_at = %s", got)
	}
}

// A run killed hard and then resumed on the same claude session: the sweep's recovered-close
// for the dead run ends before the resumed run opened, and holds none of its times.
func TestRecoverWorklogBoundedByResumedRun(t *testing.T) {
	rows := stubWorklog(t, true, nil)
	oo, os_ := worklogOrphans, worklogSessions
	defer func() { worklogOrphans, worklogSessions = oo, os_ }()
	open1 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	open2 := open1.Add(2 * time.Hour)
	worklogOrphans = func(string) ([]worklog.Row, error) {
		return []worklog.Row{{SessionID: "run1", Kind: worklog.KindOpened, At: open1, Device: "laptop", Bead: "b1", ClaudeSession: "c1", Mode: worklog.ModeHitl}}, nil
	}
	worklogSessions = func() (map[string]Info, error) { return nil, nil }
	worklogNext = func(cs string, after time.Time) (time.Time, bool, error) {
		if cs != "c1" || !after.Equal(open1) {
			t.Errorf("next asked %q after %v", cs, after)
		}
		return open2, true, nil
	}
	end1 := open1.Add(20 * time.Minute)
	h1, h2 := open1.Add(time.Minute), open2.Add(time.Minute)
	worklogTimes = func(string) (h, a []time.Time, ok bool) {
		return []time.Time{h1, h2}, []time.Time{h1, end1, h2, open2.Add(30 * time.Minute)}, true
	}
	RecoverWorklog()
	var rc *worklog.Row
	for i := range *rows {
		if (*rows)[i].Kind == worklog.KindRecoveredClose {
			rc = &(*rows)[i]
		}
	}
	if rc == nil || !rc.At.Equal(end1) {
		t.Fatalf("recovered-close = %+v, want at %v", rc, end1)
	}
	if rc.HumanAt != worklog.TimesJSON([]time.Time{h1}) {
		t.Errorf("human_at = %q, want only run 1's", rc.HumanAt)
	}
	spans, _ := worklog.ParseSpans(rc.Spans)
	for _, sp := range spans {
		if sp.End.After(open2) {
			t.Errorf("span %v runs into run 2", sp)
		}
	}
}

// The follower's cwd is a removed worktree: with the root on its context, the enabled read,
// the Workspace and the Device all come from it, and a setting off at that moment writes nothing.
func TestRecordAfkTailFromRemovedCwd(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".mugicrew"), 0o755)
	toml := filepath.Join(root, ".mugicrew", "config.toml")
	isolate.Dirs(t)
	rows := stubWorklog(t, false, nil)
	worklogEnabledAt = func(r string) bool { return worklog.EnabledSetting(r).On } // the real read
	worklogEnabled = func() bool { t.Error("read the cwd's setting"); return false }
	gone := filepath.Join(t.TempDir(), "wt")
	os.Mkdir(gone, 0o755)
	t.Chdir(gone)
	os.Remove(gone)
	ex := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	c := AfkTailCtx{Root: root, Workspace: "ws-9", Device: "box"}

	os.WriteFile(toml, []byte("[worklog]\nenabled = true\n"), 0o644)
	RecordAfkTail(c, "key", "mc-1", "nami", "c1", ex, ex.Add(time.Hour))
	if len(*rows) != 1 || (*rows)[0].Workspace != "ws-9" || (*rows)[0].Device != "box" || (*rows)[0].Kind != worklog.KindAfkTail {
		t.Fatalf("rows = %+v", *rows)
	}
	os.WriteFile(toml, []byte("[worklog]\nenabled = false\n"), 0o644)
	RecordAfkTail(c, "key2", "mc-1", "nami", "c1", ex, ex.Add(time.Hour))
	if len(*rows) != 1 {
		t.Errorf("off wrote %+v", *rows)
	}
}

// The follower names its graph; it never exports it to the process env.
func TestRecordAfkTailNamesGraphWithoutSetenv(t *testing.T) {
	isolate.Dirs(t)
	t.Setenv("BEADS_DIR", "/ambient")
	rows := stubWorklog(t, true, nil)
	var gotDir, titleDir string
	oia, ota := worklogInsertAt, worklogTitleAt
	t.Cleanup(func() { worklogInsertAt, worklogTitleAt = oia, ota })
	worklogInsertAt = func(dir string, r worklog.Row) error { gotDir = dir; *rows = append(*rows, r); return nil }
	worklogTitleAt = func(dir, bead string) string { titleDir = dir; return "T" }
	ex := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	RecordAfkTail(AfkTailCtx{Root: "/repo", Device: "d", BeadsDir: "/graph"}, "k", "mc-1", "n", "c", ex, ex.Add(time.Hour))
	if gotDir != "/graph" || titleDir != "/graph" || len(*rows) != 1 || (*rows)[0].Title != "T" {
		t.Errorf("dirs %q %q rows %+v", gotDir, titleDir, *rows)
	}
	if os.Getenv("BEADS_DIR") != "/ambient" {
		t.Errorf("BEADS_DIR mutated to %q", os.Getenv("BEADS_DIR"))
	}
}

// The tick sweeps at most once per cadence.
func TestRecoverWorklogOnTickThrottles(t *testing.T) {
	stubWorklog(t, false, nil)
	n := 0
	worklogUsed = func() bool { n++; return false } // the sweep's first read
	lastTickSweep = time.Time{}
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	worklogNow = func() time.Time { return now }
	RecoverWorklogOnTick()
	RecoverWorklogOnTick()
	now = now.Add(worklogTickEvery)
	RecoverWorklogOnTick()
	if n != 2 {
		t.Errorf("swept %d times, want 2", n)
	}
}

// A failed afk-tail write is recorded on the ctx's logger (the follower's event log), not
// only the default one (FR 26).
func TestRecordAfkTailFailureUsesCtxLogger(t *testing.T) {
	ex := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	stubWorklog(t, true, errors.New("sql-server down"))
	var buf bytes.Buffer
	c := AfkTailCtx{Root: "/repo", Device: "laptop", Log: slog.New(slog.NewJSONHandler(&buf, nil))}
	RecordAfkTail(c, "key", "mc-1", "nami", "c1", ex, ex.Add(time.Hour))
	out := buf.String()
	if !strings.Contains(out, `"msg":"worklog.failed"`) || !strings.Contains(out, `"kind":"afk-tail"`) {
		t.Errorf("ctx logger got %q", out)
	}
}
