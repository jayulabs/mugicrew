package main

import (
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/history"
)

func stubHistory(t *testing.T, now time.Time, copies []history.Copy, rec *history.Record) {
	t.Helper()
	oc, or, on, od := doctorHistoryCopies, doctorHistoryRecord, doctorNow, doctorHistoryDir
	t.Cleanup(func() { doctorHistoryCopies, doctorHistoryRecord, doctorNow, doctorHistoryDir = oc, or, on, od })
	doctorNow = func() time.Time { return now }
	doctorHistoryDir = func() (string, error) { return "/common/mugicrew", nil }
	doctorHistoryCopies = func(string, string) ([]history.Copy, error) { return copies, nil }
	doctorHistoryRecord = func(string) (history.Record, bool) {
		if rec == nil {
			return history.Record{}, false
		}
		return *rec, true
	}
}

func daysAgo(now time.Time, d int) time.Time { return now.Add(-time.Duration(d) * 24 * time.Hour) }

func TestHistoryWindowRow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	root := t.TempDir() // no config: the default 30 d window
	cases := []struct {
		name   string
		ages   []int
		status status
		has    []string
		not    []string
	}{
		{"within", []int{34, 31}, stOK, []string{"30 d window", "live 34 d", "backup relay 31 d"}, []string{"(due)"}},
		{"due at 2x", []int{61, 31}, stOK, []string{"live 61 d 0.8 GB (due)"}, []string{"overdue"}},
		{"due, not yet overdue", []int{67, 31}, stOK, []string{"live 67 d 0.8 GB (due)"}, []string{"overdue"}},
		{"overdue names the copy", []int{40, 68}, stWarn, []string{"backup relay 68 d 0.7 GB (due)", "overdue: backup relay"}, []string{"overdue: live"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			copies := []history.Copy{{Name: "live", Oldest: daysAgo(now, c.ages[0]), Bytes: 8e8}, {Name: "backup relay", Oldest: daysAgo(now, c.ages[1]), Bytes: 7e8}}
			stubHistory(t, now, copies, nil)
			r := historyWindowRowOf(root, "/b", "/m", now)
			if r.status != c.status {
				t.Fatalf("status %v, want %v: %s", r.status, c.status, r.detail)
			}
			for _, s := range c.has {
				if !strings.Contains(r.detail, s) {
					t.Errorf("detail %q lacks %q", r.detail, s)
				}
			}
			for _, s := range c.not {
				if strings.Contains(r.detail, s) {
					t.Errorf("detail %q has %q", r.detail, s)
				}
			}
		})
	}
}

func TestHistoryWindowRowNeverFails(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	stubHistory(t, now, []history.Copy{{Name: "live", Oldest: daysAgo(now, 900)}}, nil)
	r := historyWindowRowOf(t.TempDir(), "/b", "/m", now)
	if r.status != stWarn {
		t.Fatalf("status %v, want warn", r.status)
	}
	if r.fix.safe != nil || !needsFix(r) {
		t.Errorf("doctor fix must never run the verb: safe %v", r.fix.safe)
	}
}

func TestHistoryBoundingRow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		rec    *history.Record
		status status
		has    string
	}{
		{"none yet", nil, stOK, "no Bounding recorded"},
		{"ok", &history.Record{At: now, OK: true}, stOK, "last Bounded"},
		{"warn", &history.Record{At: now, Step: "migrate", Err: "boom"}, stWarn, "migrate: boom"},
		{"fail on set-aside", &history.Record{At: now, Step: "swap", Err: "boom", SetAside: "/b/history-aside"}, stFail, "/b/history-aside"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubHistory(t, now, nil, c.rec)
			r := historyBoundingRowOf("/b", "/m")
			if r.status != c.status || !strings.Contains(r.detail, c.has) {
				t.Fatalf("got %v %q, want %v with %q", r.status, r.detail, c.status, c.has)
			}
			if r.fix.safe != nil {
				t.Errorf("a history fix must be manual, got safe %v", r.fix.safe)
			}
			if c.status == stFail && !strings.Contains(strings.Join(r.fix.steps, "\n"), "/b/history-aside") {
				t.Errorf("fix does not name the set-aside path: %v", r.fix.steps)
			}
		})
	}
	t.Run("a later success clears a warn", func(t *testing.T) {
		stubHistory(t, now, nil, &history.Record{At: now.Add(time.Hour), OK: true})
		if r := historyBoundingRowOf("/b", "/m"); r.status != stOK {
			t.Fatalf("status %v", r.status)
		}
	})
}

func TestHistoryRowsSkip(t *testing.T) {
	for _, why := range []string{"needs the backup remote", "needs a server bd store"} {
		rows := historySkipRows(why)
		if len(rows) != 2 || rows[0].name != historyWindowRow || rows[1].name != historyBoundingRow {
			t.Fatalf("rows %v", rows)
		}
		for _, r := range rows {
			if r.status != stSkip || r.detail != why {
				t.Errorf("row %q: %v %q", r.name, r.status, r.detail)
			}
		}
	}
	old, oldMismatch := historySeen, bdServerMismatch
	t.Cleanup(func() { historySeen, bdServerMismatch = old, oldMismatch })
	bdServerMismatch = false
	historySeen = historyInput{why: "needs a server bd store"}
	if rows := checkHistory("/w"); len(rows) != 2 || rows[0].status != stSkip || rows[0].detail != "needs a server bd store" {
		t.Fatalf("checkHistory with no store: %v", rows)
	}
}
