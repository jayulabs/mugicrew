package worklog

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// Span is one Active span: a stretch the human was present, UTC.
type Span struct{ Start, End time.Time }

// Cut derives a session's Active spans (Spec D6). A span opens at a human timestamp and
// extends through each later event (a human timestamp or any activity) until a stretch
// longer than gap passes with no new human timestamp; it closes at the last event before
// that stretch. A stretch of exactly gap does not end it. Every span is clamped to
// [open, close], and one clamped to nothing is dropped. Inputs need not be sorted.
func Cut(open, close time.Time, human, activity []time.Time, gap time.Duration) []Span {
	type ev struct {
		t     time.Time
		human bool
	}
	var evs []ev
	for _, t := range human {
		evs = append(evs, ev{t, true})
	}
	for _, t := range activity {
		evs = append(evs, ev{t, false})
	}
	slices.SortStableFunc(evs, func(a, b ev) int { return a.t.Compare(b.t) })
	var out []Span
	var cur *Span
	flush := func() {
		if cur == nil {
			return
		}
		s := Span{later(cur.Start, open), earlier(cur.End, close)}
		if !s.End.Before(s.Start) {
			out = append(out, s)
		}
		cur = nil
	}
	for _, e := range evs {
		if cur != nil && e.t.Sub(cur.End) > gap {
			flush()
		}
		switch {
		case cur != nil:
			cur.End = e.t
		case e.human:
			cur = &Span{e.t, e.t}
		}
	}
	flush()
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

const jsonTime = "2006-01-02T15:04:05.999999999Z"

// SpansJSON is spans as the column's JSON: [[start, end], ...], UTC.
func SpansJSON(spans []Span) string {
	out := make([][2]string, 0, len(spans))
	for _, s := range spans {
		out = append(out, [2]string{s.Start.UTC().Format(jsonTime), s.End.UTC().Format(jsonTime)})
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// TimesJSON is ts as the human_at column's JSON: ["time", ...], UTC.
func TimesJSON(ts []time.Time) string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.UTC().Format(jsonTime))
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ParseSpans reads a spans column back; "" is no spans. Unreadable JSON is an error, not
// no spans: this is an evidence record, and a damaged row must not read as 0 active hours.
func ParseSpans(s string) ([]Span, error) {
	if s == "" {
		return nil, nil
	}
	var raw [][2]time.Time
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, fmt.Errorf("worklog: unreadable spans %q: %w", s, err)
	}
	out := make([]Span, 0, len(raw))
	for _, p := range raw {
		out = append(out, Span{p[0], p[1]})
	}
	return out, nil
}
