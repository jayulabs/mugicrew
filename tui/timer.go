package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// timerCmd stands for tea.Tick: every tui timer builds its command through it
// (ADR 0449). TestMain swaps it for a function that arms no timer, so a
// batch-walking test helper never waits on one. The source scan in
// timer_test.go keeps direct timers out of the package's non-test files.
var timerCmd = tea.Tick
