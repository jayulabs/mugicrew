package eventlog

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// SyncStatus is the Device's latest sync attempt, read off its latest sync.* event
// (ADR 0446 §1, §7), and the sync hold, read off the latest attempt that reached the
// merge. The hold is a pure function of the log and is never written to the graph. The
// zero value means no sync has run: nothing is held.
type SyncStatus struct {
	At         time.Time // the latest attempt; zero when none
	LastDone   time.Time // the latest sync.done, for doctor's stale check; zero when none
	Failed     bool
	Class      string // SyncConflict, SyncSkew, SyncRepair or SyncTransient, when Failed
	Kind       string // a conflict's kind: edit, collision or schema
	Beads      []string
	Collisions int // how many of Beads are ids minted on both Devices
	Err        string

	hold *SyncStatus // the latest attempt that reached the merge; nil when none has
}

// Held reports the sync hold: the latest attempt that reached the merge failed with class
// conflict or skew. An attempt that failed before the merge leaves the hold as it was.
func (s SyncStatus) Held() bool {
	h := s.Hold()
	return h.Failed && (h.Class == SyncConflict || h.Class == SyncSkew)
}

// Hold is the latest attempt that reached the merge, which words the hold; s itself when
// none has been recorded.
func (s SyncStatus) Hold() SyncStatus {
	if s.hold == nil {
		return s
	}
	h := *s.hold
	h.LastDone = s.LastDone
	return h
}

// SyncStatusOf folds events (oldest first) into the status of the latest sync attempt and
// of the latest attempt that reached the merge. A sync.failed without reached_merge counts
// as not reaching it.
func SyncStatusOf(evs []Event) SyncStatus {
	var s SyncStatus
	for _, ev := range evs {
		var next SyncStatus
		switch ev.Msg {
		case "sync.done":
			next = SyncStatus{At: ev.Time, LastDone: ev.Time}
		case "sync.failed":
			next = SyncStatus{At: ev.Time, LastDone: s.LastDone, Failed: true, Class: rawString(ev, "class"),
				Kind: rawString(ev, "kind"), Err: rawString(ev, "err")}
			if b := rawString(ev, "beads"); b != "" {
				next.Beads = strings.Split(b, ",")
			}
			next.Collisions, _ = strconv.Atoi(rawString(ev, "collisions"))
			if rawString(ev, "reached_merge") != "true" {
				next.hold = s.hold
				s = next
				continue
			}
		default:
			continue
		}
		h := next
		next.hold = &h
		s = next
	}
	return s
}

func rawString(ev Event, key string) string {
	if v, ok := ev.Raw[key]; ok {
		return attrString(v)
	}
	return ""
}

// ReadSyncStatus is SyncStatusOf over the log at path. A missing log is no status.
func ReadSyncStatus(path string) (SyncStatus, error) {
	evs, err := ReadWhere(path, 1<<62, []string{`"msg":"sync.`}, func(ev Event) bool {
		return ev.Msg == "sync.done" || ev.Msg == "sync.failed"
	})
	if err != nil {
		return SyncStatus{}, err
	}
	return SyncStatusOf(evs), nil
}

// SyncHoldConflictLine is the one-line why a dispatch is refused under a conflict hold.
const SyncHoldConflictLine = "sync hold: resolve with mugicrew sync --conflicts"

var skewVersions = regexp.MustCompile(`database is at v(\d+), binary knows up to v(\d+)`)

// IsSkewText reports one of bd's two refusals to run against this graph's schema (ADR 0468 §1).
func IsSkewText(text string) bool {
	s := strings.ToLower(text)
	return strings.Contains(s, "schema version mismatch") ||
		(strings.Contains(s, "refusing to auto-apply") && strings.Contains(s, "remote-backed database"))
}

// SkewWording is the skew's wording for bd's refusal text (ADR 0468 §2): which side is
// older and the fix. The versions are read from the text when it carries them; bd's other
// refusal (a remote-backed database it will not auto-migrate) names none, and means this
// bd is older.
func SkewWording(text string) string {
	older, vers := true, ""
	if m := skewVersions.FindStringSubmatch(text); m != nil {
		db, _ := strconv.Atoi(m[1])
		bin, _ := strconv.Atoi(m[2])
		older = bin < db
		vers = fmt.Sprintf(" (v%d vs v%d)", bin, db)
	}
	if older {
		return "bd older than the graph's schema" + vers + " · upgrade bd"
	}
	return "bd newer than the graph's schema" + vers + " · migrate on one Device (install.md)"
}

// SkewLine is the tab bar's wording of a skew hold.
func (s SyncStatus) SkewLine() string { return "sync held: " + SkewWording(s.Err) }

// HoldReason is the one-line why dispatch is refused under the hold: the conflict line,
// or the skew wording. "" when nothing is held.
func (s SyncStatus) HoldReason() string {
	h := s.Hold()
	switch {
	case !s.Held():
		return ""
	case h.Class == SyncSkew:
		return "sync hold: " + SkewWording(h.Err)
	}
	return SyncHoldConflictLine
}

// Mark is the tab bar's sync mark: the hold's wording while the hold stands, else the latest attempt (ADR 0446 §8, ADR 0451 §6, ADR
// 0468 §2); "" when the latest attempt was clean or none has run.
func (s SyncStatus) Mark() string {
	if s.Held() {
		s = s.Hold()
	}
	if !s.Failed {
		return ""
	}
	switch s.Class {
	case SyncSkew:
		return s.SkewLine()
	case SyncRepair:
		return "sync repair failed (see Logs)"
	case SyncConflict:
		return "sync held: " + s.conflictCounts() + " · mugicrew sync --conflicts"
	}
	return "sync failed (see Logs)"
}

// conflictCounts is "<n> beads edited on two Devices", "<n> id minted on two Devices", both
// joined with " and " when both kinds are present, or the schema fork's words.
func (s SyncStatus) conflictCounts() string {
	if s.Kind == "schema" {
		return "schema differs between Devices"
	}
	if s.Kind == "table" {
		return "rows of " + strings.Join(s.Beads, ", ") + " edited on two Devices"
	}
	coll := s.Collisions
	if s.Kind == "collision" && coll == 0 {
		coll = max(len(s.Beads), 1)
	}
	edits := max(len(s.Beads)-coll, 0)
	var parts []string
	if edits > 0 || coll == 0 {
		parts = append(parts, plural(edits, "bead", "beads")+" edited on two Devices")
	}
	if coll > 0 {
		parts = append(parts, plural(coll, "id", "ids")+" minted on two Devices")
	}
	return strings.Join(parts, " and ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

var live struct {
	mu   sync.Mutex
	path string
	sig  Sig
	st   SyncStatus
	ok   bool
}

// liveSyncStatus is the status of the cwd's repo log, re-read only when the log changed.
func liveSyncStatus() SyncStatus {
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.path == "" {
		p, err := Resolve()
		if err != nil {
			return SyncStatus{}
		}
		live.path = p
	}
	if sig := Stat(live.path); !live.ok || sig != live.sig {
		st, err := ReadSyncStatus(live.path)
		if err != nil {
			return SyncStatus{}
		}
		live.sig, live.st, live.ok = sig, st, true
	}
	return live.st
}

// CurrentSyncStatus is this Device's latest sync attempt, read off its event log. A graph
// with no sync remote has none (Spec FR 5), whatever the log still holds. A var so tests stub it.
var CurrentSyncStatus = func() SyncStatus {
	if !bd.SyncRemote() {
		return SyncStatus{}
	}
	return liveSyncStatus()
}
