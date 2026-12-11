package tui

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

// TestOpenInstrCountersFromUnreadableRuler: a task listing that fails, or that
// ends with no counter open, is an error naming the cause, never an empty set.
func TestOpenInstrCountersFromUnreadableRuler(t *testing.T) {
	listErr := errors.New("open /proc/self/task: permission denied")
	if c, err := openInstrCountersFrom(func() ([]int, error) { return nil, listErr }, nil); err == nil || c != nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("listing failure: got %v, %v; want nil counters and an error naming the cause", c, err)
	}
	if c, err := openInstrCountersFrom(func() ([]int, error) { return nil, nil }, nil); err == nil || c != nil {
		t.Errorf("empty listing: got %v, %v; want an error", c, err)
	}
	// every open races an exiting thread (ESRCH): still nothing open.
	esrch := func(int, bool) (int, error) { return 0, syscall.ESRCH }
	if c, err := openInstrCountersFrom(func() ([]int, error) { return []int{1}, nil }, esrch); err == nil || c != nil {
		t.Errorf("all ESRCH: got %v, %v; want an error", c, err)
	}
}
