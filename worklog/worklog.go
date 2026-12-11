// Package worklog owns mugicrew_worklog, the Work log's insert-only table in the Bead
// Graph (ADR 0478 (mugicrew-the-work-log-is-its-own-insert-only-table…), Spec D1). Every
// other consumer goes through it; none writes SQL against the table. There is no update
// or delete path: rows are inserted, each committed alone.
package worklog

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"jayulabs.org/mugicrew/backup"
)

// The row kinds (Spec D3).
const (
	KindOpened         = "opened"
	KindClosed         = "closed"
	KindRecoveredClose = "recovered-close"
	KindAfkTail        = "afk-tail"
	KindSetting        = "setting"
)

// Modes of an entry.
const (
	ModeHitl = "hitl"
	ModeAfk  = "afk"
)

// DDL is the table's one frozen shape (Spec D1): never edited once shipped, every Device's
// writer runs it before its first insert. A later shape change is an additive nullable ALTER.
const DDL = `CREATE TABLE IF NOT EXISTS mugicrew_worklog (
  session_id varchar(64)  NOT NULL,
  kind       varchar(24)  NOT NULL,
  at         datetime(6)  NOT NULL,
  device     varchar(128) NOT NULL,
  workspace  varchar(255) NOT NULL DEFAULT '',
  bead       varchar(64)  NOT NULL DEFAULT '',
  title      varchar(512) NOT NULL DEFAULT '',
  crewmate   varchar(64)  NOT NULL DEFAULT '',
  claude_session varchar(64) NOT NULL DEFAULT '',
  mode       varchar(8)   NOT NULL DEFAULT 'hitl',
  spans      json,
  afk_spans  json,
  human_at   json,
  idle_gap_s int,
  enabled    boolean,
  PRIMARY KEY (session_id, kind)
)`

// Row is one row of the table. Spans, AfkSpans and HumanAt are raw JSON ("" is NULL);
// IdleGapS and Enabled are nil for NULL.
type Row struct {
	SessionID, Kind string
	At              time.Time // UTC wall clock
	Device          string
	Workspace       string
	Bead, Title     string
	Crewmate        string
	ClaudeSession   string
	Mode            string
	Spans           string
	AfkSpans        string
	HumanAt         string
	IdleGapS        *int
	Enabled         *bool
}

// Entry is one session's rows assembled at read time (Spec D3): its open, and its close
// (closed, else recovered-close); a nil Close is still open or awaiting the sweep. Tail is
// the /bg follower's afk-tail row, whose AfkSpans are the entry's AFK tail (nil: none).
type Entry struct {
	Opened *Row
	Close  *Row
	Tail   *Row
}

// sql runs one SQL text against the graph's sql-server, returning its CSV. A var so the
// package is testable without a server; the default is the way mugicrew reaches the graph
// elsewhere (backup.SQL, over the dolt client: one text, one connection).
var sql = func(q string) (string, error) { return backup.SQL(os.Getenv("BEADS_DIR"), q) }

const timeLayout = "2006-01-02 15:04:05.000000"

func quote(s string) string { return backup.Quote(s) }

func nullable(s string) string {
	if s == "" {
		return "NULL"
	}
	return quote(s)
}

// Ensure creates the table if it is absent; idempotent.
func Ensure() error {
	_, err := sql(DDL)
	return err
}

// insertSQL is r's insert, naming every column it sets.
func insertSQL(r Row) string {
	idle, enabled := "NULL", "NULL"
	if r.IdleGapS != nil {
		idle = strconv.Itoa(*r.IdleGapS)
	}
	if r.Enabled != nil {
		enabled = strconv.FormatBool(*r.Enabled)
	}
	// An empty Mode takes the column default: a setting row has no mode, and naming one would
	// only put noise in the record.
	mode := "DEFAULT"
	if r.Mode != "" {
		mode = quote(r.Mode)
	}
	return "INSERT INTO mugicrew_worklog (session_id, kind, at, device, workspace, bead, title, crewmate, claude_session, mode, spans, afk_spans, human_at, idle_gap_s, enabled) VALUES (" +
		strings.Join([]string{
			quote(r.SessionID), quote(r.Kind), quote(r.At.UTC().Format(timeLayout)), quote(r.Device), quote(r.Workspace),
			quote(r.Bead), quote(r.Title), quote(r.Crewmate), quote(r.ClaudeSession), mode,
			nullable(r.Spans), nullable(r.AfkSpans), nullable(r.HumanAt), idle, enabled,
		}, ", ") + ")"
}

// Insert writes r and commits it alone, on one connection: the ensure-table, the insert,
// DOLT_ADD of the table, then DOLT_COMMIT 'worklog: <kind> <session>'. A row whose
// (session_id, kind) exists is refused, not overwritten, and nothing is committed.
func Insert(r Row) error { return insertVia(sql, r) }

// InsertAt is Insert against the graph at beadsDir rather than the ambient BEADS_DIR, for a
// caller (the /bg follower) that holds its graph as a value and mutates no process env.
func InsertAt(beadsDir string, r Row) error {
	return insertVia(func(q string) (string, error) { return backup.SQL(beadsDir, q) }, r)
}

func insertVia(run func(string) (string, error), r Row) error {
	if r.SessionID == "" || r.Device == "" {
		return errors.New("worklog: a row needs a session id and a device")
	}
	switch r.Kind {
	case KindOpened, KindClosed, KindRecoveredClose, KindAfkTail, KindSetting:
	default:
		return fmt.Errorf("worklog: unknown row kind %q", r.Kind)
	}
	q := DDL + "; " + insertSQL(r) + "; CALL DOLT_ADD('mugicrew_worklog'); CALL DOLT_COMMIT('-m', " +
		quote("worklog: "+r.Kind+" "+r.SessionID) + ")"
	if _, err := run(q); err != nil {
		return fmt.Errorf("worklog: insert %s %s: %w", r.Kind, r.SessionID, err)
	}
	return nil
}

const selectCols = "session_id, kind, CAST(at AS CHAR), device, workspace, bead, title, crewmate, claude_session, mode, COALESCE(CAST(spans AS CHAR), ''), COALESCE(CAST(afk_spans AS CHAR), ''), COALESCE(CAST(human_at AS CHAR), '')"

// missingTable is whether err says the table doesn't exist yet: an empty log, not a failure.
func missingTable(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "mugicrew_worklog") && (strings.Contains(m, "not found") || strings.Contains(m, "doesn't exist"))
}

func query(q string) ([][]string, error) {
	out, err := sql(q)
	if err != nil {
		if missingTable(err) {
			return nil, nil
		}
		return nil, err
	}
	return backup.ParseRows(out)
}

// parseTime reads a datetime column as CAST to CHAR prints it, UTC.
func parseTime(s string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02 15:04:05.999999999", s, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("worklog: unreadable time %q", s)
	}
	return t, nil
}

// parseBool reads a boolean column as CAST to CHAR prints it.
func parseBool(s string) bool { return s == "1" || s == "true" }

func scan(rec []string) (Row, error) {
	if len(rec) != 13 { // selectCols' width
		return Row{}, fmt.Errorf("worklog: short row %q", rec)
	}
	at, err := parseTime(rec[2])
	if err != nil {
		return Row{}, err
	}
	r := Row{SessionID: rec[0], Kind: rec[1], At: at, Device: rec[3], Workspace: rec[4], Bead: rec[5],
		Title: rec[6], Crewmate: rec[7], ClaudeSession: rec[8], Mode: rec[9],
		Spans: rec[10], AfkSpans: rec[11], HumanAt: rec[12]}
	return r, nil
}

// Entries is every entry that overlaps [from, to) (UTC), whole: opened before to, and either
// closed (or recovered-closed, or its /bg AFK tail ended) at or after from, or not closed yet. So an entry opened before
// from and closed after to, or still open, comes back too. A missing table is an empty log.
// Setting rows are not entries.
func Entries(from, to time.Time) ([]Entry, error) {
	f, t := quote(from.UTC().Format(timeLayout)), quote(to.UTC().Format(timeLayout))
	// An afk-tail row's at is the tail's end, up to a follower ceiling past the close, so it
	// also overlaps the range; it never counts as a close for the NOT IN test.
	recs, err := query("SELECT " + selectCols + " FROM mugicrew_worklog" +
		" WHERE kind <> 'setting'" +
		" AND session_id IN (SELECT session_id FROM mugicrew_worklog WHERE kind <> 'setting' AND at < " + t + ")" +
		" AND (session_id IN (SELECT session_id FROM mugicrew_worklog WHERE kind IN ('closed', 'recovered-close', 'afk-tail') AND at >= " + f + ")" +
		" OR session_id NOT IN (SELECT session_id FROM mugicrew_worklog WHERE kind IN ('closed', 'recovered-close')))" +
		" ORDER BY at, session_id")
	if err != nil {
		return nil, err
	}
	return assemble(recs)
}

// OpenOrphans is device's opened rows with no close, for the recovery sweep.
func OpenOrphans(device string) ([]Row, error) {
	recs, err := query("SELECT " + selectCols + " FROM mugicrew_worklog o WHERE o.kind = 'opened' AND o.device = " + quote(device) +
		" AND NOT EXISTS (SELECT 1 FROM mugicrew_worklog c WHERE c.session_id = o.session_id AND c.kind IN ('closed', 'recovered-close')) ORDER BY o.at")
	if err != nil {
		return nil, err
	}
	var out []Row
	for _, rec := range recs {
		r, err := scan(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// NextOpened is the earliest opened row of claudeSession written after the given time, any
// Device: the next wrapper run on a resumed claude session, which bounds the earlier run's
// recovered close. ok is false when there is none.
func NextOpened(claudeSession string, after time.Time) (t time.Time, ok bool, err error) {
	recs, err := query("SELECT CAST(MIN(at) AS CHAR) FROM mugicrew_worklog WHERE kind = 'opened' AND claude_session = " +
		quote(claudeSession) + " AND at > " + quote(after.UTC().Format(timeLayout)))
	if err != nil || len(recs) == 0 || len(recs[0]) == 0 || recs[0][0] == "" || recs[0][0] == "NULL" {
		return time.Time{}, false, err
	}
	t, err = parseTime(recs[0][0])
	return t, err == nil, err
}

func assemble(recs [][]string) ([]Entry, error) {
	idx := map[string]int{}
	var out []Entry
	for _, rec := range recs {
		r, err := scan(rec)
		if err != nil {
			return nil, err
		}
		i, ok := idx[r.SessionID]
		if !ok {
			i = len(out)
			idx[r.SessionID] = i
			out = append(out, Entry{})
		}
		switch r.Kind {
		case KindOpened:
			out[i].Opened = &r
		case KindClosed:
			out[i].Close = &r
		case KindRecoveredClose:
			if out[i].Close == nil {
				out[i].Close = &r
			}
		case KindAfkTail:
			out[i].Tail = &r
		}
	}
	return out, nil
}

// LastSetting is the enabled value of the newest setting row device wrote, or false when it
// wrote none (or the table is missing): the baseline a writer compares the effective value
// against (Spec D2).
func LastSetting(device string) (bool, error) {
	recs, err := query("SELECT CAST(enabled AS CHAR) FROM mugicrew_worklog WHERE kind = 'setting' AND device = " + quote(device) +
		" ORDER BY at DESC, session_id DESC LIMIT 1")
	if err != nil || len(recs) == 0 || len(recs[0]) == 0 {
		return false, err
	}
	return parseBool(recs[0][0]), nil
}

// Settings is every setting row, oldest first, all Devices: the log's own record of when
// logging was on or off. A missing table is none.
func Settings() ([]Row, error) {
	recs, err := query("SELECT session_id, kind, CAST(at AS CHAR), device, CAST(enabled AS CHAR) FROM mugicrew_worklog WHERE kind = 'setting' ORDER BY at, session_id")
	if err != nil {
		return nil, err
	}
	var out []Row
	for _, rec := range recs {
		if len(rec) < 5 {
			return nil, fmt.Errorf("worklog: short row %q", rec)
		}
		at, err := parseTime(rec[2])
		if err != nil {
			return nil, err
		}
		on := parseBool(rec[4])
		out = append(out, Row{SessionID: rec[0], Kind: rec[1], At: at, Device: rec[3], Enabled: &on})
	}
	return out, nil
}

// Off is a period one Device had logging off, derived from its setting rows.
type Off struct {
	Device     string
	Start, End time.Time
}

// OffPeriods derives each Device's logging-off periods from setting rows (oldest first):
// from a row turning it off to that Device's next row turning it on, or to end when none
// does. Periods are clipped to [from, end) and empty ones dropped. Before a Device's first
// setting row nothing is claimed.
func OffPeriods(settings []Row, from, end time.Time) []Off {
	open := map[string]time.Time{}
	var out []Off
	add := func(dev string, s, e time.Time) {
		s, e = later(s, from), earlier(e, end)
		if e.After(s) {
			out = append(out, Off{dev, s, e})
		}
	}
	for _, r := range settings {
		if r.Enabled == nil {
			continue
		}
		s := open[r.Device]
		off := !s.IsZero() // a zero time marks a Device with no open off period
		if off && *r.Enabled {
			add(r.Device, s, r.At)
			open[r.Device] = time.Time{}
		} else if !off && !*r.Enabled {
			open[r.Device] = r.At
		}
	}
	for dev, s := range open {
		if s.IsZero() {
			continue
		}
		add(dev, s, end)
	}
	slices.SortFunc(out, func(a, b Off) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return strings.Compare(a.Device, b.Device)
	})
	return out
}
