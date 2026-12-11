package tui

import (
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"jayulabs.org/mugicrew/eventlog"
)

type syncCall struct {
	trigger string
	timeout time.Duration
}

func syncRecorder() (syncRunner, func() []syncCall) {
	var mu sync.Mutex
	var calls []syncCall
	return func(tr string, d time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, syncCall{tr, d})
		}, func() []syncCall {
			mu.Lock()
			defer mu.Unlock()
			return append([]syncCall(nil), calls...)
		}
}

func fireCmds(c tea.Cmd) {
	if c == nil {
		return
	}
	if b, ok := c().(tea.BatchMsg); ok {
		for _, sub := range b {
			fireCmds(sub)
		}
	}
}

// The timer syncs while the TUI is open and re-arms; a model with no runner does nothing.
func TestSyncTimerRunsAndRearms(t *testing.T) {
	m, _ := actModel(t)
	run, calls := syncRecorder()
	m = m.WithSync(run)
	if m.pollSync() == nil {
		t.Fatal("Init arms no sync timer")
	}
	_, cmd := m.Update(syncTickMsg{})
	fireCmds(cmd)
	if got := calls(); len(got) != 1 || got[0].trigger != eventlog.SyncTimer {
		t.Errorf("calls = %v", got)
	}
	bare, _ := actModel(t)
	if bare.pollSync() != nil {
		t.Error("a model without a runner arms the timer")
	}
	_, cmd = bare.Update(syncTickMsg{})
	if cmd != nil {
		t.Error("a runnerless tick returned a command")
	}
}

// A HITL launch syncs first, with a timeout, before the claim; the launch proceeds
// whatever the sync did (the runner returns nothing).
func TestClaimingLaunchDropsItsPreLaunchSync(t *testing.T) {
	m, calls := actModel(t)
	run, got := syncRecorder()
	m = m.WithSync(run)
	m, _ = send(t, m, loadedMsg{beads: actionBeads(), sessions: actionSessions()})
	b := *m.gateData().beadByID(actionBeads()[0].ID)
	_, cmd := m.launchNow(b, true) // a claiming launch: its claim cycle is the sync
	fireCmds(cmd)
	if g := got(); len(g) != 0 {
		t.Fatalf("claiming launch synced first: %v (stub calls %v)", g, *calls)
	}
}

// A tick skips its sync while a Synced cycle's stamp is fresh and runs it otherwise.
func TestSyncTimerSkipsOnAFreshStamp(t *testing.T) {
	o := syncFresh
	t.Cleanup(func() { syncFresh = o })
	m, _ := actModel(t)
	run, calls := syncRecorder()
	m = m.WithSync(run)
	syncFresh = func() bool { return true }
	_, cmd := m.Update(syncTickMsg{})
	fireCmds(cmd)
	if got := calls(); len(got) != 0 {
		t.Fatalf("fresh stamp: calls = %v", got)
	}
	syncFresh = func() bool { return false }
	_, cmd = m.Update(syncTickMsg{})
	fireCmds(cmd)
	if got := calls(); len(got) != 1 {
		t.Fatalf("no fresh stamp: calls = %v", got)
	}
}
