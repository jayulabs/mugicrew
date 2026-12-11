package main

import (
	"bytes"
	"testing"
	"time"

	"jayulabs.org/mugicrew/worklog"
)

// fixture: zone UTC+2, now Wed 2026-12-09 20:00 local. Rows cover a midnight split, an AFK
// entry, a recovered entry, a still-open entry and a logging-off period.
func timesheetFixture(t *testing.T) {
	zone := time.FixedZone("T", 2*3600)
	oN, oE, oS := worklogNow, worklogEntries, worklogSettings
	t.Cleanup(func() { worklogNow, worklogEntries, worklogSettings = oN, oE, oS })
	worklogNow = func() time.Time { return time.Date(2026, 12, 9, 20, 0, 0, 0, zone) }
	u := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.UTC) }
	row := func(s, k string, at time.Time, mode string) *worklog.Row {
		return &worklog.Row{SessionID: s, Kind: k, At: at, Device: "laptop", Bead: "mc-1", Title: "Do it", Crewmate: "nami", Mode: mode}
	}
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		a := row("a", "closed", u(8, 23, 0), "hitl")
		a.Spans = `[["2026-12-08T21:30:00Z","2026-12-08T22:30:00Z"]]`
		a.HumanAt = `["2026-12-08T21:30:00Z"]`
		af := row("b", "closed", u(9, 3, 0), "afk")
		af.Device = "box"
		rc := row("c", "recovered-close", u(9, 7, 0), "hitl")
		rc.Spans = `[["2026-12-09T06:00:00Z","2026-12-09T06:30:00Z"]]`
		return []worklog.Entry{
			{Opened: row("a", "opened", u(8, 21, 0), "hitl"), Close: a},
			{Opened: func() *worklog.Row { r := row("b", "opened", u(9, 1, 0), "afk"); r.Device = "box"; return r }(), Close: af},
			{Opened: row("c", "opened", u(9, 6, 0), "hitl"), Close: rc},
			{Opened: row("d", "opened", u(9, 10, 0), "hitl")},
		}, nil
	}
	off := false
	on := true
	worklogSettings = func() ([]worklog.Row, error) {
		return []worklog.Row{
			{Kind: "setting", At: u(8, 12, 0), Device: "laptop", Enabled: &off},
			{Kind: "setting", At: u(8, 13, 0), Device: "laptop", Enabled: &on},
		}, nil
	}
}

func runTS(t *testing.T, args ...string) string {
	var out bytes.Buffer
	if err := runWorklog(args, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestWorklogTimesheetText(t *testing.T) {
	timesheetFixture(t)
	// the 21:00Z-23:00Z entry splits at local midnight: 1h on Dec 8 and 1h on Dec 9
	want := "2026-12-08  session 1h0m0s  active 30m0s  afk 0s  laptop\n" +
		"2026-12-09  session 4h0m0s  active 1h0m0s  afk 2h0m0s  box,laptop\n" +
		"logging off  2026-12-08 14:00  to  2026-12-08 15:00  laptop\n"
	if got := runTS(t, "--from", "2026-12-08"); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}

func TestWorklogTimesheetCSV(t *testing.T) {
	timesheetFixture(t)
	want := "type,date,until,session_hours,active_hours,afk_hours,devices\n" +
		"day,2026-12-08,,1.00,0.50,0.00,laptop\n" +
		"day,2026-12-09,,4.00,1.00,2.00,box;laptop\n" +
		"logging-off,2026-12-08T14:00:00+02:00,2026-12-08T15:00:00+02:00,,,,laptop\n"
	if got := runTS(t, "--from", "2026-12-08", "--format", "csv"); got != want {
		t.Errorf("csv:\n%s\nwant:\n%s", got, want)
	}
	wantS := "type,open,close,active_hours,afk_hours,mode,device,bead,title,crewmate,recovered\n" +
		"entry,2026-12-08T23:00:00+02:00,2026-12-09T01:00:00+02:00,1.00,0.00,hitl,laptop,mc-1,Do it,nami,false\n" +
		"entry,2026-12-09T03:00:00+02:00,2026-12-09T05:00:00+02:00,0.00,2.00,afk,box,mc-1,Do it,nami,false\n" +
		"entry,2026-12-09T08:00:00+02:00,2026-12-09T09:00:00+02:00,0.50,0.00,hitl,laptop,mc-1,Do it,nami,true\n" +
		"entry,2026-12-09T12:00:00+02:00,,0.00,0.00,hitl,laptop,mc-1,Do it,nami,false\n" +
		"logging-off,2026-12-08T14:00:00+02:00,2026-12-08T15:00:00+02:00,,,,laptop,,,,\n"
	if got := runTS(t, "--from", "2026-12-08", "--format", "csv", "--sessions"); got != wantS {
		t.Errorf("csv sessions:\n%s\nwant:\n%s", got, wantS)
	}
}

func TestWorklogTimesheetJSON(t *testing.T) {
	timesheetFixture(t)
	got := runTS(t, "--from", "2026-12-09", "--to", "2026-12-09", "--format", "json", "--sessions")
	if !bytes.Contains([]byte(got), []byte(`"spans": [`)) || !bytes.Contains([]byte(got), []byte(`"2026-12-09T06:00:00Z"`)) {
		t.Errorf("json lacks raw spans:\n%s", got)
	}
}

func TestWorklogTimesheetEmptyAndBadFlags(t *testing.T) {
	oE, oS := worklogEntries, worklogSettings
	t.Cleanup(func() { worklogEntries, worklogSettings = oE, oS })
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) { return nil, nil }
	worklogSettings = func() ([]worklog.Row, error) { return nil, nil }
	if got := runTS(t, "--format", "json"); got != "{\n  \"days\": [],\n  \"logging_off\": []\n}\n" {
		t.Errorf("empty json = %q", got)
	}
	if got := runTS(t, "--format", "csv"); got != "type,date,until,session_hours,active_hours,afk_hours,devices\n" {
		t.Errorf("empty csv = %q", got)
	}
	var out bytes.Buffer
	for _, a := range [][]string{{"--format", "xml"}, {"--from", "nope"}, {"--from", "2026-12-09", "--to", "2026-12-01"}} {
		if err := runWorklog(a, &out); err == nil {
			t.Errorf("%v: want an error", a)
		}
	}
}

// A /bg handoff's afk-tail row counts as AFK hours on its HITL entry, never Active.
func TestWorklogTimesheetAfkTail(t *testing.T) {
	timesheetFixture(t)
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		u := func(h int) time.Time { return time.Date(2026, 12, 9, h, 0, 0, 0, time.UTC) }
		r := func(k string, at time.Time) *worklog.Row {
			return &worklog.Row{SessionID: "a", Kind: k, At: at, Device: "laptop", Bead: "mc-1", Mode: "hitl"}
		}
		c, tl := r("closed", u(9)), r("afk-tail", u(12))
		c.Spans = `[["2026-12-09T08:00:00Z","2026-12-09T09:00:00Z"]]`
		tl.AfkSpans = `[["2026-12-09T09:00:00Z","2026-12-09T12:00:00Z"]]`
		return []worklog.Entry{{Opened: r("opened", u(8)), Close: c, Tail: tl}}, nil
	}
	if out := runTS(t, "--format", "json"); !bytes.Contains([]byte(out), []byte(`"afk_hours": "3.00"`)) {
		t.Errorf("json lacks the tail: %s", out)
	}
	if out := runTS(t); !bytes.Contains([]byte(out), []byte("active 1h0m0s  afk 3h0m0s")) {
		t.Errorf("text: %s", out)
	}
}

// An entry crossing local midnight names its Device on every day it has time on.
func TestWorklogTimesheetDeviceOnEachDayACrossingEntryTouches(t *testing.T) {
	timesheetFixture(t)
	u := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		r := func(k string, at time.Time) *worklog.Row {
			return &worklog.Row{SessionID: "x", Kind: k, At: at, Device: "desk", Mode: "hitl"}
		}
		return []worklog.Entry{{Opened: r("opened", u(8, 21)), Close: r("closed", u(8, 23))}}, nil
	}
	worklogSettings = func() ([]worklog.Row, error) { return nil, nil }
	want := "type,date,until,session_hours,active_hours,afk_hours,devices\n" +
		"day,2026-12-08,,1.00,0.00,0.00,desk\n" +
		"day,2026-12-09,,1.00,0.00,0.00,desk\n"
	if got := runTS(t, "--from", "2026-12-08", "--format", "csv"); got != want {
		t.Errorf("csv:\n%s\nwant:\n%s", got, want)
	}
}

// Concurrent HITL sessions' overlapping spans give the day's union on the clock, not their sum;
// each entry keeps its own active time.
func TestWorklogTimesheetOverlappingSpansGiveTheUnion(t *testing.T) {
	timesheetFixture(t)
	worklogEntries = func(_, _ time.Time) ([]worklog.Entry, error) {
		u := func(h, m int) time.Time { return time.Date(2026, 12, 9, h, m, 0, 0, time.UTC) }
		mk := func(id string, openH, closeH int, spans string) worklog.Entry {
			r := func(k string, at time.Time) *worklog.Row {
				return &worklog.Row{SessionID: id, Kind: k, At: at, Device: "laptop", Bead: "mc-1", Mode: "hitl"}
			}
			c := r("closed", u(closeH, 0))
			c.Spans = spans
			return worklog.Entry{Opened: r("opened", u(openH, 0)), Close: c}
		}
		return []worklog.Entry{
			mk("a", 9, 10, `[["2026-12-09T09:00:00Z","2026-12-09T10:00:00Z"]]`),
			mk("b", 9, 11, `[["2026-12-09T09:30:00Z","2026-12-09T10:30:00Z"]]`),
		}, nil
	}
	if out := runTS(t); !bytes.Contains([]byte(out), []byte("session 2h0m0s  active 1h30m0s")) {
		t.Errorf("text: %s", out)
	}
	if out := runTS(t, "--format", "csv", "--sessions"); !bytes.Contains([]byte(out), []byte(",1.00,0.00,hitl")) {
		t.Errorf("per-entry active changed: %s", out)
	}
}
