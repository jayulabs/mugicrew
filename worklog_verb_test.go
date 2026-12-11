package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/worklog"
)

func noSettings(t *testing.T) {
	o := worklogSettings
	t.Cleanup(func() { worklogSettings = o })
	worklogSettings = func() ([]worklog.Row, error) { return nil, nil }
}

func TestWorklogSessionsLines(t *testing.T) {
	noSettings(t)
	zone := time.FixedZone("T", 2*3600)
	oNow, oEntries := worklogNow, worklogEntries
	t.Cleanup(func() { worklogNow, worklogEntries = oNow, oEntries })
	worklogNow = func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, zone) } // a Wednesday
	withSpans := func(r *worklog.Row, s string) *worklog.Row { r.Spans = s; return r }
	var gotFrom, gotTo time.Time
	worklogEntries = func(from, to time.Time) ([]worklog.Entry, error) {
		gotFrom, gotTo = from, to
		o := func(s, k string, h int, mode string) *worklog.Row {
			return &worklog.Row{SessionID: s, Kind: k, At: time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC), Device: "laptop", Bead: "mc-1", Title: "Do it", Crewmate: "nami", Mode: mode}
		}
		return []worklog.Entry{
			{Opened: o("a", "opened", 8, "hitl"), Close: withSpans(o("a", "closed", 9, "hitl"), `[["2026-12-09T08:05:00Z","2026-12-09T08:35:00Z"],["2026-12-09T08:40:00Z","2026-12-09T09:00:00Z"]]`)},
			{Opened: o("b", "opened", 10, "hitl")},
			{Opened: o("c", "opened", 6, "hitl"), Close: o("c", "recovered-close", 7, "hitl")},
		}, nil
	}
	var out bytes.Buffer
	if err := runWorklog([]string{"--sessions"}, &out); err != nil {
		t.Fatal(err)
	}
	want := "2026-12-09 10:00  2026-12-09 11:00  50m0s  hitl  laptop  mc-1 Do it  nami\n" +
		"2026-12-09 12:00  -  -  hitl  laptop  mc-1 Do it  nami\n" +
		"2026-12-09 08:00  2026-12-09 09:00 (recovered)  -  hitl  laptop  mc-1 Do it  nami\n"
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
	if !gotFrom.Equal(time.Date(2026, 12, 7, 0, 0, 0, 0, zone)) || !gotTo.Equal(time.Date(2026, 12, 14, 0, 0, 0, 0, zone)) {
		t.Errorf("range = %v .. %v, want the local Monday week", gotFrom, gotTo)
	}
}

// A missing table is an empty log: no lines, no error.
func TestWorklogSessionsEmpty(t *testing.T) {
	noSettings(t)
	oEntries := worklogEntries
	t.Cleanup(func() { worklogEntries = oEntries })
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) { return nil, nil }
	var out bytes.Buffer
	if err := runWorklog([]string{"--sessions"}, &out); err != nil || out.Len() != 0 {
		t.Errorf("out %q, err %v", out.String(), err)
	}
	if err := runWorklog([]string{"--bogus"}, &out); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("bad flag: %v", err)
	}
}

// An AFK entry reads as mode afk and carries no active time: the line has no active figure at all.
func TestWorklogSessionsShowsAfkEntry(t *testing.T) {
	noSettings(t)
	oEntries := worklogEntries
	t.Cleanup(func() { worklogEntries = oEntries })
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		at := func(k string, h int) *worklog.Row {
			return &worklog.Row{SessionID: "s", Kind: k, At: time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC), Device: "box", Bead: "mc-2", Title: "Build", Crewmate: "franky", Mode: "afk", AfkSpans: `[["a","b"]]`}
		}
		return []worklog.Entry{{Opened: at("opened", 8), Close: at("closed", 9)}}, nil
	}
	var out bytes.Buffer
	if err := runWorklog([]string{"--sessions"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  afk  box  ") || strings.Contains(strings.ToLower(out.String()), "active") {
		t.Errorf("output: %q", out.String())
	}
}

// A /bg AFK tail that crosses midnight into the requested week credits its in-range part to the
// later day's AFK hours, though the entry itself closed before the range.
func TestWorklogPerDayCreditsTailPastClose(t *testing.T) {
	noSettings(t)
	oNow, oEntries := worklogNow, worklogEntries
	t.Cleanup(func() { worklogNow, worklogEntries = oNow, oEntries })
	worklogNow = func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) } // a Monday
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		r := func(k string, d, h, m int) *worklog.Row {
			return &worklog.Row{SessionID: "s", Kind: k, At: time.Date(2026, 12, d, h, m, 0, 0, time.UTC), Device: "laptop", Bead: "mc-1", Mode: "hitl"}
		}
		tail := r("afk-tail", 14, 1, 0)
		tail.AfkSpans = `[["2026-12-13T23:30:00Z","2026-12-14T01:00:00Z"]]`
		return []worklog.Entry{{Opened: r("opened", 13, 22, 0), Close: r("closed", 13, 23, 30), Tail: tail}}, nil
	}
	var out bytes.Buffer
	if err := runWorklog(nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "2026-12-14  session 0s  active 0s  afk 1h0m0s") {
		t.Errorf("Monday lacks the tail's hour of AFK time:\n%s", out.String())
	}
}

// An entry whose opened and closed writes both failed keeps only its afk-tail row: the verb reads
// its identity from that row, prints no open and no close, and counts the tail as AFK hours.
func TestWorklogTailOnlyEntry(t *testing.T) {
	noSettings(t)
	oEntries := worklogEntries
	t.Cleanup(func() { worklogEntries = oEntries })
	tail := &worklog.Row{SessionID: "s", Kind: worklog.KindAfkTail, At: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), Device: "box", Bead: "mc-2", Title: "Build", Crewmate: "franky", Mode: "afk", AfkSpans: `[["2026-12-09T08:00:00Z","2026-12-09T09:00:00Z"]]`}
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) { return []worklog.Entry{{Tail: tail}}, nil }
	var out bytes.Buffer
	if err := runWorklog([]string{"--sessions"}, &out); err != nil {
		t.Fatal(err)
	}
	if want := "-  -  - +1h0m0s afk  afk  box  mc-2 Build  franky\n"; out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
	if r, err := newEntryRow(worklog.Entry{Tail: tail}, time.UTC); err != nil || r.AfkTime != time.Hour || r.Bead != "mc-2" {
		t.Errorf("row: afk %v, bead %q", r.AfkTime, r.Bead)
	}
	if err := runWorklog(nil, &out); err != nil {
		t.Fatal(err)
	}
}

// A /bg tail's AFK time shows on the text line and is credited to the tail row's own Device.
func TestWorklogTailCreditedToItsDeviceAndShown(t *testing.T) {
	noSettings(t)
	oEntries := worklogEntries
	t.Cleanup(func() { worklogEntries = oEntries })
	h := func(n int) time.Time { return time.Date(2026, 12, 9, n, 0, 0, 0, time.UTC) }
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		base := worklog.Row{SessionID: "s", Bead: "mc-2", Mode: "hitl", Device: "laptop"}
		o, c, tail := base, base, base
		o.Kind, o.At = "opened", h(8)
		c.Kind, c.At = "closed", h(9)
		tail.Kind, tail.At, tail.Device = "afk-tail", h(11), "box"
		tail.AfkSpans = `[["2026-12-09T09:00:00Z","2026-12-09T11:00:00Z"]]`
		return []worklog.Entry{{Opened: &o, Close: &c, Tail: &tail}}, nil
	}
	var out bytes.Buffer
	if err := runWorklog([]string{"--sessions"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "+2h0m0s afk") {
		t.Errorf("no AFK on the text line: %q", out.String())
	}
	var js bytes.Buffer
	if err := runWorklog([]string{"--format", "json"}, &js); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js.String(), `"box"`) {
		t.Errorf("tail's Device not credited: %s", js.String())
	}
}

// A damaged spans column is refused with the session named, not shown as 0 active hours.
func TestWorklogDamagedSpansRefused(t *testing.T) {
	noSettings(t)
	oEntries := worklogEntries
	t.Cleanup(func() { worklogEntries = oEntries })
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	cl := &worklog.Row{SessionID: "s9", Kind: worklog.KindClosed, At: at, Device: "box", Mode: "hitl", Spans: `[[oops`}
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) { return []worklog.Entry{{Close: cl}}, nil }
	var out bytes.Buffer
	if err := runWorklog(nil, &out); err == nil || !strings.Contains(err.Error(), "s9") {
		t.Errorf("err = %v, want one naming the session", err)
	}
}
