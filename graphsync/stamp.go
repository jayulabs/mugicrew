package graphsync

import (
	"os"
	"path/filepath"
	"time"
)

// StampWindow is how recent a Synced cycle must be for a timer to skip its own: a
// sync that started under this long ago already carried the writes the tick would
// (Spec mc-wuaek.21 D5). It caps an idle Device at 288 cycles a day.
const StampWindow = 150 * time.Second

// stampFile is the file beside sync.lock that holds the start time (RFC 3339,
// nanoseconds) of the last cycle that ended Synced.
const stampFile = "sync.stamp"

// writeStamp records start as the last Synced cycle's start. The caller holds sync.lock.
// Best effort: a stamp that cannot be written only costs a redundant timer cycle.
func writeStamp(dir string, start time.Time) {
	p := filepath.Join(dir, stampFile)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(start.UTC().Format(time.RFC3339Nano)), 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
	}
}

// StampFresh reports whether the last Synced cycle started under window ago: a timer
// that sees true skips its cycle. A missing, unreadable or malformed stamp, or no
// repository, is false (the timer runs). A claim never calls it.
func StampFresh(window time.Duration) bool {
	common, err := commonDir()
	if err != nil {
		return false
	}
	at, ok := readStamp(filepath.Join(common, "mugicrew"))
	return ok && time.Since(at) < window
}

// readStamp reads the stamp in dir; false when missing, unreadable or malformed.
func readStamp(dir string) (time.Time, bool) {
	b, err := os.ReadFile(filepath.Join(dir, stampFile))
	if err != nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, string(b))
	return at, err == nil
}

// stampAtOrAfter reports whether the stamp in dir is not before t: a cycle that began
// then already carried every write made before t.
func stampAtOrAfter(dir string, t time.Time) bool {
	at, ok := readStamp(dir)
	return ok && !at.Before(t)
}
