package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
)

// syncInterval is the TUI's sync timer (Spec mc-wuaek.10 D7): the loop's SyncInterval,
// run while the TUI is open whether or not a loop runs. The sync lock deduplicates the two.
const syncInterval = 5 * time.Minute

// launchSyncTimeout bounds the sync before a HITL launch: it never blocks the launch
// for longer, and a failure or a timeout proceeds.
const launchSyncTimeout = 10 * time.Second

// syncRunner is graphsync.Auto's shape: one sync under a trigger, bounded by a timeout
// (0 = wait), its outcome dropped. A graph with no sync remote makes it a silent no-op.
type syncRunner func(trigger string, timeout time.Duration)

// syncTickMsg fires the TUI's background sync.
type syncTickMsg struct{}

// WithSync hands the model its sync runner (main wires graphsync.Auto). nil means
// nothing syncs, so tui tests never reach a sync remote.
func (m Model) WithSync(run syncRunner) Model {
	m.syncRun = run
	return m
}

func syncTick() tea.Cmd {
	return timerCmd(syncInterval, func(time.Time) tea.Msg { return syncTickMsg{} })
}

// pollSync arms the timer, or does nothing without a runner; a syncTickMsg re-arms it
// and syncs off the UI loop.
func (m Model) pollSync() tea.Cmd {
	if m.syncRun == nil {
		return nil
	}
	return syncTick()
}

// syncFresh is whether a Synced cycle started within the stamp window, so a tick
// skips its own (Spec mc-wuaek.21 D5); a var so tests replace it.
var syncFresh = func() bool { return graphsync.StampFresh(graphsync.StampWindow) }

// syncNow is one timer sync, off the UI loop; it skips when a recent Synced cycle's stamp stands in.
func (m Model) syncNow() tea.Cmd {
	run := m.syncRun
	return func() tea.Msg {
		if syncFresh() {
			return nil
		}
		run(eventlog.SyncTimer, 0)
		return nil
	}
}

// beforeLaunch is the sync a HITL launch runs before its claim; inside the launch's Cmd.
func (m Model) beforeLaunch() {
	if m.syncRun != nil {
		m.syncRun(eventlog.SyncLaunch, launchSyncTimeout)
	}
}
