//go:build !linux

package tui

import "errors"

// Off Linux there is no perf_event: the counters are unavailable, so TestMain
// stands the CPU guard down with this cause and TestPMUSelfCheckHost skips.
var errInstrLinuxOnly = errors.New("instruction counters are Linux-only (perf_event)")

// instrCounters is empty off Linux: openInstrCounters never returns one.
type instrCounters struct{}

func (*instrCounters) Read() (instrReading, error) { return instrReading{}, nil }

func (*instrCounters) Close() {}

func openInstrCounters() (*instrCounters, error) { return nil, errInstrLinuxOnly }

func pmuSelfCheck(coreID, atomID uint64) error { return errInstrLinuxOnly }
