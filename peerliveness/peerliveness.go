// Package peerliveness reads another Device's claim's liveness from its holder's
// Liveness record (ADR 0485 §2): the reader every surface shares, and the one the
// sibling expiry Signal calls, which may act on NoSession alone. The writer is
// package liveclaims, through graphsync.
package peerliveness

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
)

// FreshFor is how old a record may be and still count: twice the 7.5 min worst record age
// while any timer runs (the interval plus the 150 s skip), on the reader's clock.
const FreshFor = 15 * time.Minute

// ReleaseAfter is how long a claim must have read "no session" on its holder's own clock
// before another Device's loop may release it (Spec D1, D4): one figure, no config knob.
const ReleaseAfter = 15 * time.Minute

// State is a claim's reading.
type State int

const (
	// Unknown: the record is stale, absent, older than the claim, or the assignee names no Device.
	Unknown State = iota
	// Live: the holder's fresh record lists the claim.
	Live
	// NoSession: the holder's fresh record, newer than the claim's started_at, omits it.
	NoSession
)

// Record is one Device's published Liveness record.
type Record struct {
	Device    string
	WrittenAt time.Time // the holder's clock, UTC
	Claims    []string  // ids of its claims that read live there
	// DeadSince is, per in_progress claim that did not read live there, when it first did not,
	// on the holder's clock. An older binary's row, or a malformed value, leaves it empty.
	DeadSince map[string]time.Time
}

// Due is whether b, a claim read NoSession from rec, has had no session for ReleaseAfter,
// and for how long: WrittenAt less its dead since, both on the holder's clock. A claim with
// no entry is "not yet" (a mixed-version pair never releases early).
func Due(b bd.Bead, rec Record, now time.Time) (bool, time.Duration) {
	res := Reading(b, map[string]Record{rec.Device: rec}, now)
	if res.State != NoSession || res.Device != rec.Device {
		return false, 0
	}
	since, ok := rec.DeadSince[b.ID]
	if !ok || since.IsZero() {
		return false, 0
	}
	d := rec.WrittenAt.Sub(since)
	return d >= ReleaseAfter, d
}

// Result is a claim's reading, its holder Device and the record's age.
type Result struct {
	State  State
	Device string        // "" when the assignee names no Device
	Age    time.Duration // the record's age; meaningful only when HasRecord
	// HasRecord is whether the holder's record was found.
	HasRecord bool
}

// Reading judges b, a claim another Device may hold, against records (by Device name) at now.
// A claim still in_progress never reads "released": only the bead's status says that.
func Reading(b bd.Bead, records map[string]Record, now time.Time) Result {
	_, dev, ok := strings.Cut(b.Assignee, "@")
	if !ok || dev == "" {
		return Result{}
	}
	rec, ok := records[dev]
	if !ok {
		return Result{Device: dev}
	}
	age := max(now.Sub(rec.WrittenAt), 0)
	r := Result{Device: dev, Age: age, HasRecord: true}
	if now.Sub(rec.WrittenAt) > FreshFor {
		return r
	}
	for _, id := range rec.Claims {
		if id == b.ID {
			r.State = Live
			return r
		}
	}
	if !b.Started.IsZero() && rec.WrittenAt.After(b.Started) {
		r.State = NoSession
	}
	return r
}

// Text is the reading's wording: live on <device>, record <age> old; no session on
// <device>, record <age> old; liveness unknown, record <age> old (liveness unknown, no
// record when absent).
func (r Result) Text() string {
	var s string
	switch r.State {
	case Live:
		s = "live on " + r.Device
	case NoSession:
		s = "no session on " + r.Device
	default:
		s = "liveness unknown"
	}
	switch {
	case r.HasRecord:
		return s + ", record " + age(r.Age) + " old"
	case r.Device != "":
		return s + ", no record"
	}
	return s
}

// Age is d at its coarsest whole unit: 45s, 3m, 2h, 4d.
func Age(d time.Duration) string { return age(d) }

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// query is a seam a test replaces.
var query = bd.SQLRows

// Read is every Device's record, by Device name, in one SELECT. A graph whose table was
// never created has no records. A row it cannot parse is skipped.
func Read() (map[string]Record, error) {
	rows, err := query("SELECT device, CAST(written_at AS CHAR), CAST(claims AS CHAR), CAST(dead_since AS CHAR) FROM mugicrew_liveness")
	if err != nil && strings.Contains(err.Error(), "dead_since") {
		// The table predates the column: no Device has written a dead since yet.
		rows, err = query("SELECT device, CAST(written_at AS CHAR), CAST(claims AS CHAR) FROM mugicrew_liveness")
	}
	if err != nil {
		if strings.Contains(err.Error(), "mugicrew_liveness") && strings.Contains(strings.ToLower(err.Error()), "not found") {
			return map[string]Record{}, nil
		}
		return nil, fmt.Errorf("peerliveness: %w", err)
	}
	out := make(map[string]Record, len(rows))
	for _, r := range rows {
		if len(r) < 3 {
			continue
		}
		at := bd.ParseSQLTime(r[1])
		var claims []string
		if at.IsZero() || json.Unmarshal([]byte(r[2]), &claims) != nil {
			continue
		}
		var dead map[string]time.Time
		if len(r) > 3 {
			dead = ParseDeadSince(r[3])
		}
		out[r[0]] = Record{Device: r[0], WrittenAt: at, Claims: claims, DeadSince: dead}
	}
	return out, nil
}

// ParseDeadSince is a dead_since column value as claim id to time; NULL, empty or malformed
// is empty, never an error, and an unparseable entry is dropped.
func ParseDeadSince(raw string) map[string]time.Time {
	var m map[string]string
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	out := map[string]time.Time{}
	for id, v := range m {
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			out[id] = t.UTC()
		}
	}
	return out
}

// ReleaseDoors is, for a Signal or Initiative whose claim reads no session, the doors that
// release it in place of bd unclaim --force (Spec mc-wuaek.26 D5): "x releases it from
// <device>, or mugicrew recover <id>". "" for any other reading or kind.
func ReleaseDoors(b bd.Bead, res Result) string {
	if res.State != NoSession || (b.Kind != contract.KindSignal && b.Kind != contract.KindInitiative) {
		return ""
	}
	return "x releases it from " + res.Device + ", or mugicrew recover " + b.ID
}
