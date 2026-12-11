package history

import (
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
)

// Seams are the reads and steps a test in another package replaces to drive Bound over
// scratch Devices whose stores are not bd-managed: nil keeps the real one.
type Seams struct {
	GraphRow func(beadsDir string) (string, bd.RowState, error)
	Swap     func(beadsDir, mugicrewDir string, rl backup.Relay, depth int, idle func() bool) error
	Now      func() time.Time
}

// Stub installs s and returns the function that puts the real ones back.
func Stub(s Seams) (restore func()) {
	row, sw, n := graphRow, swap, now
	if s.GraphRow != nil {
		graphRow = s.GraphRow
	}
	if s.Swap != nil {
		swap = s.Swap
	}
	if s.Now != nil {
		now = s.Now
	}
	return func() { graphRow, swap, now = row, sw, n }
}
