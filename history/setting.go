// Package history is Bounding: bringing the Device-side copies of the Bead Graph back
// within the History window (ADR 0482), by a dolt clone --depth re-cut (ADR 0479).
package history

import (
	"time"

	"jayulabs.org/mugicrew/cfglayer"
)

// DefaultWindowDays is the History window when [history] window_days is unset.
const DefaultWindowDays = 30

// Setting is the resolved History window and where it came from, from one read.
type Setting struct {
	Days     int    // the window in days
	Source   string // "local" | "config.toml" | "default"
	Unusable string // the first layer skipped as unusable; "" if none
}

// Window is the window as a duration.
func (s Setting) Window() time.Duration { return time.Duration(s.Days) * 24 * time.Hour }

// WindowSetting layers [history] window_days the way worklog's EnabledSetting layers
// [worklog] enabled (Spec D1): the machine-local override, then the checked-in
// .mugicrew/config.toml, then DefaultWindowDays, re-read on every call. A missing table
// or key falls through; a malformed file, a mistyped or non-positive value falls through
// as unusable.
func WindowSetting(root string) Setting {
	s := Setting{Days: DefaultWindowDays, Source: "default"}
	for _, l := range []struct{ name, path string }{
		{"local", cfglayer.LocalPath(root)}, {"config.toml", cfglayer.SharedPath(root)},
	} {
		switch d, state := readWindow(l.path); state {
		case cfglayer.Set:
			s.Days, s.Source = d, l.name
			return s
		case cfglayer.Unusable:
			if s.Unusable == "" {
				s.Unusable = l.name
			}
		}
	}
	return s
}

func readWindow(path string) (int, cfglayer.State) {
	var cfg struct {
		History *struct {
			WindowDays *int `toml:"window_days"`
		} `toml:"history"`
	}
	if state := cfglayer.Decode(path, &cfg); state != cfglayer.Set {
		return 0, state
	}
	if cfg.History == nil || cfg.History.WindowDays == nil {
		return 0, cfglayer.Missing
	}
	if *cfg.History.WindowDays <= 0 {
		return 0, cfglayer.Unusable
	}
	return *cfg.History.WindowDays, cfglayer.Set
}
