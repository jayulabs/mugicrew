package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"jayulabs.org/mugicrew/worklog"
)

// worklogEntries and worklogSettings are the Work log reads, seams for the verb's tests.
var (
	worklogEntries  = worklog.Entries
	worklogSettings = worklog.Settings
)

// worklogNow is the verb's clock and zone, a seam for its tests.
var worklogNow = time.Now

const worklogUsage = "usage: mugicrew worklog [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--sessions] [--format text|csv|json]"

const dateLayout = "2006-01-02"

// runWorklog is `mugicrew worklog` (Spec D10): the Work log as a timesheet. The range is
// local dates (--to inclusive), default the current local week, converted to UTC for the read;
// all Devices' synced rows are read. Default view is per-day totals; --sessions is one line
// per entry; both list the logging-off periods. A missing table reads as an empty log.
func runWorklog(argv []string, w io.Writer) error {
	fs := flag.NewFlagSet("worklog", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	sessions := fs.Bool("sessions", false, "one line per entry")
	format := fs.String("format", "text", "text, csv or json")
	fromS := fs.String("from", "", "first local date")
	toS := fs.String("to", "", "last local date, inclusive")
	if err := fs.Parse(argv); err != nil || fs.NArg() != 0 {
		return errors.New(worklogUsage)
	}
	if *format != "text" && *format != "csv" && *format != "json" {
		return fmt.Errorf("worklog: unknown --format %q (text, csv or json)", *format)
	}
	now := worklogNow()
	loc := now.Location()
	from, to := weekOf(now)
	if *fromS != "" || *toS != "" {
		var err error
		if *fromS != "" {
			if from, err = time.ParseInLocation(dateLayout, *fromS, loc); err != nil {
				return fmt.Errorf("worklog: --from %q is not a YYYY-MM-DD date", *fromS)
			}
			to = from.AddDate(0, 0, 1)
			if now.After(to) { // --from alone reads through today
				y, m, d := now.Date()
				to = time.Date(y, m, d, 0, 0, 0, 0, loc).AddDate(0, 0, 1)
			}
		}
		if *toS != "" {
			last, err := time.ParseInLocation(dateLayout, *toS, loc)
			if err != nil {
				return fmt.Errorf("worklog: --to %q is not a YYYY-MM-DD date", *toS)
			}
			if *fromS == "" {
				from, _ = weekOf(last)
			}
			to = last.AddDate(0, 0, 1)
		}
		if !to.After(from) {
			return errors.New("worklog: --to is before --from")
		}
	}
	entries, err := worklogEntries(from, to)
	if err != nil {
		return err
	}
	settings, err := worklogSettings()
	if err != nil {
		return err
	}
	view := timesheet{loc: loc, from: from, to: to}
	for _, e := range entries {
		row, err := newEntryRow(e, loc)
		if err != nil {
			return err
		}
		view.entries = append(view.entries, row)
	}
	view.off = worklog.OffPeriods(settings, from, earlier(to, now))
	view.days = view.perDay()
	return view.print(w, *format, *sessions)
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// weekOf is the local week containing t: Monday 00:00 to the next Monday 00:00.
func weekOf(t time.Time) (from, to time.Time) {
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	from = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	return from, from.AddDate(0, 0, 7)
}

// activeTime is the entry's Active time, summed from its close row's spans: "-" for an
// entry with no spans to sum (open, AFK, or no transcript).
func activeTime(e worklog.Entry) string {
	if e.Close == nil || e.Close.Spans == "" {
		return "-"
	}
	var sum time.Duration
	spans, _ := worklog.ParseSpans(e.Close.Spans) // newEntryRow has already refused a damaged row
	for _, s := range spans {
		sum += s.End.Sub(s.Start)
	}
	return sum.Round(time.Minute).String()
}

// identityRow is the row an entry's mode, Device, bead and crewmate are read from: its opened row,
// else its close (an open outside the log), else its afk-tail (both earlier writes failed).
func identityRow(e worklog.Entry) *worklog.Row {
	switch {
	case e.Opened != nil:
		return e.Opened
	case e.Close != nil:
		return e.Close
	}
	return e.Tail
}

// sessionLine is one entry as: open, close ("-" while open), active time, mode, Device, bead id and
// title, crewmate; times local to loc.
func sessionLine(e worklog.Entry, loc *time.Location, afk time.Duration) string {
	const layout = "2006-01-02 15:04"
	o := identityRow(e)
	open, closed := "-", "-"
	if e.Opened != nil {
		open = e.Opened.At.In(loc).Format(layout)
	}
	if e.Close != nil {
		closed = e.Close.At.In(loc).Format(layout)
	}
	mark := ""
	if e.Close != nil && e.Close.Kind == worklog.KindRecoveredClose {
		mark = " (recovered)"
	}
	act := activeTime(e)
	if afk > 0 { // AFK time (an AFK entry, or a /bg tail) reads beside the Active time
		act += " +" + afk.Round(time.Minute).String() + " afk"
	}
	return fmt.Sprintf("%s  %s%s  %s  %s  %s  %s %s  %s", open, closed, mark, act, o.Mode, o.Device, o.Bead, o.Title, o.Crewmate)
}

type timesheet struct {
	loc      *time.Location
	from, to time.Time
	entries  []entryRow
	days     []dayRow
	off      []worklog.Off
}

// entryRow is one entry digested for printing and export.
type entryRow struct {
	Open, Close                    *time.Time
	Mode, Device, Bead, Title      string
	Crewmate                       string
	Recovered                      bool
	active, afk                    []worklog.Span // the Active and AFK intervals
	tail                           []worklog.Span // the /bg AFK tail, credited to tailDevice
	tailDevice                     string
	session                        []worklog.Span // the open-to-close span; empty while open
	Spans, AfkSpans, HumanAt       json.RawMessage
	ActiveTime, AfkTime, SpanTotal time.Duration
	line                           string
}

func newEntryRow(e worklog.Entry, loc *time.Location) (entryRow, error) {
	o := identityRow(e)
	r := entryRow{Mode: o.Mode, Device: o.Device, Bead: o.Bead, Title: o.Title, Crewmate: o.Crewmate}
	if e.Opened != nil {
		t := e.Opened.At
		r.Open = &t
	}
	if e.Close != nil {
		t := e.Close.At
		r.Close = &t
		r.Recovered = e.Close.Kind == worklog.KindRecoveredClose
		r.Spans, r.HumanAt = raw(e.Close.Spans), raw(e.Close.HumanAt)
		var err error
		if r.active, err = worklog.ParseSpans(e.Close.Spans); err != nil {
			return entryRow{}, fmt.Errorf("worklog: session %s: %w", o.SessionID, err)
		}
		if r.Open != nil {
			r.session = []worklog.Span{{Start: *r.Open, End: *r.Close}}
			if r.Mode == worklog.ModeAfk { // an AFK entry's whole span is AFK, never Active
				r.afk, r.active = r.session, nil
			}
		}
	}
	if e.Tail != nil { // the /bg handoff's AFK tail: AFK hours, never Active
		r.AfkSpans = raw(e.Tail.AfkSpans)
		var err error
		if r.tail, err = worklog.ParseSpans(e.Tail.AfkSpans); err != nil {
			return entryRow{}, fmt.Errorf("worklog: session %s: %w", o.SessionID, err)
		}
		r.tailDevice = e.Tail.Device // the row names its own Device
	}
	r.ActiveTime, r.AfkTime, r.SpanTotal = total(r.active), total(r.afk)+total(r.tail), total(r.session)
	r.line = sessionLine(e, loc, r.AfkTime)
	return r, nil
}

func raw(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

func total(spans []worklog.Span) (d time.Duration) {
	for _, s := range spans {
		d += s.End.Sub(s.Start)
	}
	return d
}

// mergeSpans returns the union of spans as sorted, non-overlapping spans.
func mergeSpans(spans []worklog.Span) []worklog.Span {
	s := slices.Clone(spans)
	slices.SortFunc(s, func(a, b worklog.Span) int { return a.Start.Compare(b.Start) })
	var out []worklog.Span
	for _, x := range s {
		if n := len(out); n > 0 && !x.Start.After(out[n-1].End) {
			if x.End.After(out[n-1].End) {
				out[n-1].End = x.End
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

// dayRow is one local day's totals.
type dayRow struct {
	Date                 string
	Session, Active, AFK time.Duration
	Devices              []string
	ActiveSpans          [][2]string    // the day's Active spans, UTC
	sessionIv, activeIv  []worklog.Span // the day's chunks, merged into Session and Active
}

// perDay totals the entries per local day, splitting each interval at local midnight and
// keeping the days inside [from, to).
func (t *timesheet) perDay() []dayRow {
	days := map[string]*dayRow{}
	get := func(d string) *dayRow {
		if days[d] == nil {
			days[d] = &dayRow{Date: d}
		}
		return days[d]
	}
	add := func(dev string, spans []worklog.Span, pick func(*dayRow) *time.Duration, union func(*dayRow) *[]worklog.Span, spansOut bool) {
		for _, s := range spans {
			for _, c := range t.splitDays(s) {
				r := get(c.day)
				if !slices.Contains(r.Devices, dev) { // every day a chunk lands on names the Device
					r.Devices = append(r.Devices, dev)
				}
				if union != nil { // concurrent sessions overlap: the day gets the clock's union, not the sum
					*union(r) = append(*union(r), c.span)
				} else {
					*pick(r) += c.span.End.Sub(c.span.Start)
				}
				if spansOut {
					r.ActiveSpans = append(r.ActiveSpans, [2]string{c.span.Start.UTC().Format(time.RFC3339), c.span.End.UTC().Format(time.RFC3339)})
				}
			}
		}
	}
	for _, e := range t.entries {
		add(e.Device, e.session, nil, func(r *dayRow) *[]worklog.Span { return &r.sessionIv }, false)
		add(e.Device, e.active, nil, func(r *dayRow) *[]worklog.Span { return &r.activeIv }, true)
		add(e.Device, e.afk, func(r *dayRow) *time.Duration { return &r.AFK }, nil, false) // AFK is crew time: summed
		add(e.tailDevice, e.tail, func(r *dayRow) *time.Duration { return &r.AFK }, nil, false)
		start := e.Open
		if start == nil {
			start = e.Close
		}
		if start == nil || start.Before(t.from) || !start.Before(t.to) { // the day it began, when known and in range
			continue
		}
		r := get(start.In(t.loc).Format(dateLayout))
		if !slices.Contains(r.Devices, e.Device) {
			r.Devices = append(r.Devices, e.Device)
		}
	}
	var out []dayRow
	for _, r := range days {
		slices.Sort(r.Devices)
		r.Session, r.Active = total(mergeSpans(r.sessionIv)), total(mergeSpans(r.activeIv))
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b dayRow) int { return strings.Compare(a.Date, b.Date) })
	return out
}

type dayChunk struct {
	day  string
	span worklog.Span
}

// splitDays cuts s at each local midnight, clipped to [from, to).
func (t *timesheet) splitDays(s worklog.Span) []dayChunk {
	start, end := s.Start, s.End
	if start.Before(t.from) {
		start = t.from
	}
	if end.After(t.to) {
		end = t.to
	}
	var out []dayChunk
	for start.Before(end) {
		y, m, d := start.In(t.loc).Date()
		next := time.Date(y, m, d, 0, 0, 0, 0, t.loc).AddDate(0, 0, 1)
		cut := earlier(next, end)
		out = append(out, dayChunk{time.Date(y, m, d, 0, 0, 0, 0, t.loc).Format(dateLayout), worklog.Span{Start: start, End: cut}})
		start = cut
	}
	return out
}

func (t *timesheet) print(w io.Writer, format string, sessions bool) error {
	switch format {
	case "json":
		return t.printJSON(w, sessions)
	case "csv":
		return t.printCSV(w, sessions)
	}
	if sessions {
		for _, e := range t.entries {
			fmt.Fprintln(w, e.line)
		}
	} else {
		for _, d := range t.days {
			fmt.Fprintf(w, "%s  session %s  active %s  afk %s  %s\n", d.Date, dur(d.Session), dur(d.Active), dur(d.AFK), strings.Join(d.Devices, ","))
		}
	}
	for _, o := range t.off {
		fmt.Fprintf(w, "logging off  %s  to  %s  %s\n", o.Start.In(t.loc).Format("2006-01-02 15:04"), o.End.In(t.loc).Format("2006-01-02 15:04"), o.Device)
	}
	return nil
}

func dur(d time.Duration) string { return d.Round(time.Minute).String() }

func hours(d time.Duration) string { return fmt.Sprintf("%.2f", d.Hours()) }

func (t *timesheet) local(ts *time.Time) string {
	if ts == nil {
		return ""
	}
	return ts.In(t.loc).Format(time.RFC3339)
}

// printCSV writes one header and its rows, hours as decimals, times local RFC 3339; the
// logging-off periods follow as rows of type logging-off. In the default view those share the
// day rows' columns: "date" holds a period's start and "until" its end, so a day row's
// "until" is empty by design.
func (t *timesheet) printCSV(w io.Writer, sessions bool) error {
	cw := csv.NewWriter(w)
	if sessions {
		cw.Write([]string{"type", "open", "close", "active_hours", "afk_hours", "mode", "device", "bead", "title", "crewmate", "recovered"})
		for _, e := range t.entries {
			cw.Write([]string{"entry", t.local(e.Open), t.local(e.Close), hours(e.ActiveTime), hours(e.AfkTime), e.Mode, e.Device, e.Bead, e.Title, e.Crewmate, fmt.Sprint(e.Recovered)})
		}
		for _, o := range t.off {
			cw.Write([]string{"logging-off", o.Start.In(t.loc).Format(time.RFC3339), o.End.In(t.loc).Format(time.RFC3339), "", "", "", o.Device, "", "", "", ""})
		}
	} else {
		cw.Write([]string{"type", "date", "until", "session_hours", "active_hours", "afk_hours", "devices"})
		for _, d := range t.days {
			cw.Write([]string{"day", d.Date, "", hours(d.Session), hours(d.Active), hours(d.AFK), strings.Join(d.Devices, ";")})
		}
		for _, o := range t.off {
			cw.Write([]string{"logging-off", o.Start.In(t.loc).Format(time.RFC3339), o.End.In(t.loc).Format(time.RFC3339), "", "", "", o.Device})
		}
	}
	cw.Flush()
	return cw.Error()
}

type jsonEntry struct {
	Open        string          `json:"open,omitempty"`
	Close       string          `json:"close,omitempty"`
	ActiveHours string          `json:"active_hours"`
	AfkHours    string          `json:"afk_hours"`
	Mode        string          `json:"mode"`
	Device      string          `json:"device"`
	Bead        string          `json:"bead"`
	Title       string          `json:"title"`
	Crewmate    string          `json:"crewmate"`
	Recovered   bool            `json:"recovered"`
	Spans       json.RawMessage `json:"spans"`
	AfkSpans    json.RawMessage `json:"afk_spans"`
	HumanAt     json.RawMessage `json:"human_at"`
}

type jsonDay struct {
	Date         string      `json:"date"`
	SessionHours string      `json:"session_hours"`
	ActiveHours  string      `json:"active_hours"`
	AfkHours     string      `json:"afk_hours"`
	Devices      []string    `json:"devices"`
	ActiveSpans  [][2]string `json:"spans"`
}

type jsonOff struct {
	Device string `json:"device"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// printJSON writes one object: days (default view) or entries (--sessions) with the raw
// spans, and logging_off; times local RFC 3339 except the raw spans, which stay UTC.
func (t *timesheet) printJSON(w io.Writer, sessions bool) error {
	out := map[string]any{}
	off := []jsonOff{}
	for _, o := range t.off {
		off = append(off, jsonOff{o.Device, o.Start.In(t.loc).Format(time.RFC3339), o.End.In(t.loc).Format(time.RFC3339)})
	}
	out["logging_off"] = off
	if sessions {
		es := []jsonEntry{}
		for _, e := range t.entries {
			es = append(es, jsonEntry{t.local(e.Open), t.local(e.Close), hours(e.ActiveTime), hours(e.AfkTime), e.Mode, e.Device, e.Bead, e.Title, e.Crewmate, e.Recovered, e.Spans, e.AfkSpans, e.HumanAt})
		}
		out["entries"] = es
	} else {
		ds := []jsonDay{}
		for _, d := range t.days {
			ds = append(ds, jsonDay{d.Date, hours(d.Session), hours(d.Active), hours(d.AFK), append([]string{}, d.Devices...), append([][2]string{}, d.ActiveSpans...)})
		}
		out["days"] = ds
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
