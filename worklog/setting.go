package worklog

import (
	"time"

	"jayulabs.org/mugicrew/cfglayer"
)

// Setting is the resolved [worklog] enabled and where it came from, from one read.
type Setting struct {
	On        bool   // the Work log is on
	Source    string // "local" | "config.toml" | "default"
	Unusable  string // the first layer skipped as unusable; "" if none
	Shared    bool   // the checked-in value when Source is "local" and SharedSet
	SharedSet bool   // a checked-in value is set under a local one
}

// EnabledSetting layers [worklog] enabled the way loop's MouseSetting layers [tui] mouse
// (Spec D2): machine-local override, then the checked-in .mugicrew/config.toml, then off,
// re-read on every call. A missing table or key falls through; a malformed file or mistyped
// value falls through as unusable. It lives here, not in loop, because session reads it and
// loop imports session.
func EnabledSetting(root string) Setting {
	shared, sharedState := readEnabled(cfglayer.SharedPath(root))
	var s Setting
	switch v, state := readEnabled(cfglayer.LocalPath(root)); state {
	case cfglayer.Set:
		s.On, s.Source = v, "local"
		if sharedState == cfglayer.Set {
			s.Shared, s.SharedSet = shared, true
		}
		return s
	case cfglayer.Unusable:
		s.Unusable = "local"
	}
	switch sharedState {
	case cfglayer.Set:
		s.On, s.Source = shared, "config.toml"
	case cfglayer.Unusable:
		if s.Unusable == "" {
			s.Unusable = "config.toml"
		}
		fallthrough
	default:
		s.Source = "default"
	}
	return s
}

// readEnabled decodes [worklog] enabled from one config file; path "" is missing.
func readEnabled(path string) (bool, cfglayer.State) {
	var cfg struct {
		Worklog *struct {
			Enabled *bool `toml:"enabled"`
		} `toml:"worklog"`
	}
	if state := cfglayer.Decode(path, &cfg); state != cfglayer.Set {
		return false, state
	}
	if cfg.Worklog == nil || cfg.Worklog.Enabled == nil {
		return false, cfglayer.Missing
	}
	return *cfg.Worklog.Enabled, cfglayer.Set
}

// DefaultIdleGap is how long a silence ends an Active span when [worklog] idle_gap is unset.
const DefaultIdleGap = 15 * time.Minute

// IdleGapSetting layers [worklog] idle_gap (a duration string) like EnabledSetting: the
// machine-local override, then the checked-in file, then DefaultIdleGap. A mistyped,
// unparsable or non-positive value falls through as unusable.
func IdleGapSetting(root string) time.Duration {
	for _, path := range []string{cfglayer.LocalPath(root), cfglayer.SharedPath(root)} {
		if d, state := readIdleGap(path); state == cfglayer.Set {
			return d
		}
	}
	return DefaultIdleGap
}

func readIdleGap(path string) (time.Duration, cfglayer.State) {
	var cfg struct {
		Worklog *struct {
			IdleGap *string `toml:"idle_gap"`
		} `toml:"worklog"`
	}
	if state := cfglayer.Decode(path, &cfg); state != cfglayer.Set {
		return 0, state
	}
	if cfg.Worklog == nil || cfg.Worklog.IdleGap == nil {
		return 0, cfglayer.Missing
	}
	d, err := time.ParseDuration(*cfg.Worklog.IdleGap)
	if err != nil || d <= 0 {
		return 0, cfglayer.Unusable
	}
	return d, cfglayer.Set
}
