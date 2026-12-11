package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Record is the durable result of the last Bounding run, for doctor: the next success
// overwrites a failure.
type Record struct {
	At       time.Time `json:"at"`
	OK       bool      `json:"ok"`
	Step     string    `json:"step,omitempty"`      // the failing step
	Err      string    `json:"err,omitempty"`       // the error's first line, scrubbed
	SetAside string    `json:"set_aside,omitempty"` // the old live store, left aside by a failed rollback
}

func recordPath(mugicrewDir string) string { return filepath.Join(mugicrewDir, "history-bound.json") }

// WriteRecord replaces the record atomically.
func WriteRecord(mugicrewDir string, r Record) error {
	if err := os.MkdirAll(mugicrewDir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := recordPath(mugicrewDir) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, recordPath(mugicrewDir))
}

// ReadRecord is the last record, ok false when no Bounding has run or the file is unreadable.
func ReadRecord(mugicrewDir string) (Record, bool) {
	raw, err := os.ReadFile(recordPath(mugicrewDir))
	var r Record
	if err != nil || json.Unmarshal(raw, &r) != nil {
		return Record{}, false
	}
	return r, true
}

// firstLine is s up to its first line break.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
