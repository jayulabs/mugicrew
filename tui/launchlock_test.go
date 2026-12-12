package tui

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

// lockedLaunch runs the TUI's locked launch of b on the real launch lock, its fresh
// read answering b and its session read answering alive once alive is set.
func lockedLaunch(t *testing.T, b bd.Bead, alive *atomic.Bool) func() launchDoneMsg {
	t.Helper()
	seam(t, &lockLaunch, launchlock.Lock)
	graph(t).Seed(b)
	seam(t, &readSessions, func() (map[string]session.Info, error) {
		if alive.Load() {
			return map[string]session.Info{b.ID: {State: session.Alive}}, nil
		}
		return nil, nil
	})
	return func() launchDoneMsg {
		return launchMsg(graphData{}, b, launch.Run(launchIO(), nil, nil, b.ID, launch.Inputs{}))
	}
}

func TestLaunchUnderLockReattachesWhatTheHolderStarted(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(5 * time.Second)()
	b := bd.Bead{ID: "b1", Kind: contract.KindGrilling, Status: "open"}
	var alive atomic.Bool
	run := lockedLaunch(t, b, &alive)
	held, release := make(chan struct{}), make(chan struct{})
	go launchlock.With("b1", func() error { close(held); <-release; return nil })
	<-held
	out := make(chan launchDoneMsg, 1)
	go func() { out <- run() }()
	time.Sleep(100 * time.Millisecond)
	alive.Store(true)
	close(release)
	msg := <-out
	if !msg.already || msg.err != nil || msg.refused {
		t.Fatalf("msg=%+v: want the holder's session reattached", msg)
	}
}

func TestLaunchPastTheWaitIsRefusedNamingTheLockFile(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(150 * time.Millisecond)()
	b := bd.Bead{ID: "b1", Kind: contract.KindGrilling, Status: "open"}
	var alive atomic.Bool
	run := lockedLaunch(t, b, &alive)
	held, release := make(chan struct{}), make(chan struct{})
	go launchlock.With("b1", func() error { close(held); <-release; return nil })
	<-held
	defer close(release)
	msg := run()
	if !msg.refused || msg.err == nil || !strings.Contains(msg.err.Error(), "launch-b1.lock") {
		t.Fatalf("msg = %+v", msg)
	}
}
